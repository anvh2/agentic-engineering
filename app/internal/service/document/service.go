// Package document keeps project documents: Markdown in append-only
// revisions, approved by the Owner one revision at a time, and the plan
// orchestration that starts a plan's ready issues after approval (ADR-022).
package document

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

type Service interface {
	List(ctx context.Context, query api.Query) ([]api.Summary, error)
	// Resolve turns a numeric id, key or UID into a document id.
	Resolve(ctx context.Context, ref string) (int64, error)
	// Get reads a document with the content of revision, the latest when
	// revision is zero.
	Get(ctx context.Context, id, revision int64) (api.Document, error)
	Create(ctx context.Context, create api.Create) (api.Document, error)
	Update(ctx context.Context, update api.Update) (api.Document, error)
	// Approve records the Owner's approval of the latest revision. Only the
	// desktop calls it; no agent can approve.
	Approve(ctx context.Context, id, revision int64) (api.Document, error)
	// Orchestrate pauses, resumes or stops the start of a plan's ready
	// issues. Stop also stops the plan's running executions.
	Orchestrate(ctx context.Context, id int64, state models.Orchestration) (api.Document, error)
	// LinkIssue ties an issue to a plan's approved revision.
	LinkIssue(ctx context.Context, link api.IssueLink) error
	// MayStart refuses to start an issue of a plan that is not approved, not
	// running, or whose dependencies are not done. Issues outside every plan
	// pass.
	MayStart(ctx context.Context, issueID int64) error
	// MayStartAfterReview is MayStart for a Lead that integrated reviewed
	// work: a dependency that is not done passes when reviewed reports that
	// its independent review approved it and only the Director's acceptance
	// is missing. It returns the keys of the dependencies it relied on.
	MayStartAfterReview(ctx context.Context, issueID int64, reviewed api.Reviewed) ([]string, error)
	Templates() []api.Template
	ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error)
	IssuePlans(ctx context.Context, projectID int64) ([]api.IssuePlan, error)
	// AddEvidence appends a verification record to a plan. The recorder and
	// its role come from the caller's authenticated agent.
	AddEvidence(ctx context.Context, add api.AddEvidence) (api.Evidence, error)
	// Evidence lists a plan's records without image bytes.
	Evidence(ctx context.Context, plan int64, filter api.EvidenceFilter) ([]api.Evidence, error)
	// EvidenceItem reads one record, such as EV-3, with its image bytes.
	EvidenceItem(ctx context.Context, plan int64, key string) (api.Evidence, error)
	// SetFollowUps turns a plan's Lead follow-ups on or off (Owner only).
	SetFollowUps(ctx context.Context, id int64, state models.FollowUps) (api.Document, error)
	// FollowUp reads where a plan's follow-ups stand.
	FollowUp(ctx context.Context, id int64) (api.FollowUp, error)
	// DueFollowUps lists the running plans whose Lead has a follow-up due.
	DueFollowUps(ctx context.Context) ([]api.FollowUp, error)
	// SetHome gives a plan its home conversation (Owner only).
	SetHome(ctx context.Context, home api.SetHome) (api.Document, error)
	// HomeOptions lists where a plan's home can be.
	HomeOptions(ctx context.Context, id int64) (api.HomeOptions, error)
	// IssueChanged is the issue change notification. It never blocks; the
	// plan of the issue is looked at by the orchestration worker.
	IssueChanged(issueID int64)
	Close()
}

