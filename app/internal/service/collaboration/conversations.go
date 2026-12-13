package collaboration

import (
	"context"
	"errors"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	defaultConversationPage = 50
	maxConversationPage     = 200
)

// ConversationStore is what reading an issue conversation needs.
type ConversationStore interface {
	WorkingIssue(context.Context, string) (workapi.Issue, error)
	ConversationMessages(context.Context, collaborationapi.ConversationQuery) ([]collaborationapi.ConversationMessage, bool, error)
	ConversationAttempts(ctx context.Context, issueUID string) ([]collaborationapi.ConversationAttempt, error)
}

// Conversations reads the continuous conversation of an issue, which spans
// every attempt and fresh start of its execution. It only reads: messages are
// written by the Service, inside the execution that owns them.
type Conversations struct {
	store ConversationStore
	log   logr.Logger
}

// NewConversations returns the conversation reader over store.
func NewConversations(repo ConversationStore, log logr.Logger) *Conversations {
	return &Conversations{store: repo, log: log}
}

// Page returns one page of an issue's conversation, newest page first. It is
// scoped to a project: an issue of another project is not found. An issue that
// never executed has no conversation and yields an empty page.
func (c *Conversations) Page(ctx context.Context, projectID, issueID string, attempt int, beforeSeq int64, limit int) (collaborationapi.ConversationPage, error) {
	logger := c.log.WithName("Conversations.Page").WithValues("issue_id", issueID)
	if attempt < 0 || beforeSeq < 0 || limit < 0 {
		return collaborationapi.ConversationPage{}, erp.IssueInvalid
	}
	issue, err := c.store.WorkingIssue(ctx, issueID)
	if errors.Is(err, store.ErrMissing) {
		return collaborationapi.ConversationPage{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.WorkingIssue")
		return collaborationapi.ConversationPage{}, erp.IssueExecutionFailed
	}
	if issue.Project != projectID {
		return collaborationapi.ConversationPage{}, erp.IssueNotFound
	}
	if limit == 0 {
		limit = defaultConversationPage
	}
	attempts, err := c.store.ConversationAttempts(ctx, issueID)
	if err != nil {
		logger.Error(err, "Store.ConversationAttempts")
		return collaborationapi.ConversationPage{}, erp.IssueExecutionFailed
	}
	query := collaborationapi.ConversationQuery{
		IssueUID:  issueID,
		Attempt:   attempt,
		BeforeSeq: beforeSeq,
		Limit:     min(limit, maxConversationPage),
	}
	messages, hasMore, err := c.store.ConversationMessages(ctx, query)
	if err != nil {
		logger.Error(err, "Store.ConversationMessages")
		return collaborationapi.ConversationPage{}, erp.IssueExecutionFailed
	}
	page := collaborationapi.ConversationPage{
		IssueID:  issueID,
		Attempt:  attempt,
		HasMore:  hasMore,
		Attempts: append([]collaborationapi.ConversationAttempt{}, attempts...),
		Messages: append([]collaborationapi.ConversationMessage{}, messages...),
	}
	return page, nil
}
