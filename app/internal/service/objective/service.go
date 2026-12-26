// Package objective keeps the initiatives of a project: their documents and
// issues, the Owner's approval and acceptance, and the deterministic
// orchestration that starts and resumes their approved work (ADR-027).
package objective

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Store interface {
	ObjectiveID(ctx context.Context, ref string) (int64, error)
	Objectives(ctx context.Context, query api.Query) ([]api.Summary, error)
	Objective(ctx context.Context, id int64) (api.Objective, error)
	CreateObjective(ctx context.Context, create api.Create, uid string) (int64, error)
	UpdateObjective(ctx context.Context, update api.Update) error
	ApproveObjective(ctx context.Context, approve api.Approve, by api.By) error
	AcceptObjective(ctx context.Context, id int64, report api.DocumentRevision, issues []models.AcceptedIssue, by api.By) error
	SetOrchestration(ctx context.Context, id, version int64, state models.Orchestration, by api.By) error
	SetFollowUps(ctx context.Context, id int64, state models.FollowUps, by api.By) error
	AttachDocument(ctx context.Context, attach api.Attach) error
	GroupIssue(ctx context.Context, group api.Group) error
	PlanIssue(ctx context.Context, plan api.PlanIssue) error
	IssueDependencies(ctx context.Context, projectID int64) (map[int64][]int64, error)
	IssueState(ctx context.Context, id int64) (api.Issue, []api.Issue, error)
	RunningObjectives(ctx context.Context) ([]models.Objective, error)
	AffectedObjectives(ctx context.Context, issueID int64) ([]int64, error)
	RecordNote(ctx context.Context, objectiveID int64, note models.Message) (bool, error)
	ObjectiveNotes(ctx context.Context, uid string, limit int) ([]models.Message, error)
	NoteCarriers(ctx context.Context, uid string, limit int) ([]api.Carrier, error)
	SetPrimaryConversation(ctx context.Context, set api.SetConversation) error
	ConversationOptions(ctx context.Context, objectiveID int64) (api.ConversationOptions, error)
}

// Executions is the issue workflow, the same service the desktop uses.
type Executions interface {
	Start(ctx context.Context, req executionapi.StartRequest) (executionapi.Execution, error)
	Stop(ctx context.Context, issueID int64) (executionapi.Execution, error)
	Get(ctx context.Context, issueID int64) (executionapi.Execution, error)
	Accept(ctx context.Context, issueID int64, note string) (executionapi.Execution, error)
	Integrate(ctx context.Context, issueID int64, at string) ([]executionapi.IntegrationCheck, error)
}

type Config struct {
	Store      Store
	Executions Executions
	// Changed is told when an objective changes, for the desktop to refresh.
	Changed func(objectiveID int64)
	Log     logr.Logger
}

type Service struct {
	store      Store
	executions Executions
	changed    func(int64)
	log        logr.Logger

	ctx     context.Context
	cancel  context.CancelFunc
	stopped sync.WaitGroup
	wake    chan struct{}

	mu         sync.Mutex
	objectives map[int64]struct{}
	issues     map[int64]struct{}

	// dispatching serialises a look at an objective with the Owner's controls:
	// a Stop waits for a running dispatch, then stops what it started, and a
	// dispatch that follows reads the stopped state.
	dispatching sync.Mutex
	// retries holds when an objective is looked at again after a provider
	// refused its work. Only the worker uses it.
	retries map[int64]time.Time
}

// New starts the orchestration worker, which looks at every running objective
// once, so work that became ready just before an exit still starts.
func New(ctx context.Context, cfg Config) *Service {
	s := &Service{
		store:      cfg.Store,
		executions: cfg.Executions,
		changed:    cfg.Changed,
		log:        cfg.Log.WithName("objectives"),
		wake:       make(chan struct{}, 1),
		objectives: map[int64]struct{}{},
		issues:     map[int64]struct{}{},
		retries:    map[int64]time.Time{},
	}
	if s.changed == nil {
		s.changed = func(int64) {}
	}
	s.ctx, s.cancel = context.WithCancel(ctx)
	s.stopped.Add(1)
	go s.work()
	return s
}