type Store interface {
	Documents(ctx context.Context, query api.Query) ([]api.Summary, error)
	DocumentID(ctx context.Context, ref string) (int64, error)
	Document(ctx context.Context, id, number int64) (api.Document, error)
	CreateDocument(ctx context.Context, create api.Create, uid, revisionUID string) (int64, error)
	ReviseDocument(ctx context.Context, update api.Update, revisionUID string) (int64, error)
	ApproveDocumentRevision(ctx context.Context, id, number int64, by string) error
	SetOrchestration(ctx context.Context, id int64, state models.Orchestration) error
	SetFollowUps(ctx context.Context, id int64, state models.FollowUps) error
	RecordPlanEvent(ctx context.Context, note models.Message) (bool, error)
	PlanNotes(ctx context.Context, documentID int64, limit int) ([]models.Message, error)
	PlanCarriers(ctx context.Context, uid, key string, limit int) ([]api.Carrier, error)
	SetPlanHome(ctx context.Context, home api.SetHome) error
	PlanHome(ctx context.Context, conversationID int64) (api.Conversation, error)
	PlanHomeOptions(ctx context.Context, documentID int64) (api.HomeOptions, error)
	LinkIssue(ctx context.Context, link api.IssueLink) error
	IssuePlan(ctx context.Context, issueID int64) (models.Document, models.DocumentLink, bool, error)
	PlanIssueLinks(ctx context.Context, id int64) ([]models.DocumentLink, error)
	RunningPlans(ctx context.Context) ([]models.Document, error)
	ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error)
	IssuePlans(ctx context.Context, projectID int64) ([]api.IssuePlan, error)
	Project(ctx context.Context, id int64) (projectapi.Project, error)
	AddEvidence(ctx context.Context, record api.EvidenceRecord, uid string) (api.Evidence, error)
	Evidence(ctx context.Context, plan int64, filter api.EvidenceFilter) ([]api.Evidence, error)
	EvidenceItem(ctx context.Context, plan, number int64) (api.Evidence, error)
	Issue(ctx context.Context, id int64) (workapi.Issue, error)
}

// Executions starts, stops and reads issue executions: the issue workflow,
// the same service the desktop Start and Stop use.
type Executions interface {
	Start(ctx context.Context, req executionapi.StartRequest) (executionapi.Execution, error)
	Stop(ctx context.Context, issueID int64) (executionapi.Execution, error)
	Get(ctx context.Context, issueID int64) (executionapi.Execution, error)
}

type Config struct {
	Store Store
	// Executions is set once the issue workflow exists; without it nothing
	// is started or stopped.
	Executions func() Executions
	// TemplateDir holds Markdown templates that add to or replace the
	// built-in ones, one file per template.
	TemplateDir string
	// CommitExists reports whether a repository directory holds a commit; it
	// runs git with its command timeout. Without it no commit can be named.
	CommitExists func(ctx context.Context, dir, sha string) (bool, error)
	// Changed is told when a document changes, for the desktop to refresh.
	Changed func(documentID int64)
	Log     logr.Logger
}

type service struct {
	cfg Config
	log logr.Logger

	mu      sync.Mutex
	pending map[int64]struct{}
	// dispatching serialises a look at a plan with the Owner's Pause and
	// Stop: a Stop waits for a running dispatch, then stops what it started,
	// and a dispatch that follows reads the stopped state.
	dispatching sync.Mutex
	wake        chan struct{}
	done        chan struct{}
	closed      bool
	stopped     sync.WaitGroup
}

// New starts the orchestration worker. It reconciles the running plans once,
// so a dependency finished just before an exit still starts its dependents.
func New(cfg Config) Service {
	s := &service{cfg: cfg, log: cfg.Log.WithName("documents"), pending: map[int64]struct{}{}, wake: make(chan struct{}, 1), done: make(chan struct{})}
	s.stopped.Add(1)
	go s.work()
	go s.reconcile()
	return s
}

func (s *service) List(ctx context.Context, query api.Query) ([]api.Summary, error) {
	if query.Type != "" && !slices.Contains(models.DocumentTypes, query.Type) {
		return nil, erp.Invalidf("unknown document type %q", query.Type)
	}
	documents, err := s.cfg.Store.Documents(ctx, query)
	return documents, s.storeError(err, "Store.Documents")
}

func (s *service) Resolve(ctx context.Context, ref string) (int64, error) {
	id, err := s.cfg.Store.DocumentID(ctx, ref)
	return id, s.storeError(err, "Store.DocumentID")
}

