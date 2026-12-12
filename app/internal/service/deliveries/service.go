// Package deliveries runs Delivery Management: it plans the delivery of an
// accepted execution attempt, runs each repository's deterministic operations,
// enforces dependency gates and separate merge authorization, and recovers
// interrupted work after a restart. It never starts an agent: a retry repeats
// the delivery of the exact content the Director reviewed.
package deliveries

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	// DefaultCheckInterval is how often an open pull request is read again.
	DefaultCheckInterval = 30 * time.Second
	// DefaultParallelism bounds the repositories one group delivers at once.
	DefaultParallelism = 4

	dueBatch     = 50
	maxPasses    = 64
	eventWindow  = 100
	historyEvent = 50
)

// Git is what the service needs from the local repositories.
type Git interface {
	VerifySnapshot(ctx context.Context, dir string, reviewed workspace.Reviewed) (string, error)
	ExportPatch(ctx context.Context, dir string, reviewed workspace.Reviewed, destination string) error
	VerifyPatchFile(path, sha256sum string) error
	CommitBranch(ctx context.Context, dir string, reviewed workspace.Reviewed, branch, message string, at time.Time) (string, error)
	ResolveRemote(ctx context.Context, dir, targetBranch string) (workspace.Remote, error)
	TargetBranch(ctx context.Context, dir string) (string, error)
	Push(ctx context.Context, dir string, remote workspace.Remote, commit, branch string) error
	RemoteRef(ctx context.Context, dir string, remote workspace.Remote, ref string) (string, error)
}

// Provider is what the service needs from the hosting provider.
type Provider interface {
	FindPullRequest(ctx context.Context, repository remote.Repository, head string) (remote.PullRequest, bool, error)
	CreateDraft(ctx context.Context, request remote.CreateRequest) (remote.PullRequest, error)
	Status(ctx context.Context, repository remote.Repository, number int) (remote.Status, error)
	MarkReady(ctx context.Context, repository remote.Repository, number int) error
	Merge(ctx context.Context, repository remote.Repository, number int, expectedHead string) (remote.PullRequest, error)
}

// Registry answers whether a downstream repository can resolve a module version.
type Registry interface {
	Available(ctx context.Context, downstreamDir, module, version string) (bool, error)
}

// Config wires a Service. Store, Git, Provider and Registry are required.
type Config struct {
	Store    store.Deliveries
	Git      Git
	Provider Provider
	Registry Registry
	// PatchDir receives exported patches, under one directory per group.
	PatchDir string
	// Notify reports that an issue's delivery changed. It must not block.
	Notify func(issueUID string)
	Log    logr.Logger
	// CheckInterval is how often open pull requests and unpassed package gates
	// are read again; zero selects DefaultCheckInterval.
	CheckInterval time.Duration
	// Parallelism bounds the repositories delivered at once; zero selects
	// DefaultParallelism.
	Parallelism int
	// Now is the clock; nil selects time.Now.
	Now func() time.Time
}

// Service is safe for concurrent use. Per-call state lives in locals; the
// fields below are dependencies, configuration and the driver registry.
type Service struct {
	store       store.Deliveries
	git         Git
	provider    Provider
	registry    Registry
	patchDir    string
	notify      func(string)
	log         logr.Logger
	interval    time.Duration
	parallelism int
	now         func() time.Time

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	running map[string]bool            // group UID: a driver is active
	rerun   map[string]bool            // group UID: another pass was requested while one ran
	locks   map[string]*repositoryLock // entries exist while held or awaited
	held    map[string]bool            // issue UID: no delivery may proceed
}

