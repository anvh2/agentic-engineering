package runtime

import (
	"context"
	"strings"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Service struct {
	store       store.TxStore
	log         logr.Logger
	now         func() time.Time
	credentials credentialRegistry
	usage       UsageLedger
}

type UsageLedger struct {
	Report func(ctx context.Context, tx store.Tx, turnID string, report []agent.Usage, now time.Time) error
	Lost   func(ctx context.Context, tx store.Tx, turnID string, report []agent.Usage, now time.Time) error
}

func New(storage store.TxStore, log logr.Logger, usage UsageLedger) *Service {
	return &Service{
		usage:       usage,
		store:       storage,
		log:         log,
		now:         func() time.Time { return time.Now().UTC() },
		credentials: newCredentialRegistry(),
	}
}

func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) tx(ctx context.Context, fn func(store.Tx) error) error {
	return s.store.Transaction(ctx, fn)
}

func (s *Service) translate(_ context.Context, operation string, err error) error {
	return store.Translate(s.log.WithName("runtime"), operation, err)
}

func usernameFor(agentName, role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	r = strings.Map(func(c rune) rune {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			return c
		default:
			return '-'
		}
	}, r)
	return strings.ToLower(agentName) + "-" + strings.Trim(r, "-")
}
