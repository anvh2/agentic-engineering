package chat

import (
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestOnlyACodexConversationOfOneProjectGetsTheContextTools(t *testing.T) {
	ready := AgentAccess{Memory: func() (MemoryAccess, bool) { return MemoryAccess{URL: "http://127.0.0.1:1/mcp"}, true }}
	starting := AgentAccess{Memory: func() (MemoryAccess, bool) { return MemoryAccess{}, false }}
	for _, tc := range []struct {
		name    string
		access  AgentAccess
		harness models.Harness
		project int64
		want    bool
	}{
		{"codex", ready, models.HarnessCodex, 3, true},
		{"claude has the CLI", ready, models.HarnessClaude, 3, false},
		{"all projects", ready, models.HarnessCodex, 0, false},
		{"runtime starting", starting, models.HarnessCodex, 3, false},
		{"no access", AgentAccess{}, models.HarnessCodex, 3, false},
	} {
		access, ok := memoryAccess(tc.access, api.ChatAgentPrompt{Harness: tc.harness, ProjectID: tc.project, ConversationID: 9})
		if ok != tc.want || ok && access.URL == "" {
			t.Errorf("%s: %+v, %v", tc.name, access, ok)
		}
	}
}

func TestAChatTraceShowsTheContextOfATurnUnderIt(t *testing.T) {
	at := time.Date(2026, 12, 27, 9, 0, 0, 0, time.UTC)
	taken := &models.TurnContext{Bytes: 700, Budget: 65536, Calls: []models.ContextCall{
		{
			Action:     models.ContextActionSearch,
			At:         at.Add(time.Second),
			DurationUS: 2000,
			Bytes:      300,
			Items:      []models.ContextItem{{Ref: "AEP-DOC-1@r1#2", Status: "approved", Bytes: 400}},
		},
		{
			Action:     models.ContextActionRead,
			At:         at.Add(3 * time.Second),
			DurationUS: 1000,
			Bytes:      400,
			Items:      []models.ContextItem{{Ref: "AEP-DOC-1@r1#2", Status: "approved", Bytes: 400, Supplied: 400}},
		},
		{Action: models.ContextActionRead, At: at.Add(4 * time.Second), Note: "not_found"},
	}}
	messages := []models.Message{
		{ID: 1, SenderType: models.SenderTypeHuman, Content: "ask", CreatedAt: at},
		{
			ID:         2,
			SenderType: models.SenderTypeAgent,
			Sender:     "liam",
			Content:    "answer",
			CreatedAt:  at.Add(time.Minute),
			Metadata:   models.MessageMetadata{Run: &models.MessageRun{Harness: models.HarnessCodex, SessionID: "s", Memory: taken}},
		},
	}
	view := chatView(models.Conversation{ID: 9}, api.ChatKey{AgentID: 1, ConversationID: 9}, messages, nil, false, false)
	parents, steps := map[string]string{}, map[string]int{}
	for _, span := range view.Attempt.Spans {
		parents[span.ID] = span.ParentID
		steps[span.Name]++
	}
	stage := "chat-9-turn-2-context"
	if parents[stage] != "chat-9-turn-2" || parents[stage+"-1"] != stage || steps["context.search"] != 1 || steps["context.read"] != 2 {
		t.Fatalf("steps %v, parents %v", steps, parents)
	}
	if view.Attempt.SpanCount != int64(len(view.Attempt.Spans)) || view.Attempt.TokenCoverage.Turns != 1 {
		t.Fatalf("%d spans counted, %d turns", view.Attempt.SpanCount, view.Attempt.TokenCoverage.Turns)
	}
	var actions []string
	for _, item := range view.Attempt.Context {
		actions = append(actions, item.Action)
		if parents[item.SpanID] != stage || item.Key != "AEP-DOC-1@r1#2" {
			t.Errorf("item = %+v", item)
		}
	}
	if len(actions) != 3 || actions[0] != "SELECTED" || actions[1] != "RETRIEVED" || actions[2] != "INJECTED" {
		t.Fatalf("actions = %v", actions)
	}
}