// New returns a Service whose drivers and poller live within ctx until Close.
func New(ctx context.Context, cfg Config) (*Service, error) {
	if cfg.Store == nil || cfg.Git == nil || cfg.Provider == nil || cfg.Registry == nil || cfg.PatchDir == "" {
		return nil, errors.New("delivery service needs a store, git, provider, registry and patch directory")
	}
	s := &Service{
		store:       cfg.Store,
		git:         cfg.Git,
		provider:    cfg.Provider,
		registry:    cfg.Registry,
		patchDir:    cfg.PatchDir,
		notify:      cfg.Notify,
		log:         cfg.Log.WithName("deliveries"),
		interval:    cfg.CheckInterval,
		parallelism: cfg.Parallelism,
		now:         cfg.Now,
		running:     make(map[string]bool),
		rerun:       make(map[string]bool),
		locks:       make(map[string]*repositoryLock),
		held:        make(map[string]bool),
	}
	if s.interval <= 0 {
		s.interval = DefaultCheckInterval
	}
	if s.parallelism <= 0 {
		s.parallelism = DefaultParallelism
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.notify == nil {
		s.notify = func(string) {}
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	return s, nil
}

// Start recovers interrupted deliveries and begins polling open pull requests.
func (s *Service) Start() error {
	logger := s.log.WithName("Service.Start")
	if err := s.Recover(s.ctx); err != nil {
		logger.Error(err, "Recover")
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.wg.Add(1)
	go s.poll()
	return nil
}

// Close stops the poller and every driver, and waits for them to exit.
func (s *Service) Close(ctx context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	s.cancel()
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Hold stops every delivery step of the issues for the life of this service.
// Their records stay as they are. It is for issues whose execution cannot be
// read: what was reviewed and accepted can then not be confirmed.
func (s *Service) Hold(issueUIDs ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, uid := range issueUIDs {
		s.held[uid] = true
	}
}

func (s *Service) isHeld(issueUID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.held[issueUID]
}

// poll reads due pull requests until the service closes.
func (s *Service) poll() {
	defer s.wg.Done()
	logger := s.log.WithName("Service.poll")
	ticker := time.NewTicker(min(s.interval, 15*time.Second))
	defer ticker.Stop()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
		}
		due, err := s.store.DueDeliveries(s.ctx, s.now(), dueBatch)
		if err != nil {
			logger.Error(err, "Store.DueDeliveries")
			continue
		}
		for _, ref := range due {
			s.Kick(ref.GroupUID)
		}
	}
}

// Kick asks for a delivery pass of the group in the background. Requests that
// arrive while a pass runs fold into one more pass, so none is lost.
func (s *Service) Kick(groupUID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.running[groupUID] {
		s.rerun[groupUID] = true
		return
	}
	s.running[groupUID] = true
	s.wg.Add(1)
	go s.drive(groupUID)
}

func (s *Service) drive(groupUID string) {
	defer s.wg.Done()
	for {
		// Drive logs what it produces; an error only ends this pass.
		_ = s.Drive(s.ctx, groupUID)
		s.mu.Lock()
		if !s.rerun[groupUID] || s.closed {
			delete(s.running, groupUID)
			delete(s.rerun, groupUID)
			s.mu.Unlock()
			return
		}
		delete(s.rerun, groupUID)
		s.mu.Unlock()
	}
}

// Recover resumes every open delivery after a restart. An operation whose
// outcome was never recorded is repeated by its step, which reconciles with
// the remote first, so a crash never produces a duplicate commit or pull request.
func (s *Service) Recover(ctx context.Context) error {
	logger := s.log.WithName("Service.Recover")
	groups, err := s.store.OpenDeliveries(ctx)
	if err != nil {
		logger.Error(err, "Store.OpenDeliveries")
		return err
	}
	for _, group := range groups {
		s.Kick(group.UID)
	}
	return nil
}

// repositoryLock serializes one repository's state machine. users counts both
// the holder and any waiters, under Service.mu.
type repositoryLock struct {
	mu    sync.Mutex
	users int
}

func (s *Service) lockRepository(uid string) func() {
	s.mu.Lock()
	entry := s.locks[uid]
	if entry == nil {
		entry = &repositoryLock{}
		s.locks[uid] = entry
	}
	entry.users++
	s.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		s.mu.Lock()
		defer s.mu.Unlock()
		entry.users--
		if entry.users == 0 {
			delete(s.locks, uid)
		}
	}
}
