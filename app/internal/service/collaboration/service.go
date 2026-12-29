package collaboration

import (
	"context"
	"sync"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Service interface {
	SendMessage(ctx context.Context, principal executionapi.Principal, input api.SendMessageInput) (models.Message, error)
	PostHumanMessage(ctx context.Context, issueID int64, to, body, key string) (models.Message, error)
	PostLeadMessage(ctx context.Context, issueID int64, lead, to, body, key string) (models.Message, error)
	PostNotice(ctx context.Context, executionID, attemptID int64, key, body string) error
	ReadMessages(ctx context.Context, principal executionapi.Principal, afterID int64, limit int) (api.MessagePage, error)
	UnreadMessages(ctx context.Context, participantID int64, maxBytes int) (api.MessagePage, error)
	MarkFetched(ctx context.Context, participantID, messageID int64) error
	HandOff(ctx context.Context, input api.HandoffInput) error
	SubmitReview(ctx context.Context, principal executionapi.Principal, input api.SubmitReviewInput) (models.Message, error)
	Conversation(ctx context.Context, projectID int64, query api.ConversationQuery) (api.ConversationPage, error)
	SetMessageNotifier(notify func(executionID int64))
}

type Store interface {
	LiveTurn(ctx context.Context, turnID int64) (executionapi.Principal, error)
	Issue(ctx context.Context, id int64) (workapi.Issue, error)
	ActiveExecution(ctx context.Context, issueID int64) (models.Execution, error)
	Attempts(ctx context.Context, executionID int64) ([]models.ExecutionAttempt, error)
	Participant(ctx context.Context, id int64) (models.ExecutionParticipant, error)
	Participants(ctx context.Context, executionID int64) ([]models.ExecutionParticipant, error)
	AdvanceReadCursor(ctx context.Context, participantID, messageID int64) error
	ExecutionConversation(ctx context.Context, executionID int64) (models.Conversation, error)
	SaveMessage(ctx context.Context, message models.Message) (models.Message, bool, error)
	Inbox(ctx context.Context, executionID int64, username string, afterID int64, limit int) ([]models.Message, error)
	HasHandoff(ctx context.Context, executionID int64) (bool, error)
	Review(ctx context.Context, key string) (models.Message, error)
	Reviews(ctx context.Context, executionID int64) ([]models.Message, error)
	Execution(ctx context.Context, id int64) (models.Execution, error)
	IssueMessages(ctx context.Context, query api.ConversationQuery) ([]api.Message, bool, error)
	IssueAttempts(ctx context.Context, issueID int64) ([]api.Attempt, error)
}

type service struct {
	store      Store
	log        logr.Logger
	notifierMu sync.RWMutex
	reviewMu   sync.Mutex
	onMessage  func(executionID int64)
}

func New(store Store, log logr.Logger) Service {
	return &service{store: store, log: log}
}

func (s *service) SetMessageNotifier(notify func(executionID int64)) {
	s.notifierMu.Lock()
	defer s.notifierMu.Unlock()
	s.onMessage = notify
}

func (s *service) notifyMessage(executionID int64) {
	s.notifierMu.RLock()
	notify := s.onMessage
	s.notifierMu.RUnlock()
	if notify != nil {
		notify(executionID)
	}
}
