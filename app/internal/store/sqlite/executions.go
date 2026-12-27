package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const terminalPhases = `('ACCEPTED', 'CANCELLED')`

var executionColumns = []string{"phase", "version", "metadata", "accepted_at", "updated_at"}

var advanceAttempt = clause.OnConflict{
	Columns:   []clause.Column{{Name: "execution_id"}, {Name: "number"}},
	DoUpdates: clause.AssignmentColumns([]string{"status", "updated_at"}),
}

func (s *Store) Execution(ctx context.Context, id int64) (models.Execution, error) {
	var execution models.Execution
	err := models.NewExecutionQuerySet(ctx, s.orm).IDEq(id).One(&execution)
	return execution, missing(err)
}

func (s *Store) Executions(ctx context.Context) ([]models.Execution, error) {
	var executions []models.Execution
	err := models.NewExecutionQuerySet(ctx, s.orm).OrderAscByID().All(&executions)
	return executions, err
}

func (s *Store) ActiveExecution(ctx context.Context, issueID int64) (models.Execution, error) {
	var execution models.Execution
	err := s.orm.WithContext(ctx).Where("issue_id = ? AND phase NOT IN "+terminalPhases, issueID).Take(&execution).Error
	return execution, missing(err)
}

func (s *Store) IssueExecutions(ctx context.Context, issueID int64) ([]models.Execution, error) {
	var executions []models.Execution
	err := models.NewExecutionQuerySet(ctx, s.orm).IssueIDEq(issueID).OrderAscByID().All(&executions)
	return executions, err
}

func (s *Store) NextAttemptNumber(ctx context.Context, issueID int64) (int, error) {
	var next int
	err := s.orm.WithContext(ctx).Raw(`SELECT COALESCE(MAX(a.number), 0) + 1 FROM execution_attempts a
		JOIN executions e ON e.id = a.execution_id WHERE e.issue_id = ?`, issueID).Scan(&next).Error
	return next, err
}

func (s *Store) Attempts(ctx context.Context, executionID int64) ([]models.ExecutionAttempt, error) {
	var attempts []models.ExecutionAttempt
	err := models.NewExecutionAttemptQuerySet(ctx, s.orm).ExecutionIDEq(executionID).OrderAscByNumber().All(&attempts)
	return attempts, err
}

func (s *Store) AttemptByKey(ctx context.Context, key string) (models.ExecutionAttempt, error) {
	var attempt models.ExecutionAttempt
	err := models.NewExecutionAttemptQuerySet(ctx, s.orm).KeyEq(key).One(&attempt)
	return attempt, missing(err)
}

func (s *Store) StartExecution(ctx context.Context, execution models.Execution, attempt models.ExecutionAttempt, cancelActive bool) (models.Execution, models.ExecutionAttempt, error) {
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var issue models.Issue
		if err := models.NewIssueQuerySet(ctx, db).IDEq(execution.IssueID).One(&issue); err != nil {
			return missing(err)
		}
		var active models.Execution
		err := db.WithContext(ctx).Where("issue_id = ? AND phase NOT IN "+terminalPhases, issue.ID).Take(&active).Error
		if err == nil && !cancelActive {
			return store.ErrStale
		}
		if err == nil {
			if err := cancelExecution(ctx, tx, active); err != nil {
				return err
			}
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		now := time.Now().UTC()
		execution.ID, execution.Version, execution.CreatedAt, execution.UpdatedAt = 0, 1, now, now
		if err := execution.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		attempt.ID, attempt.ExecutionID, attempt.CreatedAt, attempt.UpdatedAt = 0, execution.ID, now, now
		if attempt.Number == 0 {
			attempt.Number = 1
		}
		attempt.Status, _ = settledStatuses(execution.Phase, issue.Status)
		if err := attempt.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		if err := ensureConversation(ctx, db, models.Conversation{Type: models.ConversationTypeIssue, RefID: strconv.FormatInt(issue.ID, 10)}); err != nil {
			return err
		}
		return moveIssue(ctx, db, issue, execution.Phase)
	})
	return execution, attempt, err
}

