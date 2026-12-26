package delivery

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

const (
	DefaultParallelism = 4

	maxPasses    = 64
	eventWindow  = 100
	historyEvent = 50
	maxHistory   = 20

	firstRedrive = time.Second
	maxRedrive   = 5 * time.Minute
)

type Service interface {
	Start() error
	Close(ctx context.Context) error
	Preview(ctx context.Context, handoff exemodels.DeliveryHandoff) (api.PlanView, error)
	Prepare(ctx context.Context, handoff exemodels.DeliveryHandoff) error
	Resume(ctx context.Context, attemptID int64) error
	Retry(ctx context.Context, issueID, repositoryID, version int64) error
	Current(ctx context.Context, projectID, issueID int64) (api.View, bool, error)
	History(ctx context.Context, projectID, issueID int64, beforeAttempt, limit int) ([]api.View, error)
	Project(ctx context.Context, projectID int64) ([]api.View, error)
	Drive(ctx context.Context, deliveryID int64) error
	PullRequestStatus(ctx context.Context, projectID, issueID, repositoryID int64) (api.PullRequestStatus, error)
	// OnCompleted registers fn to run after a delivery completes. It may run
	// more than once for the same delivery, so fn must be idempotent.
	OnCompleted(fn func(issueID, attemptID int64, policy models.DeliveryPolicy))
}

type Store interface {
	Project(ctx context.Context, id int64) (projectapi.Project, error)
	SaveDeliveryPlan(ctx context.Context, plan api.Delivery) error
	Delivery(ctx context.Context, id int64) (api.Delivery, error)
	AttemptDelivery(ctx context.Context, attemptID int64) (api.Delivery, error)
	IssueDelivery(ctx context.Context, issueID int64, attemptNumber int) (api.Delivery, error)
	IssueDeliveries(ctx context.Context, issueID int64, beforeAttempt, limit int) ([]api.Delivery, error)
	ProjectDeliveries(ctx context.Context, projectID int64) ([]api.Delivery, error)
	OpenDeliveries(ctx context.Context) ([]api.Delivery, error)
	ChangeRepository(ctx context.Context, change api.Change) (models.DeliveryRepository, error)
	StartOperation(ctx context.Context, repositoryID int64, kind models.DeliveryOperationKind, intent models.DeliveryOperationData) (api.Operation, error)
	FinishOperation(ctx context.Context, repositoryID int64, kind models.DeliveryOperationKind, status models.DeliveryOperationStatus, result *models.DeliveryOperationData, failure string) error
	DeliveryEvents(ctx context.Context, deliveryID int64, limit int) ([]api.Event, error)
}

type Git interface {
	VerifySnapshot(ctx context.Context, dir string, reviewed workspace.Reviewed) (string, error)
	ExportPatch(ctx context.Context, dir string, reviewed workspace.Reviewed, destination string) error
	VerifyPatchFile(path, sha256sum string) error
	CommitBranch(ctx context.Context, dir string, reviewed workspace.Reviewed, branch, message string, at time.Time) (string, error)
	ResolveRemote(ctx context.Context, dir, targetBranch string) (workspace.Remote, error)
	TargetBranch(ctx context.Context, dir string) (string, error)
	Contains(ctx context.Context, dir, commit, branch string) (bool, error)
	Push(ctx context.Context, dir string, remote workspace.Remote, commit, branch string) error
	RemoteRef(ctx context.Context, dir string, remote workspace.Remote, ref string) (string, error)
}

type Provider interface {
	FindPullRequest(ctx context.Context, repository remote.Repository, head string) (remote.PullRequest, bool, error)
	CreateDraft(ctx context.Context, request remote.CreateRequest) (remote.PullRequest, error)
	Status(ctx context.Context, repository remote.Repository, number int) (remote.Status, error)
}

type Config struct {
	Store       Store
	Git         Git
	Provider    Provider
	PatchDir    string
	Notify      func(issueID int64)
	Log         logr.Logger
	Parallelism int
	Now         func() time.Time
}

