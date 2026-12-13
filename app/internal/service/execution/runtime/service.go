package runtime

import (
	"context"
	"strings"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Service owns an execution's runtime state: the generation's participants,
// their native sessions and turns, and the in-memory turn credentials. It is
// safe for concurrent use; write transactions take SQLite's write lock at
// BEGIN (see SQLite configuration), so compare-and-swap checks inside a
// transaction cannot race.
type Service struct {
	store       store.TxStore
	log         logr.Logger
	now         func() time.Time
	credentials credentialRegistry
	usage       UsageLedger
}

// UsageLedger stores the usage of a turn inside the transaction that records
// the turn, so the two never disagree.
type UsageLedger struct {
	Report func(ctx context.Context, tx store.Tx, turnID string, report []agent.Usage, now time.Time) error
	Lost   func(ctx context.Context, tx store.Tx, turnID string, report []agent.Usage, now time.Time) error
}

// New returns a Service over an opened, migrated database.
func New(storage store.TxStore, log logr.Logger, usage UsageLedger) *Service {
	return &Service{
		usage:       usage,
		store:       storage,
		log:         log,
		now:         func() time.Time { return time.Now().UTC() },
		credentials: newCredentialRegistry(),
	}
}

// SetClock replaces the clock; tests only.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

func (s *Service) tx(ctx context.Context, fn func(store.Tx) error) error {
	return s.store.Transaction(ctx, fn)
}

func (s *Service) translate(_ context.Context, operation string, err error) error {
	return store.Translate(s.log.WithName("runtime"), operation, err)
}

// usernameFor derives a participant username such as "codex-developer".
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
