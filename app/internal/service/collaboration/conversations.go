package collaboration

import (
	"context"
	"errors"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	defaultConversationPage = 50
	maxConversationPage     = 200
)

func (s *service) Conversation(ctx context.Context, projectID int64, query api.ConversationQuery) (api.ConversationPage, error) {
	logger := s.log.WithName("Collaboration.Conversation").WithValues("issue_id", query.IssueID)
	if query.AttemptNumber < 0 || query.BeforeID < 0 || query.Limit < 0 {
		return api.ConversationPage{}, erp.IssueInvalid
	}
	issue, err := s.store.Issue(ctx, query.IssueID)
	if errors.Is(err, store.ErrMissing) {
		return api.ConversationPage{}, erp.IssueNotFound
	}
	if err != nil {
		logger.Error(err, "Store.Issue")
		return api.ConversationPage{}, erp.Internal
	}
	if issue.ProjectID != projectID {
		return api.ConversationPage{}, erp.IssueNotFound
	}
	if query.Limit == 0 {
		query.Limit = defaultConversationPage
	}
	query.Limit = min(query.Limit, maxConversationPage)
	attempts, err := s.store.IssueAttempts(ctx, query.IssueID)
	if err != nil {
		logger.Error(err, "Store.IssueAttempts")
		return api.ConversationPage{}, erp.Internal
	}
	messages, hasMore, err := s.store.IssueMessages(ctx, query)
	if err != nil {
		logger.Error(err, "Store.IssueMessages")
		return api.ConversationPage{}, erp.Internal
	}
	return api.ConversationPage{
		IssueID:       query.IssueID,
		AttemptNumber: query.AttemptNumber,
		HasMore:       hasMore,
		Attempts:      append([]api.Attempt{}, attempts...),
		Messages:      append([]api.Message{}, messages...),
	}, nil
}
