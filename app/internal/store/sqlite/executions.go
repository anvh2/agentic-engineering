package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm/clause"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Store) LoadExecutions(ctx context.Context) ([]wfmodel.ExecutionCheckpoint, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT e.uid, i.uid, coalesce(e.generation,''), e.phase,
		(SELECT max(number) FROM execution_attempts WHERE execution_id = e.id), e.version, e.checkpoint,
		e.context_snapshots FROM executions e JOIN issues i ON i.id = e.issue_id ORDER BY e.id`)
	if err != nil {
		return nil, err
	}
	var result []wfmodel.ExecutionCheckpoint
	for rows.Next() {
		var checkpoint wfmodel.ExecutionCheckpoint
		var snapshots string
		if err := rows.Scan(&checkpoint.UID, &checkpoint.IssueUID, &checkpoint.ObjectiveID, &checkpoint.Phase,
			&checkpoint.Attempt, &checkpoint.Version, &checkpoint.Data, &snapshots); err != nil {
			return nil, finishRows(rows, "close execution checkpoints", err)
		}
		if snapshots != "" {
			checkpoint.ContextSnapshots = []byte(snapshots)
		}
		result = append(result, checkpoint)
	}
	return result, finishRows(rows, "close execution checkpoints", rows.Err())
}

func (s *Store) ExecutionRunAttempts(ctx context.Context, uid string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT t.id, a.number FROM execution_turns t
		JOIN execution_attempts a ON a.id = t.attempt_id
		JOIN executions e ON e.id = a.execution_id WHERE e.uid = ?`, uid)
	if err != nil {
		return nil, err
	}
	result := map[string]int{}
	for rows.Next() {
		var turnID string
		var attempt int
		if err := rows.Scan(&turnID, &attempt); err != nil {
			return nil, finishRows(rows, "close execution run attempts", err)
		}
		result[turnID] = attempt
	}
	return result, finishRows(rows, "close execution run attempts", rows.Err())
}

func (s *Store) SaveExecution(ctx context.Context, cp wfmodel.ExecutionCheckpoint) error {
	var snapshots any // NULL keeps the stored snapshots
	if cp.ContextSnapshots != nil {
		snapshots = string(cp.ContextSnapshots)
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		if cp.Version == 0 {
			err := singleWrite(tx.ExecContext(ctx, `INSERT INTO executions(uid, issue_id, generation, phase, version,
				checkpoint, context_snapshots, created_at, updated_at)
				SELECT ?, id, nullif(?, ''), ?, 1, ?, coalesce(?, ''), ?, ? FROM issues WHERE uid = ?
				ON CONFLICT(issue_id) DO NOTHING`, cp.UID, cp.ObjectiveID, cp.Phase, string(cp.Data), snapshots, utcNow(), utcNow(), cp.IssueUID))
			if err != nil {
				return err
			}
		} else {
			err := singleWrite(tx.ExecContext(ctx, `UPDATE executions SET generation = nullif(?1, ''),
				accepted_at = CASE WHEN ?1 = '' THEN NULL ELSE accepted_at END,
				phase = ?2, version = version + 1, checkpoint = ?3, context_snapshots = coalesce(?4, context_snapshots),
				updated_at = ?5 WHERE uid = ?6 AND version = ?7`,
				cp.ObjectiveID, cp.Phase, string(cp.Data), snapshots, utcNow(), cp.UID, cp.Version))
			if err != nil {
				return err
			}
		}
		var (
			executionID, issueID int64
			issueStatus          workmodel.Status
		)
		if err := tx.QueryRowContext(ctx, `SELECT e.id, i.id, i.status FROM executions e
			JOIN issues i ON i.id = e.issue_id WHERE e.uid = ?`, cp.UID).Scan(&executionID, &issueID, &issueStatus); err != nil {
			return err
		}
		attemptStatus, issueNext := executionStatuses(cp.Phase, issueStatus)
		db := bind(tx)
		// The request identity is written once, with the attempt it began; the
		// unique index rejects its reuse for any other attempt.
		at := utcNow()
		attempt := wfmodel.ExecutionAttemptRow{
			ExecutionID: executionID,
			Number:      cp.Attempt,
			Status:      attemptStatus,
			StartedAt:   at,
			UpdatedAt:   at,
			RequestID:   optional(cp.RequestID),
		}
		if err := attempt.Create(db.WithContext(ctx).Clauses(advanceAttempt)); err != nil {
			return err
		}
		if cp.Phase == "ACCEPTED" {
			// Acceptance activates the attempt's delivery group. With a group, the
			// issue is Done only once the group's policy is satisfied.
			var accepted wfmodel.ExecutionAttemptRow
			err := wfmodel.NewExecutionAttemptRowQuerySet(ctx, db).ExecutionIDEq(executionID).NumberEq(cp.Attempt).One(&accepted)
			if err != nil {
				return err
			}
			found, completed, err := activateDelivery(ctx, tx, accepted.ID)
			if err != nil {
				return err
			}
			if found && !completed {
				issueNext = issueStatus
			}
		}
		// A conversation belongs to the issue, not the replaceable generation.
		// Persist it in the same transaction as the first execution checkpoint.
		now := utcNow()
		conversation := collmodel.ConversationRow{
			Kind:      collmodel.ConversationIssue,
			IssueID:   &issueID,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := conversation.Create(db.WithContext(ctx).Clauses(oneIssueConversation).Omit("repository_dir", "last_session")); err != nil {
			return err
		}
		// A Done issue stays Done until the Director reopens it: after a manual
		// override the execution keeps its own phase without moving the issue.
		if issueNext == issueStatus || issueStatus == workmodel.Done {
			return nil
		}
		if !issueStatus.Allows(issueNext) {
			return store.ErrStale
		}
		if err := updateIssueLifecycle(ctx, tx, issueID, issueStatus, issueNext, workmodel.ActorRuntime); err != nil {
			return err
		}
		return nil
	})
}

