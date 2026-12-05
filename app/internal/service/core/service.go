package core

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// Service is the V2 domain service. It is safe for concurrent use; write
// transactions take SQLite's write lock at BEGIN (see SQLite configuration), so
// compare-and-swap checks inside a transaction cannot race.
type Service struct {
	store      store.TransactionalCoordination
	log        logr.Logger
	now        func() time.Time
	notifierMu sync.RWMutex
	onMessage  func(objectiveID string) // set by the wake coordinator; must not block

	credentialsMu    sync.Mutex
	credentials      map[string]string // sha256(process credential) -> session id
	credentialTokens map[string]string // sha256(process credential) -> credential, memory only
}

// New returns a Service over an opened, migrated database.
func New(store store.TransactionalCoordination, log logr.Logger) *Service {
	return &Service{
		store: store,
		log:   log,
		now:   func() time.Time { return time.Now().UTC() },
	}
}

// SetClock replaces the clock; tests only.
func (s *Service) SetClock(now func() time.Time) { s.now = now }

var idEncoding = base32.NewEncoding("abcdefghijklmnopqrstuvwxyz234567").WithPadding(base32.NoPadding)

func newID(prefix string) (string, error) {
	b := make([]byte, 10)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate %s identifier: %w", prefix, err)
	}
	return prefix + "_" + idEncoding.EncodeToString(b), nil
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// SetMessageNotifier installs a nonblocking callback before serving MCP or
// starting native turns. The notifier must not be replaced while running.
func (s *Service) SetMessageNotifier(notify func(objectiveID string)) {
	s.notifierMu.Lock()
	defer s.notifierMu.Unlock()
	s.onMessage = notify
}

// notifyMessage tells the wake coordinator, if any, that an objective has new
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
	if err == nil {
		return nil
	}
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if errors.Is(err, store.ErrStale) {
		return erp.Conflict
	}
	for _, expected := range []error{erp.Unauthenticated, erp.NotFound, erp.Conflict, erp.InvalidArgument,
		erp.Forbidden, erp.WakeBudgetExhausted, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(err, expected) {
			return err
		}
	}
	logger := s.log.WithName("core").WithValues("operation", operation)
	logger.Error(err, "collaboration operation failed")
	return erp.Internal
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", erp.InvalidArgument, fmt.Sprintf(format, a...))
}

func conflict(format string, a ...any) error {
	return fmt.Errorf("%w: %s", erp.Conflict, fmt.Sprintf(format, a...))
}

// Reserved handles that are never participants.
const (
	UsernameHuman  = "human"
	UsernameSystem = "system"
)

// usernameFor derives a participant username such as "codex-developer".
func usernameFor(agent, role string) string {
	r := strings.ToLower(strings.TrimSpace(role))
	r = strings.Map(func(c rune) rune {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			return c
		default:
			return '-'
		}
	}, r)
	return strings.ToLower(agent) + "-" + strings.Trim(r, "-")
}