func (s *service) Get(ctx context.Context, id, revision int64) (api.Document, error) {
	document, err := s.cfg.Store.Document(ctx, id, revision)
	return document, s.storeError(err, "Store.Document")
}

func (s *service) Create(ctx context.Context, create api.Create) (api.Document, error) {
	create.Title = strings.TrimSpace(create.Title)
	if create.Type == "" {
		create.Type = models.DocumentTypeGeneral
	}
	if !slices.Contains(models.DocumentTypes, create.Type) {
		return api.Document{}, erp.Invalidf("unknown document type %q", create.Type)
	}
	if create.ProjectID <= 0 {
		return api.Document{}, erp.Invalidf("a document belongs to a project")
	}
	if err := validText(create.Title, create.Content, create.Note); err != nil {
		return api.Document{}, err
	}
	if err := s.checkNewReport(ctx, &create); err != nil {
		return api.Document{}, err
	}
	id, err := s.cfg.Store.CreateDocument(ctx, create, uuid.NewString(), uuid.NewString())
	if err != nil {
		return api.Document{}, s.storeError(err, "Store.CreateDocument")
	}
	s.changed(id)
	return s.Get(ctx, id, 0)
}

func (s *service) Update(ctx context.Context, update api.Update) (api.Document, error) {
	update.Title = strings.TrimSpace(update.Title)
	current, err := s.Get(ctx, update.DocumentID, 0)
	if err != nil {
		return api.Document{}, err
	}
	if update.Title == "" {
		update.Title = current.Title
	}
	if err := validText(update.Title, update.Content, update.Note); err != nil {
		return api.Document{}, err
	}
	if err := s.checkUpdatedReport(ctx, current, &update); err != nil {
		return api.Document{}, err
	}
	if _, err := s.cfg.Store.ReviseDocument(ctx, update, uuid.NewString()); err != nil {
		if errors.Is(err, store.ErrStale) {
			return api.Document{}, erp.Conflictf("revision %d is not the latest; read the document again and apply your change to the latest revision", update.Base)
		}
		return api.Document{}, s.storeError(err, "Store.ReviseDocument")
	}
	s.changed(update.DocumentID)
	return s.Get(ctx, update.DocumentID, 0)
}

func validText(title, content, note string) error {
	switch {
	case title == "":
		return erp.Invalidf("a document needs a title")
	case len(title) > api.MaxTitleBytes:
		return erp.Invalidf("the title is longer than %d bytes", api.MaxTitleBytes)
	case len(content) > api.MaxContentBytes:
		return erp.Invalidf("the Markdown is longer than %d KiB", api.MaxContentBytes/1024)
	case len(note) > api.MaxNoteBytes:
		return erp.Invalidf("the note is longer than %d bytes", api.MaxNoteBytes)
	case !utf8.ValidString(title + content + note):
		return erp.Invalidf("a document is UTF-8 text")
	}
	return nil
}

func (s *service) Approve(ctx context.Context, id, revision int64) (api.Document, error) {
	if err := s.cfg.Store.ApproveDocumentRevision(ctx, id, revision, api.OwnerAuthor); err != nil {
		if errors.Is(err, store.ErrStale) {
			return api.Document{}, erp.Conflictf("revision %d is no longer the latest; review the latest revision before approving", revision)
		}
		return api.Document{}, s.storeError(err, "Store.ApproveDocumentRevision")
	}
	s.changed(id)
	s.enqueue(id)
	return s.Get(ctx, id, 0)
}

