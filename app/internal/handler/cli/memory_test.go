package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// recall is a Project Memory with fixed answers that keeps what it was asked.
type recall struct {
	found  memoryapi.Found
	text   memoryapi.Text
	err    error
	search memoryapi.Search
	read   memoryapi.Read
	// listed is the last manifest to resolve and project its project.
	listed  models.ContextManifest
	project int64
}

func (r *recall) Resolve(_ context.Context, project int64, manifest models.ContextManifest) (models.ContextManifest, error) {
	r.project, r.listed = project, manifest
	manifest.Entries = slices.Clone(manifest.Entries)
	for i := range manifest.Entries {
		manifest.Entries[i].Status, manifest.Entries[i].Digest = "approved", "sha256:0"
	}
	return manifest, r.err
}

func (r *recall) Search(_ context.Context, search memoryapi.Search) (memoryapi.Found, error) {
	r.search = search
	return r.found, r.err
}

func (r *recall) Read(_ context.Context, read memoryapi.Read) (memoryapi.Text, error) {
	r.read = read
	return r.text, r.err
}

func TestSearchPrintsLabelledGroupsAndWhatItLeftOut(t *testing.T) {
	h := newHarness(t)
	if code, _, stderr := h.run(t, projectAgent, "documents", "create", "--title", "Limits"); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	h.recall.found = memoryapi.Found{
		AnyWord: true,
		Matches: memoryapi.Matches{Approved: 1, Outcomes: 5, Drafts: 1, Superseded: 2},
		Approved: []memoryapi.Hit{{
			Ref:     "AEP-GENERAL-1@r1#2",
			Status:  memoryapi.StatusApproved,
			Type:    "general",
			Title:   "Limits",
			Heading: "Design > Search",
			Bytes:   812,
			Snippet: "Ten by default.",
		}},
		Outcomes: []memoryapi.Hit{{Ref: "AEP-12@x83#2", Status: memoryapi.StatusOutcome, Type: "outcome", Title: "Bound it"}},
		Drafts:   []memoryapi.Hit{{Ref: "AEP-GENERAL-1@r2#1", Status: memoryapi.StatusDraft, Type: "general", Title: "Limits"}},
	}
	code, stdout, stderr := h.run(t, projectAgent, "documents", "search", "default limit", "--limit", "5", "--all")
	if code != 0 {
		t.Fatalf("search = %d %q", code, stderr)
	}
	position := 0
	for _, want := range []string{"hold some of them", "Approved\n", "AEP-GENERAL-1@r1#2", "812 bytes", "Limits · Design > Search", "Outcomes (what agents reported", "AEP-12@x83#2", "Drafts (not approved)", "AEP-GENERAL-1@r2#1", "Also matching: 4 outcomes, 2 superseded"} {
		at := strings.Index(stdout[position:], want)
		if at < 0 {
			t.Fatalf("missing %q in order in\n%s", want, stdout)
		}
		position += at
	}
	if want := (memoryapi.Search{
		ProjectID:  1,
		Text:       "default limit",
		Limit:      5,
		Drafts:     true,
		Superseded: true,
	}); h.recall.search != want {
		t.Fatalf("search = %+v, want %+v", h.recall.search, want)
	}

	// A caller that reads the documents of a search goes on working.
	code, stdout, _ = h.run(t, projectAgent, "documents", "search", "limit", "--json", "--approved-only", "--type", "outcome")
	var result DocumentListResult
	if code != 0 || json.Unmarshal([]byte(stdout), &result) != nil {
		t.Fatalf("search --json = %d %q", code, stdout)
	}
	if len(result.Documents) != 1 || result.Documents[0].Key != "AEP-GENERAL-1" || result.Documents[0].Snippet != "Ten by default." || len(result.Sections.Outcomes) != 1 {
		t.Fatalf("result = %+v", result)
	}
	if h.recall.search.Drafts || h.recall.search.Type != memoryapi.TypeOutcome {
		t.Fatalf("search = %+v", h.recall.search)
	}

	h.recall.found = memoryapi.Found{}
	if code, stdout, _ := h.run(t, projectAgent, "documents", "search", "heron"); code != 0 || stdout != "No documents.\n" {
		t.Fatalf("nothing found = %d %q", code, stdout)
	}
}

