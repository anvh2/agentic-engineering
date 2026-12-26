package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/go-logr/logr"
)

// primaryHistory is the history of an objective's primary conversation.
type primaryHistory struct{ *memoryHistory }

func (primaryHistory) ArchiveConversation(context.Context, int64, models.ConversationMetadata) error {
	return store.PrimaryConversationError{Objectives: []string{"AEP-OBJ-2"}}
}

func (primaryHistory) DeleteAgentConversation(context.Context, int64) error {
	return store.PrimaryConversationError{Objectives: []string{"AEP-OBJ-2"}}
}

func TestThePrimaryConversationOfUnfinishedWorkIsRefusedWithTheObjectiveNamed(t *testing.T) {
	history := primaryHistory{&memoryHistory{created: models.Conversation{Type: models.ConversationTypeAgent, RefID: "1"}}}
	s := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
	s.UseHistory(history)
	key := api.ChatKey{AgentID: 1, ConversationID: 1}

	for name, operation := range map[string]func(context.Context, api.ChatKey) error{
		"archive": s.ArchiveConversation,
		"delete":  s.DeleteConversation,
	} {
		err := operation(t.Context(), key)
		if !errors.Is(err, erp.Conflict) || !strings.Contains(err.Error(), "AEP-OBJ-2") || !strings.Contains(err.Error(), "give it another conversation first") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
