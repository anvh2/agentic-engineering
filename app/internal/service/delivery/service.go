package delivery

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
	DefaultParallelism = 4

	maxPasses    = 64
	eventWindow  = 100
	historyEvent = 50
)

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

type Provider interface {
	FindPullRequest(ctx context.Context, repository remote.Repository, head string) (remote.PullRequest, bool, error)
	CreateDraft(ctx context.Context, request remote.CreateRequest) (remote.PullRequest, error)
}

type Config struct {
	Store       store.Deliveries
	Git         Git
	Provider    Provider
	PatchDir    string
	Notify      func(issueUID string)
	Log         logr.Logger
	Parallelism int
	Now         func() time.Time
}

type Service struct {
	store       store.Deliveries
	git         Git
	provider    Provider
	patchDir    string
	notify      func(string)
	log         logr.Logger
	parallelism int
	now         func() time.Time

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu      sync.Mutex
	closed  bool
	running map[string]bool
	rerun   map[string]bool
	locks   map[string]*repositoryLock
	held    map[string]bool
}

func New(ctx context.Context, cfg Config) (*Service, error) {
	if cfg.Store == nil || cfg.Git == nil || cfg.Provider == nil || cfg.PatchDir == "" {
		return nil, errors.New("delivery service needs a store, git, provider and patch directory")
	}
	s := &Service{
		store:       cfg.Store,
		git:         cfg.Git,
		provider:    cfg.Provider,
		patchDir:    cfg.PatchDir,
		notify:      cfg.Notify,
		log:         cfg.Log.WithName("deliveries"),
		parallelism: cfg.Parallelism,
		now:         cfg.Now,
		running:     make(map[string]bool),
		rerun:       make(map[string]bool),
		locks:       make(map[string]*repositoryLock),
		held:        make(map[string]bool),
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

func (s *Service) Start() error {
	logger := s.log.WithName("Service.Start")
	if err := s.Recover(s.ctx); err != nil {
		logger.Error(err, "Recover")
		return err
	}
	return nil
}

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