func TestOnlyTheGrantSaysWhichConversationReadsMemory(t *testing.T) {
	h := newHarness(t)
	h.recall.text = memoryapi.Text{
		Ref:     "AEP-12@x83",
		Status:  memoryapi.StatusReviewed,
		Type:    "outcome",
		Title:   "Bound it",
		Content: "Bounded.",
	}
	chat := projectAgent
	chat.ConversationID = 6
	if code, _, stderr := h.run(t, chat, "documents", "search", "limit"); code != 0 || h.recall.search.Reader != (memoryapi.Reader{ConversationID: 6}) {
		t.Fatalf("search = %d %q as %+v", code, stderr, h.recall.search.Reader)
	}
	code, stdout, stderr := h.run(t, chat, "documents", "get", "AEP-12@x83")
	if code != 0 || h.recall.read.Reader != (memoryapi.Reader{ConversationID: 6}) || !strings.Contains(stdout, "The Owner has not accepted it") {
		t.Fatalf("get = %d %q %q as %+v", code, stdout, stderr, h.recall.read.Reader)
	}
}

func TestGetReadsSectionsOutlinesAndReferences(t *testing.T) {
	h := newHarness(t)
	if code, _, stderr := h.run(t, projectAgent, "documents", "create", "--title", "Limits"); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	h.recall.text = memoryapi.Text{
		Ref:      "AEP-GENERAL-1@r3#2",
		Status:   memoryapi.StatusDraft,
		Type:     "general",
		Title:    "Limits",
		Heading:  "Search",
		Content:  "Ten.\n",
		Approved: 2,
		Redacted: true,
	}
	for _, test := range []struct {
		args []string
		want memoryapi.Read
	}{
		{[]string{"1", "--section", "2"}, memoryapi.Read{Ref: "AEP-GENERAL-1", Section: 2, Latest: true}},
		{[]string{"aep-general-1@r3#2"}, memoryapi.Read{Ref: "AEP-GENERAL-1@r3#2", Latest: true}},
		{[]string{"AEP-GENERAL-1", "--outline", "--approved"}, memoryapi.Read{Ref: "AEP-GENERAL-1", Outline: true}},
		{[]string{"AEP-GENERAL-1", "--section", "4", "--revision", "3"}, memoryapi.Read{Ref: "AEP-GENERAL-1@r3", Section: 4, Latest: true}},
		{[]string{"AEP-12@x83"}, memoryapi.Read{Ref: "AEP-12@x83", Latest: true}},
	} {
		code, stdout, stderr := h.run(t, projectAgent, append([]string{"documents", "get"}, test.args...)...)
		if code != 0 || !strings.Contains(stdout, "Ten.") || !strings.Contains(stdout, "not the approved revision, which is 2") || !strings.Contains(stdout, "Secrets were taken out") {
			t.Fatalf("get %v = %d %q %q", test.args, code, stdout, stderr)
		}
		test.want.ProjectID = 1
		if h.recall.read != test.want {
			t.Fatalf("get %v read %+v, want %+v", test.args, h.recall.read, test.want)
		}
	}

	// Another project's document is missing, and never asked for.
	h.recall.read = memoryapi.Read{}
	other := Scope{AgentID: 7, ProjectID: 2, Label: "test"}
	if code, _, _ := h.run(t, other, "documents", "get", "AEP-GENERAL-1", "--section", "1"); code != ExitNotFound || h.recall.read.Ref != "" {
		t.Fatalf("another project's section = %d, read %+v", code, h.recall.read)
	}
	h.recall.err = erp.NotFound
	if code, _, _ := h.run(t, other, "documents", "get", "AEP-12@x83"); code != ExitNotFound || h.recall.read.ProjectID != 2 {
		t.Fatalf("another project's outcome = %d, read %+v", code, h.recall.read)
	}
	if code, _, _ := h.run(t, projectAgent, "documents", "get", "AEP-GENERAL-1", "--approved", "--revision", "1"); code != ExitUsage {
		t.Fatalf("two revisions = %d", code)
	}
}