// Close stops the worker and waits for it. Executions it started keep running
// under the workflow.
func (s *Service) Close() {
	s.cancel()
	s.stopped.Wait()
}

// Resolve turns a numeric id, key or UID into an objective id.
func (s *Service) Resolve(ctx context.Context, ref string) (int64, error) {
	logger := s.log.WithName("Service.Resolve")
	id, err := s.store.ObjectiveID(ctx, ref)
	if errors.Is(err, store.ErrMissing) {
		return 0, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.ObjectiveID")
		return 0, erp.Internal
	}
	return id, nil
}

func (s *Service) List(ctx context.Context, query api.Query) ([]api.Summary, error) {
	logger := s.log.WithName("Service.List").WithValues("project_id", query.ProjectID)
	objectives, err := s.store.Objectives(ctx, query)
	if err != nil {
		logger.Error(err, "Store.Objectives")
		return nil, erp.Internal
	}
	return objectives, nil
}

func (s *Service) Get(ctx context.Context, id int64) (api.Objective, error) {
	logger := s.log.WithName("Service.Get").WithValues("objective_id", id)
	objective, err := s.store.Objective(ctx, id)
	if errors.Is(err, store.ErrMissing) {
		return api.Objective{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Objective")
		return api.Objective{}, erp.Internal
	}
	return objective, nil
}

func (s *Service) Create(ctx context.Context, create api.Create) (api.Objective, error) {
	logger := s.log.WithName("Service.Create").WithValues("project_id", create.ProjectID)
	create.Title = strings.TrimSpace(create.Title)
	if create.ProjectID <= 0 {
		return api.Objective{}, erp.Invalidf("an objective belongs to a project")
	}
	if err := validText(create.Title, create.Description, create.Scope); err != nil {
		return api.Objective{}, err
	}
	id, err := s.store.CreateObjective(ctx, create, uuid.NewString())
	if errors.Is(err, store.ErrMissing) {
		return api.Objective{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.CreateObjective")
		return api.Objective{}, erp.Internal
	}
	s.changed(id)
	return s.Get(ctx, id)
}

func (s *Service) Update(ctx context.Context, update api.Update) (api.Objective, error) {
	logger := s.log.WithName("Service.Update").WithValues("objective_id", update.ObjectiveID)
	current, err := s.Get(ctx, update.ObjectiveID)
	if err != nil {
		return api.Objective{}, err
	}
	title, description, scope := current.Title, current.Description, current.Scope
	if update.Title != nil {
		title = strings.TrimSpace(*update.Title)
		update.Title = &title
	}
	if update.Description != nil {
		description = *update.Description
	}
	if update.Scope != nil {
		scope = *update.Scope
	}
	if err := validText(title, description, scope); err != nil {
		return api.Objective{}, err
	}
	err = s.store.UpdateObjective(ctx, update)
	if errors.Is(err, store.ErrStale) {
		return api.Objective{}, erp.Conflictf("%s changed since you read it; read it again and apply your change", current.Key)
	}
	if err != nil {
		logger.Error(err, "Store.UpdateObjective")
		return api.Objective{}, erp.Internal
	}
	s.changed(update.ObjectiveID)
	return s.Get(ctx, update.ObjectiveID)
}

func validText(title, description, scope string) error {
	if title == "" {
		return erp.Invalidf("an objective needs a title")
	}
	if len(title) > documentapi.MaxTitleBytes {
		return erp.Invalidf("the title is longer than %d bytes", documentapi.MaxTitleBytes)
	}
	if len(description) > api.MaxTextBytes || len(scope) > api.MaxTextBytes {
		return erp.Invalidf("the description and the scope are at most %d KiB each", api.MaxTextBytes/1024)
	}
	if !utf8.ValidString(title + description + scope) {
		return erp.Invalidf("an objective is UTF-8 text")
	}
	return nil
}

// Approve records the Owner's approval of exactly what was shown and lets the
// planned issues start. Only the Owner approves.
func (s *Service) Approve(ctx context.Context, approve api.Approve, by api.By) (api.Objective, error) {
	logger := s.log.WithName("Service.Approve").WithValues("objective_id", approve.ObjectiveID)
	if by.Actor != models.ActorHuman {
		return api.Objective{}, erp.Forbidden
	}
	s.dispatching.Lock()
	err := s.store.ApproveObjective(ctx, approve, by)
	s.dispatching.Unlock()
	if errors.Is(err, store.ErrMissing) {
		return api.Objective{}, erp.NotFound
	}
	if errors.Is(err, store.ErrPlanMissing) {
		return api.Objective{}, erp.Conflictf("the objective has no plan to approve; its Lead writes one first")
	}
	if errors.Is(err, store.ErrStale) {
		return api.Objective{}, erp.Conflictf("the objective or one of its documents changed since it was shown; review it again before approving")
	}
	if err != nil {
		logger.Error(err, "Store.ApproveObjective")
		return api.Objective{}, erp.Internal
	}
	s.changed(approve.ObjectiveID)
	s.enqueue(approve.ObjectiveID)
	return s.Get(ctx, approve.ObjectiveID)
}

// Accept accepts the delivered result: every reviewed issue that still waits
// for the Director, on exactly the review that was shown, and then the
// objective. A failure leaves the issues accepted so far accepted, and the
// same call goes on from there. Only the Owner accepts.
func (s *Service) Accept(ctx context.Context, accept api.Accept, by api.By) (api.Objective, error) {
	logger := s.log.WithName("Service.Accept").WithValues("objective_id", accept.ObjectiveID)
	if by.Actor != models.ActorHuman {
		return api.Objective{}, erp.Forbidden
	}
	s.dispatching.Lock()
	defer s.dispatching.Unlock()
	objective, err := s.Get(ctx, accept.ObjectiveID)
	if err != nil {
		return api.Objective{}, err
	}
	if objective.Stage == api.StageAccepted {
		return objective, nil
	}
	if len(objective.Blockers) > 0 {
		return api.Objective{}, erp.Conflictf("%s cannot be accepted yet: %s", objective.Key, strings.Join(objective.Blockers, "; "))
	}
	report, _ := objective.Report()
	if report.ID != accept.Report.DocumentID || report.Revision != accept.Report.Revision {
		return api.Objective{}, erp.Conflictf("the delivery report changed since it was shown; review it again before accepting")
	}
	var accepted []models.AcceptedIssue
	for _, issue := range objective.Issues {
		if !issue.Planned {
			continue
		}
		shown := slices.Contains(accept.Issues, api.ShownIssue{IssueID: issue.ID, ExecutionID: issue.ExecutionID, Review: issue.Review})
		if issue.Status != models.IssueStatusDone && !shown {
			return api.Objective{}, erp.Conflictf("%s changed since it was shown; review it again before accepting", issue.Key)
		}
		accepted = append(accepted, models.AcceptedIssue{IssueID: issue.ID, Key: issue.Key, ExecutionID: issue.ExecutionID, Review: issue.Review})
	}
	for _, issue := range objective.Issues {
		if !issue.Planned || issue.Status == models.IssueStatusDone {
			continue
		}
		if _, err := s.executions.Accept(models.WithActor(ctx, models.ActorHuman), issue.ID, accept.Note); err != nil {
			s.changed(objective.ID)
			return api.Objective{}, err
		}
	}
	by.Reason = accept.Note
	err = s.store.AcceptObjective(ctx, objective.ID, accept.Report, accepted, by)
	if errors.Is(err, store.ErrStale) {
		return api.Objective{}, erp.Conflictf("%s changed while it was accepted; review it again", objective.Key)
	}
	if err != nil {
		logger.Error(err, "Store.AcceptObjective")
		return api.Objective{}, erp.Internal
	}
	s.changed(objective.ID)
	return s.Get(ctx, objective.ID)
}

// Attach puts a document under an objective or makes it standalone. Only the
// Owner takes one from another objective.
func (s *Service) Attach(ctx context.Context, attach api.Attach) error {
	logger := s.log.WithName("Service.Attach").WithValues("document_id", attach.DocumentID, "objective_id", attach.ObjectiveID)
	if attach.Move && attach.By.Actor != models.ActorHuman {
		return erp.Forbidden
	}
	err := s.store.AttachDocument(ctx, attach)
	if errors.Is(err, store.ErrMissing) {
		return erp.Invalidf("the document and the objective must be in the same project")
	}
	if errors.Is(err, store.ErrStale) {
		return erp.Conflictf("the document belongs to another objective, or is a plan or report, which stays with its objective")
	}
	if err != nil {
		logger.Error(err, "Store.AttachDocument")
		return erp.Internal
	}
	s.changed(attach.ObjectiveID)
	return nil
}

// Group puts an issue under an objective or makes it standalone. It never
// authorizes the issue to start. Only the Owner takes an issue out of an
// objective.
func (s *Service) Group(ctx context.Context, group api.Group) error {
	logger := s.log.WithName("Service.Group").WithValues("issue_id", group.IssueID, "objective_id", group.ObjectiveID)
	issue, _, err := s.store.IssueState(ctx, group.IssueID)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.IssueState")
		return erp.Internal
	}
	if issue.ObjectiveID != 0 && issue.ObjectiveID != group.ObjectiveID && group.By.Actor != models.ActorHuman {
		return erp.Conflictf("%s belongs to another objective; the Owner moves it", issue.Key)
	}
	s.dispatching.Lock()
	err = s.store.GroupIssue(ctx, group)
	s.dispatching.Unlock()
	if errors.Is(err, store.ErrMissing) {
		return erp.Invalidf("the issue and the objective must be in the same project")
	}
	if errors.Is(err, store.ErrAgentBusy) {
		return erp.Conflictf("%s is running; stop it before moving it", issue.Key)
	}
	if errors.Is(err, store.ErrStale) {
		return erp.Conflictf("%s changed; try again", issue.Key)
	}
	if err != nil {
		logger.Error(err, "Store.GroupIssue")
		return erp.Internal
	}
	for _, id := range []int64{issue.ObjectiveID, group.ObjectiveID} {
		if id != 0 {
			s.changed(id)
		}
	}
	return nil
}

// SetConversation gives an objective its primary conversation. Only the Owner
// moves it.
func (s *Service) SetConversation(ctx context.Context, set api.SetConversation) (api.Objective, error) {
	logger := s.log.WithName("Service.SetConversation").WithValues("objective_id", set.ObjectiveID)
	if set.By.Actor != models.ActorHuman {
		return api.Objective{}, erp.Forbidden
	}
	s.dispatching.Lock()
	err := s.store.SetPrimaryConversation(ctx, set)
	s.dispatching.Unlock()
	var refused store.ConversationRefusedError
	if errors.As(err, &refused) {
		return api.Objective{}, erp.Invalidf("%s", refused.Reason)
	}
	if errors.Is(err, store.ErrMissing) {
		return api.Objective{}, erp.NotFound
	}
	if errors.Is(err, store.ErrStale) {
		return api.Objective{}, erp.Conflictf("the objective changed since you read it; try again")
	}
	if err != nil {
		logger.Error(err, "Store.SetPrimaryConversation")
		return api.Objective{}, erp.Internal
	}
	s.changed(set.ObjectiveID)
	// An objective that had no conversation gets the notes of its state there.
	s.enqueue(set.ObjectiveID)
	return s.Get(ctx, set.ObjectiveID)
}

// ConversationOptions lists what the primary conversation can be.
func (s *Service) ConversationOptions(ctx context.Context, id int64) (api.ConversationOptions, error) {
	logger := s.log.WithName("Service.ConversationOptions").WithValues("objective_id", id)
	options, err := s.store.ConversationOptions(ctx, id)
	if errors.Is(err, store.ErrMissing) {
		return api.ConversationOptions{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.ConversationOptions")
		return api.ConversationOptions{}, erp.Internal
	}
	return options, nil
}
