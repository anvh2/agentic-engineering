package chat_test

import (
	"encoding/json"
	"strings"
	"testing"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
)

// A direct chat trace is read from the stored conversation: each prompt and
// its reply become one turn under the native session that answered it, the
// prompt and reply text never appear (only the conversation's title), and another agent's or project's key
// cannot read it.
func TestDirectChatTracesComeFromStoredRepliesAndStayInTheirScope(t *testing.T) {
	l := newLifecycle(t)
	service := l.service(newSessionACP())
	if result := l.ask(service, l.agentID, 0, "first private prompt"); result.Error != "" {
		t.Fatal(result.Error)
	}
	conversation := l.list(service, l.agentID)[0].ID
	if result := l.ask(service, l.agentID, conversation, "second private prompt"); result.Error != "" {
		t.Fatal(result.Error)
	}
	if result := l.ask(service, l.otherID, 0, "another agent"); result.Error != "" {
		t.Fatal(result.Error)
	}

	view, err := service.Trace(l.ctx, chatapi.ChatKey{AgentID: l.agentID, ConversationID: conversation})
	if err != nil || !view.Available || view.Origin != tracerapi.OriginChat || view.Chat.ConversationID != conversation || view.Issue.ID != 0 {
		t.Fatalf("view = %+v, %v", view, err)
	}
	turns, sessions := 0, map[string]bool{}
	for _, span := range view.Attempt.Spans {
		if span.Name == "agent.turn" {
			turns++
			sessions[span.Attributes["session_id"]] = true
		}
	}
	if turns != 2 || len(sessions) != 1 || sessions[""] || view.Attempt.Status != "SUCCEEDED" {
		t.Fatalf("turns = %d, sessions %v, status %s", turns, sessions, view.Attempt.Status)
	}
	encoded, _ := json.Marshal(view)
	// The title the chat list already shows is the only conversation text a
	// trace carries.
	if strings.Contains(string(encoded), "second private prompt") || strings.Contains(string(encoded), "Done.") {
		t.Fatalf("the trace shows conversation text: %s", encoded)
	}
	if view.Attempt.TokenCoverage.Status != "UNAVAILABLE" || view.Attempt.Totals.CostMicroUSD != nil {
		t.Fatalf("the adapter reported no usage, so none is shown: %+v", view.Attempt.Totals)
	}

	for _, key := range []chatapi.ChatKey{
		{AgentID: l.otherID, ConversationID: conversation},
		{AgentID: l.agentID, ProjectID: 999, ConversationID: conversation},
	} {
		if _, err := service.Trace(l.ctx, key); err == nil {
			t.Fatalf("key %+v read a conversation outside its scope", key)
		}
	}

	all, err := service.Traces(l.ctx, 0)
	if err != nil || len(all) != 2 {
		t.Fatalf("every project = %+v, %v", all, err)
	}
	if all[0].Chat.AgentID != l.otherID || all[1].Chat.ConversationID != conversation || all[1].Summary.SpanCount != 2 {
		t.Fatalf("rows = %+v", all)
	}
	scoped, err := service.Traces(l.ctx, 999)
	if err != nil || len(scoped) != 0 {
		t.Fatalf("another project = %+v, %v", scoped, err)
	}
}
