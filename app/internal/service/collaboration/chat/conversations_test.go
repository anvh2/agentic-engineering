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

// homeHistory is the history of a conversation that is a plan's home.
type homeHistory struct{ *memoryHistory }

func (homeHistory) ArchiveConversation(context.Context, int64, models.ConversationMetadata) error {
	return store.PlanHomeError{Plans: []string{"AEP-PLAN-2"}}
}

func (homeHistory) DeleteAgentConversation(context.Context, int64) error {
	return store.PlanHomeError{Plans: []string{"AEP-PLAN-2"}}
}

func TestTheHomeOfAnUnfinishedPlanIsRefusedWithThePlanNamed(t *testing.T) {
	history := homeHistory{&memoryHistory{created: models.Conversation{Type: models.ConversationTypeAgent, RefID: "1"}}}
	s := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
	s.UseHistory(history)
	key := api.ChatKey{AgentID: 1, ConversationID: 1}

	for name, operation := range map[string]func(context.Context, api.ChatKey) error{
		"archive": s.ArchiveConversation,
		"delete":  s.DeleteConversation,
	} {
		err := operation(t.Context(), key)
		if !errors.Is(err, erp.Conflict) || !strings.Contains(err.Error(), "AEP-PLAN-2") || !strings.Contains(err.Error(), "move it to another conversation first") {
			t.Fatalf("%s: %v", name, err)
		}
	}
}
