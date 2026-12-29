package workflow

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"time"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const checkpointTimeout = 15 * time.Second

type member struct {
	agent      teamapi.Agent
	row        models.ExecutionParticipant
	model      string
	searchPath string
	duty       models.Duty
}

type execution struct {
	row       models.Execution
	attempt   models.ExecutionAttempt
	issue     workapi.Issue
	project   projectapi.Project
	assignee  member
	reviewer  member
	checkouts []workspace.Checkout
	leases    []*os.File

	restartRounds bool
	turnSeq       int
	// dispatched is set once an agent turn started in this attempt.
	dispatched bool

	budgetDecisions map[string]bool
	lastBudget      *models.DesktopSettings

	trace   *tracing.Attempt
	runSpan *tracing.Span
	span    *tracing.Span

	running bool
	run     int
	cancel  context.CancelFunc
}

var transitions = map[models.ExecutionPhase][]models.ExecutionPhase{
	"": {models.ExecutionPhasePreparing},
	models.ExecutionPhasePreparing: {
		models.ExecutionPhaseRunning, models.ExecutionPhaseInReview, models.ExecutionPhaseStopping,
		models.ExecutionPhaseStopped, models.ExecutionPhaseFailed,
	},
	models.ExecutionPhaseRunning: {
		models.ExecutionPhaseRunning, models.ExecutionPhaseInReview, models.ExecutionPhaseStopping,
		models.ExecutionPhaseStopped, models.ExecutionPhaseFailed,
	},
	models.ExecutionPhaseStopping:    {models.ExecutionPhaseStopped, models.ExecutionPhaseFailed},
	models.ExecutionPhaseInReview:    {models.ExecutionPhaseRunning, models.ExecutionPhaseAccepting, models.ExecutionPhaseStopped, models.ExecutionPhaseFailed},
	models.ExecutionPhaseAccepting:   {models.ExecutionPhaseAccepted, models.ExecutionPhaseFailed, models.ExecutionPhaseInReview},
	models.ExecutionPhaseFailed:      {models.ExecutionPhasePreparing, models.ExecutionPhaseStopped},
	models.ExecutionPhaseStopped:     {models.ExecutionPhasePreparing},
	models.ExecutionPhaseInterrupted: {models.ExecutionPhasePreparing, models.ExecutionPhaseStopped},
}

func canTransition(from, to models.ExecutionPhase) bool {
	if to == models.ExecutionPhaseInterrupted {
		return from == models.ExecutionPhasePreparing || from == models.ExecutionPhaseRunning || from == models.ExecutionPhaseStopping
	}
	return slices.Contains(transitions[from], to) || (from == models.ExecutionPhasePreparing && to == from)
}

func (e *execution) transition(phase models.ExecutionPhase, detail string) {
	if !canTransition(e.row.Phase, phase) {
		panic(fmt.Sprintf("invalid execution phase transition %s to %s", e.row.Phase, phase))
	}
	e.row.Phase, e.row.Metadata.Detail = phase, detail
}

func (e *execution) setCause(cause models.ExecutionCause) {
	if e.row.Metadata.Cause == "" {
		e.row.Metadata.Cause = cause
	}
}

// dropApproval forgets an approval, which covers only the content and the
// moment it was given for. A request for changes stays open: only a newer
// review answers it.
func dropApproval(metadata *models.ExecutionMetadata) {
	metadata.ApprovedReview = ""
	if metadata.Verdict == models.ReviewVerdictApproved {
		metadata.Verdict = ""
	}
}

func (e *execution) retryable() bool {
	return e.row.Phase == models.ExecutionPhaseFailed || e.row.Phase == models.ExecutionPhaseStopped || e.row.Phase == models.ExecutionPhaseInterrupted
}

func (e *execution) firstAttempt() int {
	return max(e.row.Metadata.FirstAttemptNumber, 1)
}

func (e *execution) prepared() bool {
	return e.assignee.row.ID != 0 && e.reviewer.row.ID != 0 && len(e.checkouts) == len(e.row.Metadata.Repositories)
}

func (e *execution) members() []*member {
	return []*member{&e.assignee, &e.reviewer}
}

func (s *service) checkpointContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), checkpointTimeout)
}

func (s *service) persistLocked(e *execution) error {
	logger := s.log.WithName("Workflow.persist")
	ctx, cancel := s.checkpointContext(s.ctx)
	defer cancel()
	row, attempt, err := s.store.SaveExecution(ctx, e.row, e.attempt)
	if err != nil {
		logger.Error(err, "Store.SaveExecution", "execution_id", e.row.ID)
		e.setCause(models.ExecutionCauseCheckpoint)
		return erp.IssueCheckpointFailed
	}
	e.row.Version, e.row.UpdatedAt = row.Version, row.UpdatedAt
	e.attempt.ID, e.attempt.Status, e.attempt.CreatedAt, e.attempt.UpdatedAt = attempt.ID, attempt.Status, attempt.CreatedAt, attempt.UpdatedAt
	s.notify(e.row.IssueID)
	return nil
}

