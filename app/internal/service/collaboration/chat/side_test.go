package chat

import (
	"context"
	"strings"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"
)

func TestSidePromptCarriesTheConversationAndTheTurnInProgress(t *testing.T) {
	messages := []models.Message{
		{SenderType: models.SenderTypeHuman, Content: "Fix the flaky import test"},
		{SenderType: models.SenderTypeHuman, Content: "/compact"},
		{SenderType: models.SenderTypeAgent, Content: "Looking at go.mod first."},
	}
	prompt := sidePrompt("why go.mod?", "Emma", messages, strings.Repeat("x", maxSideProgressBytes+10)+"tail")
	for _, want := range []string{sideInstructions, "Director: Fix the flaky import test", "Emma: Looking at go.mod first.", "Emma's turn in progress", "tail", "--- Side question ---\nwhy go.mod?"} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "/compact") {
		t.Fatal("commands are not conversation")
	}
	if strings.Contains(prompt, strings.Repeat("x", maxSideProgressBytes+1)) {
		t.Fatal("the turn in progress must be bounded")
	}
	if strings.Contains(sidePrompt("q", "Emma", nil, ""), "--- Conversation ---") {
		t.Fatal("an empty conversation adds no recap")
	}
}

func TestAskSideRefusesWhatItCannotAnswer(t *testing.T) {
	h := New(Config{}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	if got := h.AskSide(context.Background(), api.ChatAgentPrompt{AgentID: 1, Text: "  "}, ""); got.Error == "" {
		t.Fatal("an empty side question was accepted")
	}
	if got := h.AskSide(context.Background(), api.ChatAgentPrompt{AgentID: 1, Text: "why?"}, ""); got.Error == "" {
		t.Fatal("a side question without chat history was accepted")
	}
	h.UseHistory(&memoryHistory{})
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	if got := h.AskSide(context.Background(), api.ChatAgentPrompt{AgentID: 1, Text: "why?"}, ""); got.Error != "chat is closed" {
		t.Fatalf("after Close: %+v", got)
	}
	if len(h.sides) != 0 {
		t.Fatal("a refused side question stayed registered")
	}
}