func (s *service) Orchestrate(ctx context.Context, id int64, state models.Orchestration) (api.Document, error) {
	if !slices.Contains([]models.Orchestration{models.OrchestrationRunning, models.OrchestrationPaused, models.OrchestrationStopped}, state) {
		return api.Document{}, erp.Invalidf("orchestration is RUNNING, PAUSED or STOPPED")
	}
	s.dispatching.Lock()
	err := s.cfg.Store.SetOrchestration(ctx, id, state)
	if err == nil && state == models.OrchestrationStopped {
		s.stopExecutions(ctx, id)
	}
	s.dispatching.Unlock()
	if err != nil {
		if errors.Is(err, store.ErrStale) {
			return api.Document{}, erp.Conflictf("approve a revision of the plan before running it")
		}
		return api.Document{}, s.storeError(err, "Store.SetOrchestration")
	}
	s.changed(id)
	if state == models.OrchestrationRunning {
		s.enqueue(id)
	}
	return s.Get(ctx, id, 0)
}

// stopExecutions stops every running execution of the plan, with the
// workflow's own Stop: the work, worktrees and sessions stay, and nothing
// resumes on its own.
func (s *service) stopExecutions(ctx context.Context, id int64) {
	executions := s.executions()
	if executions == nil {
		return
	}
	links, err := s.cfg.Store.PlanIssueLinks(ctx, id)
	if err != nil {
		s.log.Error(err, "Store.PlanIssueLinks", "document_id", id)
		return
	}
	for _, link := range links {
		current, err := executions.Get(ctx, link.TargetID)
		if err != nil || current.ID == 0 || !current.Active {
			continue
		}
		if _, err := executions.Stop(ctx, link.TargetID); err != nil {
			s.log.Error(err, "Executions.Stop", "document_id", id, "issue_id", link.TargetID)
		}
	}
}

func (s *service) LinkIssue(ctx context.Context, link api.IssueLink) error {
	if slices.Contains(link.DependsOn, link.IssueID) {
		return erp.Invalidf("an issue cannot depend on itself")
	}
	links, err := s.cfg.Store.PlanIssueLinks(ctx, link.DocumentID)
	if err != nil {
		return s.storeError(err, "Store.PlanIssueLinks")
	}
	edges := map[int64][]int64{link.IssueID: link.DependsOn}
	for _, existing := range links {
		if existing.TargetID != link.IssueID {
			edges[existing.TargetID] = existing.DependsOn
		}
	}
	if cyclic(edges) {
		return erp.Invalidf("the dependencies form a cycle")
	}
	err = s.cfg.Store.LinkIssue(ctx, link)
	switch {
	case errors.Is(err, store.ErrStale):
		return erp.Conflictf("the issue belongs to another plan, or the plan has no approved revision; issues are created from an approved plan")
	case errors.Is(err, store.ErrRevisionPending):
		return erp.Conflictf("the latest revision of the plan awaits the Owner's approval; new issues are created after it is approved")
	case errors.Is(err, store.ErrMissing):
		return erp.Invalidf("the plan, the issue and its dependencies must be in the same project")
	case err != nil:
		return s.storeError(err, "Store.LinkIssue")
	}
	s.changed(link.DocumentID)
	s.enqueue(link.DocumentID)
	return nil
}

// cyclic reports whether dependencies loop, which would block the issues on
// the loop for ever.
func cyclic(edges map[int64][]int64) bool {
	state := map[int64]int{}
	var visit func(int64) bool
	visit = func(node int64) bool {
		switch state[node] {
		case 1:
			return true
		case 2:
			return false
		}
		state[node] = 1
		for _, next := range edges[node] {
			if visit(next) {
				return true
			}
		}
		state[node] = 2
		return false
	}
	for node := range edges {
		if visit(node) {
			return true
		}
	}
	return false
}

func (s *service) MayStart(ctx context.Context, issueID int64) error {
	_, err := s.mayStart(ctx, issueID, nil)
	return err
}

func (s *service) MayStartAfterReview(ctx context.Context, issueID int64, reviewed api.Reviewed) ([]string, error) {
	if reviewed == nil {
		return nil, erp.Invalidf("a start after review needs the review state")
	}
	return s.mayStart(ctx, issueID, reviewed)
}

