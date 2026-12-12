package workflow

import (
	"context"
	"errors"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	deliveries "github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// Deliveries is the part of Delivery Management that acceptance uses.
type Deliveries interface {
	Preview(ctx context.Context, in deliveries.PlanInput, policy delivery.Policy) (deliveries.PlanView, error)
	Prepare(ctx context.Context, in deliveries.PlanInput, choice deliveries.Choice) error
	Resume(ctx context.Context, issueUID string) error
}

// DeliveryChoice is what the Director decided in the acceptance dialog.
type DeliveryChoice struct {
	Policy              delivery.Policy `json:"policy"`
	PlanRevision        string          `json:"planRevision"`
	RemoteAuthorized    bool            `json:"remoteAuthorized"`
	DependencyConfirmed bool            `json:"dependencyConfirmed"`
}

const isolatedOnly = "Delivery needs isolated workspaces. This issue ran in the selected checkout, so only Keep isolated applies."

// deliveryInput describes the execution's changed repositories for planning.
// Only repositories with a captured change take part; unchanged ones are
// excluded. inPlace says the change was made in the Director's own checkout.
func (s *Service) deliveryInput(ctx context.Context, issueID string) (in deliveries.PlanInput, inPlace, accepted bool, err error) {
	if err := s.readable(issueID); err != nil {
		return in, false, false, err
	}
	s.mu.Lock()
	e := s.executions[issueID]
	if e == nil {
		s.mu.Unlock()
		return in, false, false, erp.IssueNotFound
	}
	phase := e.view.Phase
	in = deliveries.PlanInput{
		IssueUID:  e.view.IssueID,
		IssueKey:  e.view.IssueKey,
		Title:     e.view.Title,
		ProjectID: e.request.ProjectID,
		Attempt:   e.view.Attempt,
	}
	inPlace = e.request.WorkspacePolicy == workmodel.Current
	for _, repository := range e.view.Repositories {
		if len(repository.Files) == 0 {
			continue
		}
		in.Repositories = append(in.Repositories, deliveries.ChangedRepository{
			ID:             repository.ID,
			Name:           repository.Name,
			Path:           repository.Path,
			BaseCommit:     repository.BaseCommit,
			SnapshotCommit: repository.SnapshotCommit,
			PatchSHA256:    repository.PatchSHA256,
		})
	}
	s.mu.Unlock()
	if phase == PhaseAccepted {
		return in, inPlace, true, nil
	}
	if phase != PhaseInReview {
		return in, inPlace, false, erp.IssueNotInReview
	}
	logger := s.log.WithName("Service.deliveryInput")
	project, err := s.board.WorkingProject(ctx, in.ProjectID)
	if err != nil {
		logger.Error(err, "Board.WorkingProject", "project", in.ProjectID)
		return in, inPlace, false, s.boardError(err)
	}
	for _, repository := range project.Repositories {
		in.Linked = append(in.Linked, repository.ID)
	}
	in.Dependencies = project.DeliveryDependencies
	return in, inPlace, false, nil
}

// PreviewDelivery returns the plan the Director reviews before accepting under
// a policy, with every blocker that would stop the delivery. It only reads.
func (s *Service) PreviewDelivery(ctx context.Context, issueID string, policy delivery.Policy) (deliveries.PlanView, error) {
	if s.deliveries == nil {
		return deliveries.PlanView{}, erp.DeliveryInvalid
	}
	in, inPlace, accepted, err := s.deliveryInput(ctx, issueID)
	if err != nil {
		return deliveries.PlanView{}, err
	}
	if accepted {
		return deliveries.PlanView{}, erp.IssueNotInReview
	}
	view, err := s.deliveries.Preview(ctx, in, policy)
	if err != nil {
		return deliveries.PlanView{}, err
	}
	if inPlace && policy != delivery.KeepIsolated {
		view.Blockers = append(view.Blockers, isolatedOnly)
	}
	return view, nil
}

// AcceptWithDelivery accepts the reviewed result and delivers it under the
// chosen policy. The plan is stored first and activated by the acceptance
// itself, so a refused acceptance delivers nothing, and a repeated one returns
// the first result.
func (s *Service) AcceptWithDelivery(ctx context.Context, issueID, note string, choice DeliveryChoice) (Execution, error) {
	if s.deliveries == nil {
		if choice.Policy == delivery.KeepIsolated {
			return s.Accept(ctx, issueID, note)
		}
		return Execution{}, erp.DeliveryInvalid
	}
	if !choice.Policy.Valid() {
		return Execution{}, erp.DeliveryInvalid
	}
	in, inPlace, accepted, err := s.deliveryInput(ctx, issueID)
	if errors.Is(err, erp.IssueNotFound) || errors.Is(err, erp.IssueNotInReview) {
		return s.Accept(ctx, issueID, note)
	}
	if err != nil {
		return Execution{}, err
	}
	if accepted {
		return s.Accept(ctx, issueID, note)
	}
	if inPlace && choice.Policy != delivery.KeepIsolated {
		return Execution{}, errors.Join(erp.DeliveryInvalid, errors.New(isolatedOnly))
	}
	err = s.deliveries.Prepare(ctx, in, deliveries.Choice{
		Policy:              choice.Policy,
		Note:                strings.TrimSpace(note),
		PlanRevision:        choice.PlanRevision,
		RemoteAuthorized:    choice.RemoteAuthorized,
		DependencyConfirmed: choice.DependencyConfirmed,
	})
	if err != nil {
		return Execution{}, err
	}
	result, err := s.Accept(ctx, issueID, note)
	if result.Phase != PhaseAccepted {
		return result, err
	}
	logger := s.log.WithName("Service.AcceptWithDelivery")
	if resumeErr := s.deliveries.Resume(context.WithoutCancel(ctx), in.IssueUID); resumeErr != nil {
		// The acceptance and its plan are durable; startup recovery resumes it.
		logger.Error(resumeErr, "Deliveries.Resume", "issue", in.IssueKey)
	}
	return result, err
}