func (s *service) load(ctx context.Context, row models.Execution) (*execution, error) {
	logger := s.log.WithName("Workflow.load")
	e := &execution{row: row}
	attempts, err := s.store.Attempts(ctx, row.ID)
	if err != nil {
		logger.Error(err, "Store.Attempts", "execution_id", row.ID)
		return nil, err
	}
	if len(attempts) == 0 {
		return nil, store.ErrMissing
	}
	e.attempt = attempts[len(attempts)-1]
	if e.issue, err = s.store.Issue(ctx, row.IssueID); err != nil {
		logger.Error(err, "Store.Issue", "issue_id", row.IssueID)
		return nil, err
	}
	if e.project, err = s.store.Project(ctx, e.issue.ProjectID); err != nil {
		logger.Error(err, "Store.Project", "project_id", e.issue.ProjectID)
		return nil, err
	}
	participants, err := s.store.Participants(ctx, row.ID)
	if err != nil {
		logger.Error(err, "Store.Participants", "execution_id", row.ID)
		return nil, err
	}
	for _, m := range e.members() {
		id := row.Metadata.Request.AssigneeID
		m.duty = models.DutyAssignee
		if m == &e.reviewer {
			id, m.duty = row.Metadata.Request.ReviewerID, models.DutyReviewer
		}
		if m.agent, err = s.store.AgentWithRole(ctx, id); err != nil {
			logger.Error(err, "Store.AgentWithRole", "agent_id", id)
			return nil, err
		}
		m.model = m.agent.Model
		for _, p := range participants {
			if p.Duty == m.duty {
				m.row = p
			}
		}
	}
	e.checkouts = s.checkouts(e)
	return e, nil
}

func (s *service) checkouts(e *execution) []workspace.Checkout {
	var out []workspace.Checkout
	for _, r := range e.row.Metadata.Repositories {
		if r.Dir == "" {
			break
		}
		repository := workspace.Repository{ID: r.RepositoryID}
		for _, linked := range e.project.Repositories {
			if linked.ID == r.RepositoryID {
				repository.Name, repository.Path = linked.Name, linked.LocalPath
			}
		}
		out = append(out, workspace.Checkout{Repository: repository, Base: r.Base, Dir: r.Dir, GitDir: r.GitDir, Branch: r.Branch})
	}
	return out
}

func (s *service) executionLocked(ctx context.Context, issueID int64) (*execution, error) {
	if e := s.executions[issueID]; e != nil {
		return e, nil
	}
	rows, err := s.store.IssueExecutions(ctx, issueID)
	if err != nil {
		s.log.WithName("Workflow.execution").Error(err, "Store.IssueExecutions", "issue_id", issueID)
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	e, err := s.load(ctx, rows[len(rows)-1])
	if err != nil {
		return nil, err
	}
	s.executions[issueID] = e
	return e, nil
}

func (s *service) interruptStale(ctx context.Context) error {
	logger := s.log.WithName("Workflow.interruptStale")
	rows, err := s.store.Executions(ctx)
	if err != nil {
		logger.Error(err, "Store.Executions")
		return err
	}
	for _, row := range rows {
		if row.Phase == models.ExecutionPhaseAccepted {
			if err := s.reconcileSettlement(ctx, row); err != nil {
				return err
			}
			continue
		}
		s.recoverTurns(ctx, row)
		next, detail := models.ExecutionPhaseInterrupted, "Interrupted by an application restart"
		if row.Phase == models.ExecutionPhaseAccepting {
			next, detail = models.ExecutionPhaseInReview, "Waiting for the Director"
		}
		if !canTransition(row.Phase, next) {
			continue
		}
		attempts, err := s.store.Attempts(ctx, row.ID)
		if err != nil || len(attempts) == 0 {
			logger.Error(errors.Join(err, store.ErrMissing), "Store.Attempts", "execution_id", row.ID)
			return errors.Join(err, store.ErrMissing)
		}
		row.Phase, row.Metadata.Detail = next, detail
		if next == models.ExecutionPhaseInterrupted {
			row.Metadata.Cause = ""
			dropApproval(&row.Metadata)
			discount(&row.Metadata, attempts[len(attempts)-1].Number)
		}
		if _, _, err := s.store.SaveExecution(ctx, row, attempts[len(attempts)-1]); err != nil {
			logger.Error(err, "Store.SaveExecution", "execution_id", row.ID)
			return err
		}
	}
	return nil
}

func (s *service) reconcileSettlement(ctx context.Context, row models.Execution) error {
	logger := s.log.WithName("Workflow.reconcileSettlement").WithValues("execution_id", row.ID)
	settleErr := s.settle(ctx, row.ID)
	if settleErr != nil {
		logger.Error(settleErr, "settle")
	}
	pending := settleErr != nil
	if pending == row.Metadata.SettlementPending {
		return nil
	}
	attempts, err := s.store.Attempts(ctx, row.ID)
	if err != nil {
		logger.Error(err, "Store.Attempts")
		return err
	}
	if len(attempts) == 0 {
		logger.Error(store.ErrMissing, "Store.Attempts")
		return store.ErrMissing
	}
	row.Metadata.SettlementPending = pending
	if _, _, err := s.store.SaveExecution(ctx, row, attempts[len(attempts)-1]); err != nil {
		logger.Error(err, "Store.SaveExecution")
		return err
	}
	return nil
}