// mayStart checks the plan of an issue before a start. With reviewed, a
// dependency that is not done but reviewed does not block; its key is
// returned so the start can say what it relied on.
func (s *service) mayStart(ctx context.Context, issueID int64, reviewed api.Reviewed) ([]string, error) {
	plan, link, found, err := s.cfg.Store.IssuePlan(ctx, issueID)
	if err != nil {
		return nil, s.storeError(err, "Store.IssuePlan")
	}
	if !found {
		if reviewed != nil {
			return nil, erp.Conflictf("the issue belongs to no plan; a start after review is for plan issues with dependencies")
		}
		return nil, nil
	}
	switch {
	case plan.ApprovedRevision == 0:
		return nil, erp.Conflictf("%s has no approved revision; the Owner approves the plan before its work starts", plan.Key)
	case plan.Orchestration == models.OrchestrationPaused || plan.Orchestration == models.OrchestrationStopped:
		return nil, erp.Conflictf("the orchestration of %s is %s; the Owner resumes it", plan.Key, strings.ToLower(string(plan.Orchestration)))
	}
	waiting, err := s.notDone(ctx, link)
	if err != nil {
		return nil, err
	}
	if reviewed == nil {
		if len(waiting) > 0 {
			return nil, erp.Conflictf("the issue waits for %s to be done", strings.Join(keys(waiting), ", "))
		}
		return nil, nil
	}
	var relied, blocking []string
	for _, dependency := range waiting {
		ok, err := reviewed(ctx, dependency.ID)
		if err != nil {
			return nil, err
		}
		if ok {
			relied = append(relied, dependency.Key)
			continue
		}
		blocking = append(blocking, dependency.Key)
	}
	if len(blocking) > 0 {
		return nil, erp.Conflictf("the issue waits for %s: not done and not approved by an independent review", strings.Join(blocking, ", "))
	}
	return relied, nil
}

func keys(issues []workapi.Issue) []string {
	out := make([]string, len(issues))
	for i, issue := range issues {
		out[i] = issue.Key
	}
	return out
}

// waitingFor returns the keys of the dependencies that are not done.
func (s *service) waitingFor(ctx context.Context, link models.DocumentLink) ([]string, error) {
	waiting, err := s.notDone(ctx, link)
	return keys(waiting), err
}

// notDone returns the dependencies of a plan issue that are not done.
func (s *service) notDone(ctx context.Context, link models.DocumentLink) ([]workapi.Issue, error) {
	var waiting []workapi.Issue
	for _, dependency := range link.DependsOn {
		issue, err := s.cfg.Store.Issue(ctx, dependency)
		if errors.Is(err, store.ErrMissing) {
			continue
		}
		if err != nil {
			return nil, s.storeError(err, "Store.Issue")
		}
		if issue.Status != models.IssueStatusDone {
			waiting = append(waiting, issue)
		}
	}
	return waiting, nil
}

// IssuePlans lists the plan of every issue of a project that has one.
func (s *service) IssuePlans(ctx context.Context, projectID int64) ([]api.IssuePlan, error) {
	plans, err := s.cfg.Store.IssuePlans(ctx, projectID)
	return plans, s.storeError(err, "Store.IssuePlans")
}

func (s *service) ConversationDocuments(ctx context.Context, conversationID int64) ([]api.Shown, error) {
	shown, err := s.cfg.Store.ConversationDocuments(ctx, conversationID)
	return shown, s.storeError(err, "Store.ConversationDocuments")
}

func (s *service) changed(id int64) {
	if s.cfg.Changed != nil {
		s.cfg.Changed(id)
	}
}

func (s *service) executions() Executions {
	if s.cfg.Executions == nil {
		return nil
	}
	return s.cfg.Executions()
}

func (s *service) storeError(err error, operation string) error {
	var public erp.Code
	switch {
	case err == nil:
		return nil
	case errors.As(err, &public):
		return err
	case errors.Is(err, store.ErrMissing):
		return erp.NotFound
	case errors.Is(err, store.ErrStale):
		return erp.Conflict
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	}
	s.log.Error(err, operation)
	return erp.Internal
}
