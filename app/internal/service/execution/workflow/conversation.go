package issues

import (
	"context"
	"fmt"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
)

const (
	defaultConversationPage = 50
	maxConversationPage     = 200
)

// ConversationAttempt counts the messages attributed to one attempt. Attempt
// zero holds messages whose attempt was never recorded.
type ConversationAttempt struct {
	Attempt  int   `json:"attempt"`
	Messages int   `json:"messages"`
	LastSeq  int64 `json:"lastSeq"`
}

// ConversationPage is one bounded page of an issue conversation. It carries
// the per-attempt counts so a client can offer attempt filters without reading
// the transcript.
type ConversationPage struct {
	IssueID string `json:"issueId"`
	// Attempt is the attempt the page is limited to; zero means every attempt.
	Attempt  int                   `json:"attempt"`
	Attempts []ConversationAttempt `json:"attempts"`
	// Messages are oldest first.
	Messages []Message `json:"messages"`
	// HasMore reports that older messages match; pass the first message's
	// sequence as beforeSeq to read them.
	HasMore bool `json:"hasMore"`
}

// Conversation returns one page of an issue's conversation, newest page first.
// It is scoped to a project: an issue of another project is not found. An issue
// that never executed has no conversation and yields an empty page.
func (s *Service) Conversation(ctx context.Context, projectID, issueID string, attempt int, beforeSeq int64, limit int) (ConversationPage, error) {
	logger := s.log.WithName("Service.Conversation").WithValues("issue_id", issueID)
	if attempt < 0 || beforeSeq < 0 || limit < 0 {
		return ConversationPage{}, fmt.Errorf("%w: attempt, beforeSeq and limit cannot be negative", ErrInvalidRequest)
	}
	issue, err := s.board.WorkingIssue(ctx, issueID)
	if err != nil {
		return ConversationPage{}, s.boardError(err)
	}
	if issue.Project != projectID {
		return ConversationPage{}, ErrNotFound
	}
	page := ConversationPage{IssueID: issueID, Attempt: attempt, Attempts: []ConversationAttempt{}, Messages: []Message{}}
	s.mu.Lock()
	executed := s.executions[issueID] != nil
	s.mu.Unlock()
	if !executed {
		return page, nil
	}
	if limit == 0 {
		limit = defaultConversationPage
	}
	limit = min(limit, maxConversationPage)
	attempts, err := s.durable.ConversationAttempts(ctx, issueID)
	if err != nil {
		logger.Error(err, "Durable.ConversationAttempts")
		return ConversationPage{}, ErrExecutionFailed
	}
	for _, a := range attempts {
		page.Attempts = append(page.Attempts, ConversationAttempt{Attempt: a.Attempt, Messages: a.Messages, LastSeq: a.LastSeq})
	}
	found, err := s.durable.ConversationMessages(ctx, collmodel.ConversationQuery{IssueUID: issueID, Attempt: attempt, BeforeSeq: beforeSeq, Limit: limit})
	if err != nil {
		logger.Error(err, "Durable.ConversationMessages")
		return ConversationPage{}, ErrExecutionFailed
	}
	page.HasMore = found.HasMore
	for _, m := range found.Messages {
		page.Messages = append(page.Messages, conversationMessage(m))
	}
	return page, nil
}
