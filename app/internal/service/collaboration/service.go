package collaboration

import (
	"context"
	"sync"
	"time"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Liveness interface {
	RequireLiveTurn(ctx context.Context, tx store.Tx, p runtimeapi.Principal) error
}

type Service struct {
	store      store.TxStore
	log        logr.Logger
	live       Liveness
	now        func() time.Time
	notifierMu sync.RWMutex
	onMessage  func(objectiveID string)
}

func New(storage store.TxStore, live Liveness, log logr.Logger) *Service {
	return &Service{
		store: storage,
		log:   log,
		live:  live,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) SetMessageNotifier(notify func(objectiveID string)) {
	s.notifierMu.Lock()
	defer s.notifierMu.Unlock()
	s.onMessage = notify
}

func (s *Service) notifyMessage(objectiveID string) {
	s.notifierMu.RLock()
	f := s.onMessage
	s.notifierMu.RUnlock()
	if f != nil {
		f(objectiveID)
	}
}

func (s *Service) tx(ctx context.Context, fn func(store.Tx) error) error {
	return s.store.Transaction(ctx, fn)
}

func (s *Service) translate(_ context.Context, operation string, err error) error {
	return store.Translate(s.log.WithName("collaboration"), operation, err)
}
