package collaboration

import (
	"context"
	"sync"
	"time"

	"github.com/go-logr/logr"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Liveness decides whether an agent's turn may still act. The runtime owns the
// turn credentials; collaboration asks it on the same transaction as the
// protected write, so a revoked or expired turn can never record a message.
type Liveness interface {
	RequireLiveTurn(ctx context.Context, tx store.Coordination, p coordination.Principal) error
}

// Service owns the collaboration mailbox of an execution: messages between its
// participants and the Director, hand-offs and structured reviews. It is safe
// for concurrent use.
type Service struct {
	store      store.TransactionalCoordination
	log        logr.Logger
	live       Liveness
	now        func() time.Time
	notifierMu sync.RWMutex
	onMessage  func(objectiveID string) // set by the message observer; must not block
}

// New returns a Service over an opened, migrated database.
func New(store store.TransactionalCoordination, live Liveness, log logr.Logger) *Service {
	return &Service{
		store: store,
		log:   log,
		live:  live,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// SetClock replaces the clock; tests only.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

// SetMessageNotifier installs a nonblocking callback before serving MCP or
// starting native turns. The notifier must not be replaced while running.
func (s *Service) SetMessageNotifier(notify func(objectiveID string)) {
	s.notifierMu.Lock()
	defer s.notifierMu.Unlock()
	s.onMessage = notify
}

// notifyMessage tells the message observer, if any, that an objective has new
// mail. It never blocks the caller.
func (s *Service) notifyMessage(objectiveID string) {
	s.notifierMu.RLock()
	f := s.onMessage
	s.notifierMu.RUnlock()
	if f != nil {
		f(objectiveID)
	}
}

func (s *Service) tx(ctx context.Context, fn func(store.Coordination) error) error {
	return s.store.Transaction(ctx, fn)
}

func (s *Service) translate(_ context.Context, operation string, err error) error {
	return store.Translate(s.log.WithName("collaboration"), operation, err)
}