func executionStatuses(phase string, current workmodel.Status) (string, workmodel.Status) {
	switch phase {
	case "ACCEPTED":
		return phase, workmodel.Done
	case "IN_REVIEW":
		return phase, workmodel.InReview
	case "ACCEPTING":
		return "IN_REVIEW", current
	case "FAILED", "STOPPED", "INTERRUPTED":
		if current == workmodel.InReview {
			return phase, workmodel.InProgress
		}
		return phase, current
	default:
		return "IN_PROGRESS", workmodel.InProgress
	}
}

func updateIssueLifecycle(ctx context.Context, tx *sql.Tx, id int64, before, after workmodel.Status, actor string) error {
	err := singleWrite(tx.ExecContext(ctx, `UPDATE issues SET status = ?, revision = revision + 1,
		updated_at = ?, record = json_set(record, '$.status', ?) WHERE id = ? AND status = ?`,
		after, utcNow(), after, id, before))
	if err != nil {
		return err
	}
	return insertActivity(ctx, tx, id, actor, statusChanged, string(before)+statusArrow+string(after))
}

// LinkExecutionRun attributes a turn to an attempt and records its launch,
// while the attempt is in progress and the execution is running agents.
func (s *Store) LinkExecutionRun(ctx context.Context, uid string, attempt int, turnID string, launch []byte) error {
	err := singleWrite(s.queries.ExecContext(ctx, `UPDATE execution_turns SET attempt_id = (
			SELECT ea.id FROM execution_attempts ea JOIN executions e ON e.id = ea.execution_id
			WHERE e.uid = ?1 AND ea.number = ?2 AND ea.status = 'IN_PROGRESS'
			AND e.phase IN ('IMPLEMENTING','REVIEWING','REVISING','RESPONDING')), launch = ?3
		WHERE id = ?4 AND attempt_id IS NULL AND EXISTS (
			SELECT 1 FROM execution_attempts ea JOIN executions e ON e.id = ea.execution_id
			WHERE e.uid = ?1 AND ea.number = ?2 AND ea.status = 'IN_PROGRESS'
			AND e.phase IN ('IMPLEMENTING','REVIEWING','REVISING','RESPONDING'))`, uid, attempt, string(launch), turnID))
	if errors.Is(err, store.ErrStale) {
		return store.ErrTurnRunning
	}
	return err
}

// oneIssueConversation keeps the conversation an issue already has. The target
// condition matches the partial unique index.
var oneIssueConversation = clause.OnConflict{
	Columns:     []clause.Column{{Name: "issue_id"}},
	TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "issue_id IS NOT NULL"}}},
	DoNothing:   true,
}

// advanceAttempt keeps the start and the request of an attempt that exists.
var advanceAttempt = clause.OnConflict{
	Columns:   []clause.Column{{Name: "execution_id"}, {Name: "number"}},
	DoUpdates: clause.AssignmentColumns([]string{"status", "updated_at"}),
}