func TestGetWarnsAboutTheRevisionAndNamesTheReplacement(t *testing.T) {
	h := newHarness(t)
	for _, args := range [][]string{
		{"documents", "create", "--title", "Offsets", "--file", writeFile(t, "one")},
		{"documents", "update", "AEP-GENERAL-1", "--file", writeFile(t, "two")},
		{"documents", "create", "--title", "Seek", "--supersedes", "aep-general-1"},
	} {
		if code, _, stderr := h.run(t, projectAgent, args...); code != 0 {
			t.Fatalf("%v = %d %q", args, code, stderr)
		}
	}
	h.docs.mu.Lock()
	created := h.docs.creates[1]
	h.docs.mu.Unlock()
	if created.SupersedesID != 1 {
		t.Fatalf("created = %+v", created)
	}
	if code, _, stderr := h.run(t, projectAgent, "documents", "get", "AEP-GENERAL-1", "--approved"); code != ExitConflict || !strings.Contains(stderr, "no approved revision") {
		t.Fatalf("approved of a draft = %d %q", code, stderr)
	}
	h.docs.mu.Lock()
	h.docs.documents[0].ApprovedRevision = 1
	h.docs.mu.Unlock()
	code, stdout, _ := h.run(t, projectAgent, "documents", "get", "AEP-GENERAL-1")
	if code != 0 || !strings.Contains(stdout, "two") || !strings.Contains(stdout, "not the approved revision, which is 1") {
		t.Fatalf("latest = %d %q", code, stdout)
	}
	code, stdout, _ = h.run(t, projectAgent, "documents", "get", "AEP-GENERAL-1", "--approved")
	if code != 0 || !strings.Contains(stdout, "one") || strings.Contains(stdout, "Warning") {
		t.Fatalf("approved = %d %q", code, stdout)
	}
	h.docs.mu.Lock()
	h.docs.documents[0].SupersededBy = "AEP-GENERAL-2"
	h.docs.documents[0].Type = models.DocumentTypeGeneral
	h.docs.mu.Unlock()
	if code, stdout, _ := h.run(t, projectAgent, "documents", "list"); code != 0 || !strings.Contains(stdout, "superseded by AEP-GENERAL-2") {
		t.Fatalf("list = %d %q", code, stdout)
	}
}

func TestAnIssueTakesItsContextFromAFile(t *testing.T) {
	h := newHarness(t)
	file := filepath.Join(t.TempDir(), "context.json")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"version":1,"entries":[{"kind":"document","ref":"AEP-DOC-1@r2","section":4,"reason":"The limits","required":true}]}`)
	if code, _, stderr := h.run(t, projectAgent, "issue", "create", "--title", "Bound it", "--context", file); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	if h.recall.project != 1 || len(h.recall.listed.Entries) != 1 || h.recall.listed.Entries[0].Section != 4 {
		t.Fatalf("resolved %+v in project %d", h.recall.listed, h.recall.project)
	}
	list, err := h.client(t, projectAgent).ListIssues(context.Background(), ListRequest{})
	if err != nil {
		t.Fatal(err)
	}
	at := slices.IndexFunc(list.Issues, func(issue IssueView) bool { return issue.Title == "Bound it" })
	if at < 0 || list.Issues[at].Scope.Context != nil {
		t.Fatalf("a list repeats the manifest: %+v", list.Issues)
	}
	key := list.Issues[at].Key
	if code, stdout, stderr := h.run(t, projectAgent, "issue", "get", key); code != 0 || !strings.Contains(stdout, "AEP-DOC-1@r2#4  approved required  The limits") {
		t.Fatalf("get = %d %q %q", code, stdout, stderr)
	}
	for _, bad := range []string{`{"version":1,"entries":[{"kind":"document","text":"copied"}]}`, "Limits"} {
		write(bad)
		if code, _, stderr := h.run(t, projectAgent, "issue", "update", key, "--context", file); code == 0 || !strings.Contains(stderr, "manifest is not valid") {
			t.Errorf("update with %s = %d %q", bad, code, stderr)
		}
	}
	write(`{"version":1,"entries":[]}`)
	h.recall.err = erp.Invalidf("context entry X was not found in this project")
	if code, _, stderr := h.run(t, projectAgent, "issue", "update", key, "--context", file); code == 0 || !strings.Contains(stderr, "context entry X") {
		t.Fatalf("a refused manifest = %d %q", code, stderr)
	}
	h.recall.err = nil
	if code, _, stderr := h.run(t, projectAgent, "issue", "update", key, "--context", file); code != 0 {
		t.Fatalf("update = %d %q", code, stderr)
	}
}
