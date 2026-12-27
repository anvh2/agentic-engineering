package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
)

// fakeChats has one conversation, whose credential is "chat".
type fakeChats struct {
	revoked bool
	turn    memoryapi.Access
}

func (c *fakeChats) Conversation(token string) (int64, bool) {
	return 5, token == "chat" && !c.revoked
}

func (c *fakeChats) Turn(int64) memoryapi.Access { return c.turn }

func TestAChatHasTheContextToolsAndNothingOfAnExecution(t *testing.T) {
	f, memory := &fakeCore{}, &fakeMemory{}
	chats := &fakeChats{turn: memory}
	h := chatHandler(t, f, chats)
	var listed struct {
		Result struct {
			Tools []struct{ Name string } `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(rpc(t, h, "chat", "tools/list", map[string]any{}).Body.Bytes(), &listed); err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range listed.Result.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, []string{"read_context", "search_context"}) {
		t.Fatalf("a chat has %v", names)
	}
	if w := call(t, h, "chat", "read_context", map[string]any{"ref": "AEP-DOC-1"}); memory.read.Ref != "AEP-DOC-1" || !strings.Contains(w.Body.String(), "content") {
		t.Fatalf("read %+v: %s", memory.read, w.Body)
	}
	for name, arguments := range map[string]map[string]any{
		"send_message":  {"body": "x", "idempotency_key": "k"},
		"read_messages": {},
		"get_objective": {},
		"submit_review": {"verdict": "APPROVED", "summary": "s", "verification": "v"},
	} {
		if w := call(t, h, "chat", name, arguments); f.calls != 0 || !strings.Contains(w.Body.String(), "error") {
			t.Errorf("%s from a chat: %s", name, w.Body)
		}
	}

	chats.turn = nil
	if w := call(t, h, "chat", "search_context", map[string]any{"query": "x"}); memory.search.Query != "" || !strings.Contains(w.Body.String(), "isError") {
		t.Errorf("a search between turns: %s", w.Body)
	}
	chats.turn, chats.revoked = memory, true
	if w := call(t, h, "chat", "search_context", map[string]any{"query": "x"}); w.Code != 401 {
		t.Errorf("a credential of an ended session = %d", w.Code)
	}
}
