package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// fakeMemory answers with a fixed text and keeps what it was asked.
type fakeMemory struct {
	search memoryapi.TurnSearch
	read   memoryapi.TurnRead
	err    error
}

func (m *fakeMemory) Search(_ context.Context, search memoryapi.TurnSearch) ([]byte, error) {
	m.search = search
	return []byte(`{"approved":[]}`), m.err
}

func (m *fakeMemory) Read(_ context.Context, read memoryapi.TurnRead) ([]byte, error) {
	m.read = read
	return []byte(`{"content":"text"}`), m.err
}

func (m *fakeMemory) Record() *models.TurnContext { return nil }

func (f *fakeCore) Context(_ context.Context, p executionapi.Principal) (memoryapi.Access, error) {
	return &f.memory, f.record(p)
}

// maxContextSchemaBytes is the target of the design (AEP-DESIGN-1 r3, D5).
const maxContextSchemaBytes = 1536

func TestTheTwoContextToolsAreReadOnlyAndSmall(t *testing.T) {
	list := rpc(t, handler(t, &fakeCore{}), "alpha", "tools/list", map[string]any{})
	var listed struct {
		Result struct {
			Tools []json.RawMessage `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(list.Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	size := 0
	var names []string
	for _, raw := range listed.Result.Tools {
		var tool struct {
			Name        string `json:"name"`
			Annotations struct {
				ReadOnly bool `json:"readOnlyHint"`
			} `json:"annotations"`
		}
		if err := json.Unmarshal(raw, &tool); err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(tool.Name, "_context") {
			names, size = append(names, tool.Name), size+len(raw)
			if !tool.Annotations.ReadOnly {
				t.Errorf("%s is not marked read-only", tool.Name)
			}
		}
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"read_context", "search_context"}) || size > maxContextSchemaBytes {
		t.Fatalf("tools %v of %d bytes, at most %d", names, size, maxContextSchemaBytes)
	}
	t.Logf("schemas of both tools: %d bytes", size)
}

func TestContextToolsPassTheRequestAndReturnTheTextOnce(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	call(t, h, "alpha", "search_context", map[string]any{"query": "limit", "type": "design", "limit": 5, "include_drafts": true, "include_superseded": true})
	if want := (memoryapi.TurnSearch{
		Query:      "limit",
		Type:       "design",
		Limit:      5,
		Drafts:     true,
		Superseded: true,
	}); f.memory.search != want {
		t.Fatalf("search = %+v", f.memory.search)
	}
	w := call(t, h, "beta", "read_context", map[string]any{"ref": "AEP-1@x2#3", "offset": 7, "outline": true, "again": true})
	if want := (memoryapi.TurnRead{Ref: "AEP-1@x2#3", Offset: 7, Outline: true, Again: true}); f.memory.read != want || f.last.Username != "beta" {
		t.Fatalf("read = %+v by %s", f.memory.read, f.last.Username)
	}
	if strings.Contains(w.Body.String(), "structuredContent") || strings.Count(w.Body.String(), "text\\\"}") != 1 {
		t.Fatalf("the text is not returned once: %s", w.Body)
	}
	calls := f.calls
	for _, name := range []string{"search_context", "read_context"} {
		if w := call(t, h, "alpha", name, map[string]any{"query": "x", "ref": "x", "project_id": 2}); f.calls != calls || !strings.Contains(w.Body.String(), "isError") {
			t.Errorf("%s took a project as an argument: %s", name, w.Body)
		}
	}
}

func TestContextErrorsHelpTheAgentAndHideTheRest(t *testing.T) {
	f := &fakeCore{}
	h := handler(t, f)
	read := func(err error) string {
		f.memory.err = err
		return call(t, h, "alpha", "read_context", map[string]any{"ref": "AEP-DOC-1"}).Body.String()
	}
	if body := read(erp.Conflictf("AEP-DOC-1 has no approved revision; read the draft as AEP-DOC-1@r3 if you mean it")); !strings.Contains(body, "AEP-DOC-1@r3") {
		t.Errorf("a draft alone = %s", body)
	}
	if body := read(errors.New("secret /private/database.db")); strings.Contains(body, "secret") || !strings.Contains(body, "isError") {
		t.Errorf("an internal error = %s", body)
	}
	f.revoked = true
	if w := call(t, h, "alpha", "search_context", map[string]any{"query": "x"}); w.Code != 401 {
		t.Errorf("a revoked credential = %d", w.Code)
	}
}