type service struct {
	store       Store
	git         Git
	provider    Provider
	patchDir    string
	notify      func(int64)
	completed   func(issueID, attemptID int64, policy models.DeliveryPolicy)
	log         logr.Logger
	parallelism int
	now         func() time.Time
	// redriveDelay says how long to wait before driving a delivery again
	// after its n-th failure in a row.
	redriveDelay func(failures int) time.Duration

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu       sync.Mutex
	closed   bool
	running  map[int64]bool
	rerun    map[int64]bool
	failures map[int64]int
	locks    map[int64]*repositoryLock
}

type repositoryLock struct {
	mu    sync.Mutex
	users int
}

func New(ctx context.Context, cfg Config) (Service, error) {
	if cfg.Store == nil || cfg.Git == nil || cfg.Provider == nil || cfg.PatchDir == "" {
		return nil, errors.New("delivery service needs a store, git, provider and patch directory")
	}
	s := &service{
		store:       cfg.Store,
		git:         cfg.Git,
		provider:    cfg.Provider,
		patchDir:    cfg.PatchDir,
		notify:      cfg.Notify,
		log:         cfg.Log,
		parallelism: cfg.Parallelism,
		now:         cfg.Now,
		running:     map[int64]bool{},
		rerun:       map[int64]bool{},
		failures:    map[int64]int{},
		locks:       map[int64]*repositoryLock{},

		redriveDelay: backoff,
	}
	if s.parallelism <= 0 {
		s.parallelism = DefaultParallelism
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.notify == nil {
		s.notify = func(int64) {}
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	return s, nil
}

func (s *service) OnCompleted(fn func(issueID, attemptID int64, policy models.DeliveryPolicy)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.completed = fn
}

func (s *service) completedHook() func(issueID, attemptID int64, policy models.DeliveryPolicy) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.completed
}

func (s *service) Start() error {
	logger := s.log.WithName("Delivery.Start")
	deliveries, err := s.store.OpenDeliveries(s.ctx)
	if err != nil {
		logger.Error(err, "Store.OpenDeliveries")
		return err
	}
	for _, delivery := range deliveries {
		s.kick(delivery.ID)
	}
	return nil
}

func (s *service) Close(ctx context.Context) error {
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

func (s *service) kick(deliveryID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if s.running[deliveryID] {
		s.rerun[deliveryID] = true
		return
	}
	s.running[deliveryID] = true
	s.wg.Add(1)
	go s.drive(deliveryID)
}

func (s *service) drive(deliveryID int64) {
	defer s.wg.Done()
	for {
		err := s.Drive(s.ctx, deliveryID)
		s.settleDrive(deliveryID, err)
		s.mu.Lock()
		if !s.rerun[deliveryID] || s.closed {
			delete(s.running, deliveryID)
			delete(s.rerun, deliveryID)
			s.mu.Unlock()
			return
		}
		delete(s.rerun, deliveryID)
		s.mu.Unlock()
	}
}

// settleDrive keeps a delivery from staying RUNNING after a pass stopped on an
// error, such as a busy database: the error is logged and the delivery is
// driven again later, waiting longer after each failure in a row.
func (s *service) settleDrive(deliveryID int64, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		delete(s.failures, deliveryID)
		return
	}
	if s.closed || s.ctx.Err() != nil {
		return
	}
	s.failures[deliveryID]++
	failures := s.failures[deliveryID]
	delay := s.redriveDelay(failures)
	s.log.WithName("Delivery.drive").Error(err, "delivery stopped, driving it again later",
		"delivery_id", deliveryID, "failures", failures, "retry_in", delay.String())
	time.AfterFunc(delay, func() { s.kick(deliveryID) })
}

func backoff(failures int) time.Duration {
	delay := firstRedrive
	for i := 1; i < failures && delay < maxRedrive; i++ {
		delay *= 2
	}
	return min(delay, maxRedrive)
}

func (s *service) lockRepository(id int64) func() {
	s.mu.Lock()
	entry := s.locks[id]
	if entry == nil {
		entry = &repositoryLock{}
		s.locks[id] = entry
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
			delete(s.locks, id)
		}
	}
}