func cancelExecution(ctx context.Context, tx *sql.Tx, execution models.Execution) error {
	now := time.Now().UTC()
	for _, statement := range []string{
		`UPDATE execution_turns SET status = 'INTERRUPTED', updated_at = ?1, ended_at = ?1
			WHERE status = 'RUNNING' AND attempt_id IN (SELECT id FROM execution_attempts WHERE execution_id = ?2)`,
		`UPDATE execution_sessions SET status = 'CLOSED', updated_at = ?1, closed_at = ?1
			WHERE status = 'ACTIVE' AND participant_id IN (SELECT id FROM execution_participants WHERE execution_id = ?2)`,
		`UPDATE execution_attempts SET status = 'CANCELLED', updated_at = ?1
			WHERE execution_id = ?2 AND status IN ('IN_PROGRESS', 'IN_REVIEW')`,
	} {
		if _, err := tx.ExecContext(ctx, statement, now, execution.ID); err != nil {
			return err
		}
	}
	execution.Phase, execution.UpdatedAt = models.ExecutionPhaseCancelled, now
	result := bind(tx).WithContext(ctx).Model(&execution).Where("version = ?", execution.Version).
		Updates(map[string]any{"phase": execution.Phase, "version": gorm.Expr("version + 1"), "updated_at": now})
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) SaveExecution(ctx context.Context, execution models.Execution, attempt models.ExecutionAttempt) (models.Execution, models.ExecutionAttempt, error) {
	version := execution.Version
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var issue models.Issue
		if err := models.NewIssueQuerySet(ctx, db).IDEq(execution.IssueID).One(&issue); err != nil {
			return missing(err)
		}
		now := time.Now().UTC()
		execution.Version, execution.UpdatedAt = version+1, now
		result := db.WithContext(ctx).Model(&execution).Where("version = ?", version).Select(executionColumns).Updates(&execution)
		if err := singleUpdate(result.RowsAffected, result.Error); err != nil {
			return err
		}
		attempt.ExecutionID, attempt.UpdatedAt = execution.ID, now
		if attempt.CreatedAt.IsZero() {
			attempt.CreatedAt = now
		}
		var next models.IssueStatus
		attempt.Status, next = settledStatuses(execution.Phase, issue.Status)
		attempt.ID = 0
		if err := attempt.Create(db.WithContext(ctx).Clauses(advanceAttempt)); err != nil {
			return err
		}
		if err := models.NewExecutionAttemptQuerySet(ctx, db).ExecutionIDEq(execution.ID).NumberEq(attempt.Number).One(&attempt); err != nil {
			return err
		}
		if execution.Phase == models.ExecutionPhaseAccepted || execution.Phase == models.ExecutionPhaseInReview {
			if err := indexOutcome(ctx, db, execution.ID); err != nil {
				return err
			}
		}
		if execution.Phase == models.ExecutionPhaseAccepted {
			found, completed, err := activateDelivery(ctx, db, attempt.ID)
			if err != nil {
				return err
			}
			if found && !completed {
				next = issue.Status
			}
		}
		if next == issue.Status || issue.Status == models.IssueStatusDone {
			return nil
		}
		if !allowsIssueStatus(issue.Status, next) {
			return store.ErrStale
		}
		return updateIssueLifecycle(ctx, db, issue.ID, issue.Status, next, models.ActorRuntime, false, "")
	})
	if err != nil {
		return models.Execution{}, models.ExecutionAttempt{}, err
	}
	return execution, attempt, nil
}

func moveIssue(ctx context.Context, db *gorm.DB, issue models.Issue, phase models.ExecutionPhase) error {
	_, next := settledStatuses(phase, issue.Status)
	if next == issue.Status || issue.Status == models.IssueStatusDone {
		return nil
	}
	if !allowsIssueStatus(issue.Status, next) {
		return store.ErrStale
	}
	return updateIssueLifecycle(ctx, db, issue.ID, issue.Status, next, models.ActorRuntime, false, "")
}

func settledStatuses(phase models.ExecutionPhase, current models.IssueStatus) (models.AttemptStatus, models.IssueStatus) {
	switch phase {
	case models.ExecutionPhaseAccepted:
		return models.AttemptStatusAccepted, models.IssueStatusDone
	case models.ExecutionPhaseInReview:
		return models.AttemptStatusInReview, models.IssueStatusInReview
	case models.ExecutionPhaseAccepting:
		return models.AttemptStatusInReview, current
	case models.ExecutionPhaseFailed, models.ExecutionPhaseStopped, models.ExecutionPhaseInterrupted:
		status := map[models.ExecutionPhase]models.AttemptStatus{
			models.ExecutionPhaseFailed:      models.AttemptStatusFailed,
			models.ExecutionPhaseStopped:     models.AttemptStatusStopped,
			models.ExecutionPhaseInterrupted: models.AttemptStatusInterrupted,
		}[phase]
		if current == models.IssueStatusInReview {
			return status, models.IssueStatusInProgress
		}
		return status, current
	case models.ExecutionPhaseCancelled:
		return models.AttemptStatusCancelled, current
	default:
		return models.AttemptStatusInProgress, models.IssueStatusInProgress
	}
}

func ensureConversation(ctx context.Context, db *gorm.DB, conversation models.Conversation) error {
	now := time.Now().UTC()
	conversation.ID, conversation.CreatedAt, conversation.UpdatedAt = 0, now, now
	return conversation.Create(db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}))
}
