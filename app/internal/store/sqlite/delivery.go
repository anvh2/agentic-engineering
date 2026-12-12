package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// checkLayout is a fixed-width UTC layout, so scheduled times compare
// correctly as text. RFC3339Nano trims zeros and does not.
const checkLayout = "2006-01-02T15:04:05.000000Z"

const maxEventSummary = 1000

// rowReader reads through a transaction or the pool.
type rowReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// SaveDeliveryPlan stores the plan as a PLANNED group, replacing an earlier
// PLANNED one of the same attempt.
func (s *Coordination) SaveDeliveryPlan(ctx context.Context, issueUID string, attempt int, group delivery.Group) error {
	plan, err := json.Marshal(group.Plan)
	if err != nil {
		return fmt.Errorf("encode delivery plan: %w", err)
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var attemptID, issueID int64
		err := tx.QueryRowContext(ctx, `SELECT a.id, i.id FROM execution_attempts a
			JOIN executions e ON e.id = a.execution_id JOIN issues i ON i.id = e.issue_id
			WHERE i.uid = ? AND a.number = ?`, issueUID, attempt).Scan(&attemptID, &issueID)
		if err != nil {
			return missing(err)
		}
		var existing int64
		var status string
		err = tx.QueryRowContext(ctx, "SELECT id, status FROM delivery_groups WHERE attempt_id = ?", attemptID).Scan(&existing, &status)
		if errors.Is(err, sql.ErrNoRows) {
			return insertDeliveryPlan(ctx, tx, attemptID, issueID, group, string(plan))
		}
		if err != nil {
			return err
		}
		if status != string(delivery.Planned) {
			return store.ErrStale
		}
		if err := deletePlannedGroup(ctx, tx, existing); err != nil {
			return err
		}
		return insertDeliveryPlan(ctx, tx, attemptID, issueID, group, string(plan))
	})
}

func deletePlannedGroup(ctx context.Context, tx *sql.Tx, groupID int64) error {
	for _, statement := range []string{
		`DELETE FROM delivery_gates WHERE downstream_id IN (SELECT id FROM repository_deliveries WHERE group_id = ?)`,
		`DELETE FROM delivery_events WHERE group_id = ?`,
		`DELETE FROM delivery_operations WHERE delivery_id IN (SELECT id FROM repository_deliveries WHERE group_id = ?)`,
		`DELETE FROM repository_deliveries WHERE group_id = ?`,
		`DELETE FROM delivery_groups WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, groupID); err != nil {
			return err
		}
	}
	return nil
}

func insertDeliveryPlan(ctx context.Context, tx *sql.Tx, attemptID, issueID int64, group delivery.Group, plan string) error {
	now := utcNow()
	result, err := tx.ExecContext(ctx, `INSERT INTO delivery_groups(uid, attempt_id, issue_id, policy, status, plan_revision, plan,
		remote_authorization, dependency_confirmed_at, accept_note, created_at, updated_at)
		VALUES (?, ?, ?, ?, 'PLANNED', ?, ?, ?, nullif(?, ''), ?, ?, ?)`,
		group.UID, attemptID, issueID, group.Policy, group.PlanRevision, plan, group.RemoteAuthorization,
		group.DependencyConfirmedAt, group.Note, now, now)
	if err != nil {
		return err
	}
	groupID, err := result.LastInsertId()
	if err != nil {
		return fmt.Errorf("read delivery group key: %w", err)
	}
	rows := make(map[string]int64, len(group.Repositories))
	for _, repository := range group.Repositories {
		result, err := tx.ExecContext(ctx, `INSERT INTO repository_deliveries(uid, group_id, repository_id, path, stage, base_commit,
			snapshot_commit, patch_sha256, target_branch, delivery_branch, status, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'PENDING', ?, ?)`,
			repository.UID, groupID, repository.RepositoryID, repository.Path, repository.Stage, repository.BaseCommit,
			repository.SnapshotCommit, repository.PatchSHA256, repository.TargetBranch, repository.DeliveryBranch, now, now)
		if err != nil {
			return err
		}
		if rows[repository.RepositoryID], err = result.LastInsertId(); err != nil {
			return fmt.Errorf("read repository delivery key: %w", err)
		}
	}
	for _, dependency := range group.Plan.Dependencies {
		for _, kind := range dependency.Kinds {
			status, module, version := delivery.GatePending, "", ""
			if kind.Package() {
				module, version = dependency.Module, dependency.Version
				if !group.Policy.Remote() {
					status = delivery.GateNotRequired
				}
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO delivery_gates(downstream_id, upstream_id, kind, status, module, version)
				VALUES (?, ?, ?, ?, ?, ?)`, rows[dependency.Downstream], rows[dependency.Upstream], kind, status, module, version); err != nil {
				return err
			}
		}
	}
	return nil
}

// activateDelivery activates the PLANNED group of an attempt inside the
// transaction that records the attempt as ACCEPTED. It reports whether the
// attempt has a group and whether that group is already complete, which is
// when the issue may become Done. A policy that publishes nothing completes
// here, so existing acceptance behaviour is unchanged.
func activateDelivery(ctx context.Context, tx *sql.Tx, attemptID int64) (found, completed bool, err error) {
	var groupID int64
	var policy, status string
	err = tx.QueryRowContext(ctx, "SELECT id, policy, status FROM delivery_groups WHERE attempt_id = ?", attemptID).Scan(&groupID, &policy, &status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if status != string(delivery.Planned) {
		return true, status == string(delivery.GroupCompleted), nil
	}
	now := utcNow()
	var repositories int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM repository_deliveries WHERE group_id = ?", groupID).Scan(&repositories); err != nil {
		return true, false, err
	}
	// With nothing to deliver, any policy is already satisfied.
	if policy != string(delivery.KeepIsolated) && repositories > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE delivery_groups SET status = 'PENDING', accepted_at = ?, updated_at = ?, version = version + 1
			WHERE id = ?`, now, now, groupID); err != nil {
			return true, false, err
		}
		return true, false, insertDeliveryEvent(ctx, tx, groupID, 0, delivery.Event{
			Kind: "ACCEPTED", Status: string(delivery.GroupPending), Actor: delivery.ActorDirector,
			Summary: "Execution accepted. Delivery policy: " + strings.ReplaceAll(strings.ToLower(policy), "_", " ") + ".",
		})
	}
	if _, err := tx.ExecContext(ctx, `UPDATE repository_deliveries SET status = 'COMPLETED', completed_at = ?, updated_at = ?, version = version + 1
		WHERE group_id = ?`, now, now, groupID); err != nil {
		return true, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_groups SET status = 'COMPLETED', accepted_at = ?, completed_at = ?, updated_at = ?, version = version + 1
		WHERE id = ?`, now, now, now, groupID); err != nil {
		return true, false, err
	}
	return true, true, insertDeliveryEvent(ctx, tx, groupID, 0, delivery.Event{
		Kind: "ACCEPTED", Status: string(delivery.GroupCompleted), Actor: delivery.ActorDirector,
		Summary: "Execution accepted without publishing. Changes stay in the isolated workspaces.",
	})
}

func insertDeliveryEvent(ctx context.Context, tx *sql.Tx, groupID, repositoryID int64, event delivery.Event) error {
	var repository sql.NullInt64
	if repositoryID != 0 {
		repository = sql.NullInt64{Int64: repositoryID, Valid: true}
	}
	summary := event.Summary
	if len(summary) > maxEventSummary {
		summary = strings.ToValidUTF8(summary[:maxEventSummary], "")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO delivery_events(group_id, delivery_id, seq, kind, status, actor, summary, created_at)
		VALUES (?, ?, (SELECT coalesce(max(seq), 0) + 1 FROM delivery_events WHERE group_id = ?), ?, ?, ?, ?, ?)`,
		groupID, repository, groupID, event.Kind, event.Status, event.Actor, summary, utcNow())
	return err
}

// ChangeRepository applies one atomic change: transition check, columns,
// audit event, the group's derived status and, when the group completes, the
// issue's move from In Review to Done.
func (s *Coordination) ChangeRepository(ctx context.Context, change delivery.Change) (delivery.RepositoryDelivery, error) {
	var result delivery.RepositoryDelivery
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var id, groupID int64
		var groupStatus string
		err := tx.QueryRowContext(ctx, `SELECT r.id, r.group_id, g.status FROM repository_deliveries r
			JOIN delivery_groups g ON g.id = r.group_id WHERE r.uid = ?`, change.UID).Scan(&id, &groupID, &groupStatus)
		if err != nil {
			return missing(err)
		}
		if groupStatus == string(delivery.Planned) {
			return store.ErrStale
		}
		current, err := readRepository(ctx, tx, id)
		if err != nil {
			return err
		}
		if current.Status != change.From {
			return store.ErrStale
		}
		if change.ExpectedRecoveryRevision != nil && current.Recovery.Revision != *change.ExpectedRecoveryRevision {
			return store.ErrStale
		}
		if _, err := change.From.Transit(change.To); err != nil {
			return err
		}
		if err := writeRepository(ctx, tx, id, current.Version, applyFields(current, change)); err != nil {
			return err
		}
		// A change with no event kind is a silent update, such as a poll that
		// observed nothing new.
		event := change.Event
		event.Status = string(change.To)
		if event.Kind != "" {
			if err := insertDeliveryEvent(ctx, tx, groupID, id, event); err != nil {
				return err
			}
		}
		if err := settleGroup(ctx, tx, groupID); err != nil {
			return err
		}
		result, err = readRepository(ctx, tx, id)
		return err
	})
	return result, err
}

func readRepository(ctx context.Context, q rowReader, id int64) (delivery.RepositoryDelivery, error) {
	repositories, err := readRepositories(ctx, q, "WHERE r.id = ?", id)
	if err != nil {
		return delivery.RepositoryDelivery{}, err
	}
	if len(repositories) != 1 {
		return delivery.RepositoryDelivery{}, store.ErrMissing
	}
	return repositories[0], nil
}

func applyFields(current delivery.RepositoryDelivery, change delivery.Change) delivery.RepositoryDelivery {
	next, set := current, change.Set
	next.Status = change.To
	if set.PatchPath != nil {
		next.PatchPath = *set.PatchPath
	}
	if set.DeliveryCommit != nil {
		next.DeliveryCommit = *set.DeliveryCommit
	}
	if set.PullRequest != nil {
		next.PullRequest = *set.PullRequest
	}
	if set.CI != nil {
		next.CI = *set.CI
	}
	if set.Approvals != nil {
		next.Approvals = *set.Approvals
	}
	if set.Protection != nil {
		next.Protection = *set.Protection
	}
	if set.MergeAuthorizedHead != nil {
		next.MergeAuthorizedHead = *set.MergeAuthorizedHead
	}
	if set.MergedCommit != nil {
		next.MergedCommit = *set.MergedCommit
	}
	if set.Recovery != nil {
		next.Recovery = *set.Recovery
		next.Recovery.Revision = current.Recovery.Revision + 1
	}
	if set.NextCheckAt != nil {
		next.NextCheckAt = ""
		if !set.NextCheckAt.IsZero() {
			next.NextCheckAt = set.NextCheckAt.UTC().Format(checkLayout)
		}
	}
	if change.To == delivery.Completed {
		next.CompletedAt = utcNow()
		next.NextCheckAt = ""
	}
	return next
}

func writeRepository(ctx context.Context, tx *sql.Tx, id, version int64, next delivery.RepositoryDelivery) error {
	return singleWrite(tx.ExecContext(ctx, `UPDATE repository_deliveries SET status = ?, recovery_class = ?, recovery_revision = ?,
		failure_reason = ?, next_action = ?, patch_path = ?, delivery_commit = ?, pr_number = ?, pr_url = ?, pr_head = ?,
		ci_status = ?, approval_status = ?, protection_status = ?, merge_authorized_head = ?, merged_commit = ?,
		next_check_at = nullif(?, ''), completed_at = nullif(?, ''), version = version + 1, updated_at = ?
		WHERE id = ? AND version = ?`,
		next.Status, next.Recovery.Class, next.Recovery.Revision, next.Recovery.Reason, next.Recovery.NextAction,
		next.PatchPath, next.DeliveryCommit, next.PullRequest.Number, next.PullRequest.URL, next.PullRequest.Head,
		next.CI, next.Approvals, next.Protection, next.MergeAuthorizedHead, next.MergedCommit,
		next.NextCheckAt, next.CompletedAt, utcNow(), id, version))
}

// settleGroup derives the group status from its repositories. The completion
// of the whole group is the only thing that moves the issue to Done.
func settleGroup(ctx context.Context, tx *sql.Tx, groupID int64) error {
	rows, err := tx.QueryContext(ctx, "SELECT status FROM repository_deliveries WHERE group_id = ?", groupID)
	if err != nil {
		return err
	}
	var statuses []delivery.RepositoryStatus
	for rows.Next() {
		var status delivery.RepositoryStatus
		if err := rows.Scan(&status); err != nil {
			return finishRows(rows, "close repository statuses", err)
		}
		statuses = append(statuses, status)
	}
	if err := finishRows(rows, "close repository statuses", rows.Err()); err != nil {
		return err
	}
	var current delivery.GroupStatus
	var issueID int64
	if err := tx.QueryRowContext(ctx, "SELECT status, issue_id FROM delivery_groups WHERE id = ?", groupID).Scan(&current, &issueID); err != nil {
		return err
	}
	derived := delivery.DeriveGroup(statuses)
	if derived == current {
		return nil
	}
	now := utcNow()
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_groups SET status = ?, completed_at = CASE WHEN ? = 'COMPLETED' THEN ? ELSE completed_at END,
		version = version + 1, updated_at = ? WHERE id = ?`, derived, derived, now, now, groupID); err != nil {
		return err
	}
	if derived != delivery.GroupCompleted {
		return nil
	}
	event := delivery.Event{Kind: "GROUP_COMPLETED", Status: string(derived), Actor: delivery.ActorRuntime, Summary: "The delivery policy is satisfied for every repository."}
	if err := insertDeliveryEvent(ctx, tx, groupID, 0, event); err != nil {
		return err
	}
	var issueStatus working.Status
	if err := tx.QueryRowContext(ctx, "SELECT status FROM issues WHERE id = ?", issueID).Scan(&issueStatus); err != nil {
		return err
	}
	if issueStatus != working.InReview {
		return nil
	}
	return updateIssueLifecycle(ctx, tx, issueID, working.InReview, working.Done, working.ActorRuntime)
}

// ChangeGate updates one dependency gate.
func (s *Coordination) ChangeGate(ctx context.Context, change delivery.GateChange) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var downstream, groupID int64
		err := tx.QueryRowContext(ctx, "SELECT id, group_id FROM repository_deliveries WHERE uid = ?", change.DownstreamUID).Scan(&downstream, &groupID)
		if err != nil {
			return missing(err)
		}
		err = singleWrite(tx.ExecContext(ctx, `UPDATE delivery_gates SET status = ?, detail = ?, checked_at = ?
			WHERE downstream_id = ? AND kind = ? AND upstream_id = (SELECT id FROM repository_deliveries WHERE uid = ?)`,
			change.Status, change.Detail, utcNow(), downstream, change.Kind, change.UpstreamUID))
		if err != nil {
			return err
		}
		if change.Event == nil {
			return nil
		}
		return insertDeliveryEvent(ctx, tx, groupID, downstream, *change.Event)
	})
}

// AppendDeliveryEvent records a group-wide event.
func (s *Coordination) AppendDeliveryEvent(ctx context.Context, groupUID string, event delivery.Event) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var groupID int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM delivery_groups WHERE uid = ?", groupUID).Scan(&groupID); err != nil {
			return missing(err)
		}
		return insertDeliveryEvent(ctx, tx, groupID, 0, event)
	})
}

// StartOperation records the intent of an operation, or returns the record an
// earlier start left. The original intent is kept, so a retry repeats exactly
// what was first decided (for example the commit time).
func (s *Coordination) StartOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, intent json.RawMessage) (delivery.Operation, error) {
	operation := delivery.Operation{Kind: kind}
	if len(intent) == 0 {
		intent = json.RawMessage("{}")
	}
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var id int64
		if err := tx.QueryRowContext(ctx, "SELECT id FROM repository_deliveries WHERE uid = ?", repositoryUID).Scan(&id); err != nil {
			return missing(err)
		}
		now := utcNow()
		inserted, err := tx.ExecContext(ctx, `INSERT INTO delivery_operations(delivery_id, kind, idempotency_key, status, intent, created_at, updated_at)
			VALUES (?, ?, ?, 'PENDING', ?, ?, ?) ON CONFLICT(delivery_id, kind) DO NOTHING`,
			id, kind, repositoryUID+":"+string(kind), string(intent), now, now)
		if err != nil {
			return err
		}
		created, err := inserted.RowsAffected()
		if err != nil {
			return fmt.Errorf("read affected row count: %w", err)
		}
		var storedIntent, result string
		err = tx.QueryRowContext(ctx, `SELECT status, intent, result, error, attempts FROM delivery_operations WHERE delivery_id = ? AND kind = ?`,
			id, kind).Scan(&operation.Status, &storedIntent, &result, &operation.Error, &operation.Attempts)
		if err != nil {
			return err
		}
		operation.Intent, operation.Result = json.RawMessage(storedIntent), json.RawMessage(result)
		operation.Resumed = created == 0
		if !operation.Resumed || operation.Status == delivery.OperationSucceeded {
			return nil
		}
		operation.Attempts++
		operation.Status, operation.Error = delivery.OperationPending, ""
		return singleWrite(tx.ExecContext(ctx, `UPDATE delivery_operations SET status = 'PENDING', attempts = attempts + 1, error = '', updated_at = ?
			WHERE delivery_id = ? AND kind = ?`, utcNow(), id, kind))
	})
	return operation, err
}

// FinishOperation records the outcome of a started operation. Recording the
// same outcome again is a no-op; recording a different one is stale.
func (s *Coordination) FinishOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, status delivery.OperationStatus, result json.RawMessage, failure string) error {
	if status != delivery.OperationSucceeded && status != delivery.OperationFailed {
		return fmt.Errorf("an operation finishes as SUCCEEDED or FAILED, not %s", status)
	}
	if len(result) == 0 {
		result = json.RawMessage("{}")
	}
	if len(failure) > maxEventSummary {
		failure = strings.ToValidUTF8(failure[:maxEventSummary], "")
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var current string
		err := tx.QueryRowContext(ctx, `SELECT o.status FROM delivery_operations o JOIN repository_deliveries r ON r.id = o.delivery_id
			WHERE r.uid = ? AND o.kind = ?`, repositoryUID, kind).Scan(&current)
		if err != nil {
			return missing(err)
		}
		if current == string(status) {
			return nil
		}
		if current != string(delivery.OperationPending) {
			return store.ErrStale
		}
		return singleWrite(tx.ExecContext(ctx, `UPDATE delivery_operations SET status = ?, result = ?, error = ?, updated_at = ?
			WHERE kind = ? AND delivery_id = (SELECT id FROM repository_deliveries WHERE uid = ?)`,
			status, string(result), failure, utcNow(), kind, repositoryUID))
	})
}

// PendingOperations returns operations whose outcome was never recorded.
func (s *Coordination) PendingOperations(ctx context.Context) ([]delivery.PendingOperation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.uid, g.uid, o.kind FROM delivery_operations o
		JOIN repository_deliveries r ON r.id = o.delivery_id JOIN delivery_groups g ON g.id = r.group_id
		WHERE o.status = 'PENDING' ORDER BY o.id`)
	if err != nil {
		return nil, err
	}
	var result []delivery.PendingOperation
	for rows.Next() {
		var pending delivery.PendingOperation
		if err := rows.Scan(&pending.RepositoryUID, &pending.GroupUID, &pending.Kind); err != nil {
			return nil, finishRows(rows, "close pending operations", err)
		}
		result = append(result, pending)
	}
	return result, finishRows(rows, "close pending operations", rows.Err())
}

// DueDeliveries returns repository deliveries whose provider read is due.
func (s *Coordination) DueDeliveries(ctx context.Context, now time.Time, limit int) ([]delivery.RepositoryRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.uid, r.uid FROM repository_deliveries r JOIN delivery_groups g ON g.id = r.group_id
		WHERE r.next_check_at IS NOT NULL AND r.next_check_at <= ? AND r.status IN ('PR_OPEN','VERIFYING','READY_TO_MERGE')
		ORDER BY r.next_check_at, r.id LIMIT ?`, now.UTC().Format(checkLayout), limit)
	if err != nil {
		return nil, err
	}
	var result []delivery.RepositoryRef
	for rows.Next() {
		var ref delivery.RepositoryRef
		if err := rows.Scan(&ref.GroupUID, &ref.RepositoryUID); err != nil {
			return nil, finishRows(rows, "close due deliveries", err)
		}
		result = append(result, ref)
	}
	return result, finishRows(rows, "close due deliveries", rows.Err())
}

// DeliveryEvents returns the newest limit events of a group, oldest first.
func (s *Coordination) DeliveryEvents(ctx context.Context, groupUID string, limit int) ([]delivery.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (
		SELECT e.seq, g.uid, coalesce(r.uid, ''), coalesce(r.path, ''), e.kind, e.status, e.actor, e.summary, e.created_at
		FROM delivery_events e JOIN delivery_groups g ON g.id = e.group_id LEFT JOIN repository_deliveries r ON r.id = e.delivery_id
		WHERE g.uid = ? ORDER BY e.seq DESC LIMIT ?) ORDER BY seq`, groupUID, limit)
	if err != nil {
		return nil, err
	}
	events := []delivery.Event{}
	for rows.Next() {
		var event delivery.Event
		if err := rows.Scan(&event.Seq, &event.GroupUID, &event.RepositoryUID, &event.RepositoryPath, &event.Kind,
			&event.Status, &event.Actor, &event.Summary, &event.At); err != nil {
			return nil, finishRows(rows, "close delivery events", err)
		}
		events = append(events, event)
	}
	return events, finishRows(rows, "close delivery events", rows.Err())
}

const groupSelect = `SELECT g.id, g.uid, i.uid, coalesce(i.project_id, ''), a.number, g.policy, g.status, g.plan_revision, g.plan,
	g.remote_authorization, coalesce(g.dependency_confirmed_at, ''), g.accept_note, g.version, g.created_at,
	coalesce(g.accepted_at, ''), coalesce(g.completed_at, '')
	FROM delivery_groups g JOIN issues i ON i.id = g.issue_id JOIN execution_attempts a ON a.id = g.attempt_id `

// DeliveryGroup returns one group by its public ID.
func (s *Coordination) DeliveryGroup(ctx context.Context, groupUID string) (delivery.Group, error) {
	groups, err := readGroups(ctx, s.db, "WHERE g.uid = ?", groupUID)
	if err != nil {
		return delivery.Group{}, err
	}
	if len(groups) != 1 {
		return delivery.Group{}, store.ErrMissing
	}
	return groups[0], nil
}

// IssueDelivery returns an issue's group of the attempt; attempt 0 selects the
// latest activated one.
func (s *Coordination) IssueDelivery(ctx context.Context, issueUID string, attempt int) (delivery.Group, error) {
	groups, err := readGroups(ctx, s.db, `WHERE i.uid = ? AND g.status <> 'PLANNED' AND (? = 0 OR a.number = ?)
		ORDER BY a.number DESC LIMIT 1`, issueUID, attempt, attempt)
	if err != nil {
		return delivery.Group{}, err
	}
	if len(groups) != 1 {
		return delivery.Group{}, store.ErrMissing
	}
	return groups[0], nil
}

// IssueDeliveries returns activated groups older than beforeAttempt, newest first.
func (s *Coordination) IssueDeliveries(ctx context.Context, issueUID string, beforeAttempt, limit int) ([]delivery.Group, error) {
	return readGroups(ctx, s.db, `WHERE i.uid = ? AND g.status <> 'PLANNED' AND (? = 0 OR a.number < ?)
		ORDER BY a.number DESC LIMIT ?`, issueUID, beforeAttempt, beforeAttempt, limit)
}

// ProjectDeliveries returns the latest activated group of each issue of a project.
func (s *Coordination) ProjectDeliveries(ctx context.Context, projectID string) ([]delivery.Group, error) {
	return readGroups(ctx, s.db, `WHERE i.project_id = ? AND g.status <> 'PLANNED' AND g.id = (
		SELECT g2.id FROM delivery_groups g2 JOIN execution_attempts a2 ON a2.id = g2.attempt_id
		WHERE g2.issue_id = g.issue_id AND g2.status <> 'PLANNED' ORDER BY a2.number DESC LIMIT 1)
		ORDER BY i.issue_key`, projectID)
}

// OpenDeliveries returns activated groups that are not completed.
func (s *Coordination) OpenDeliveries(ctx context.Context) ([]delivery.Group, error) {
	return readGroups(ctx, s.db, "WHERE g.status NOT IN ('PLANNED', 'COMPLETED') ORDER BY g.id")
}

func readGroups(ctx context.Context, q rowReader, where string, args ...any) ([]delivery.Group, error) {
	rows, err := q.QueryContext(ctx, groupSelect+where, args...)
	if err != nil {
		return nil, err
	}
	var groups []delivery.Group
	var ids []int64
	for rows.Next() {
		var group delivery.Group
		var id int64
		var plan string
		if err := rows.Scan(&id, &group.UID, &group.IssueUID, &group.ProjectID, &group.Attempt, &group.Policy, &group.Status,
			&group.PlanRevision, &plan, &group.RemoteAuthorization, &group.DependencyConfirmedAt, &group.Note, &group.Version,
			&group.CreatedAt, &group.AcceptedAt, &group.CompletedAt); err != nil {
			return nil, finishRows(rows, "close delivery groups", err)
		}
		if err := json.Unmarshal([]byte(plan), &group.Plan); err != nil {
			return nil, finishRows(rows, "close delivery groups", fmt.Errorf("decode delivery plan: %w", err))
		}
		groups, ids = append(groups, group), append(ids, id)
	}
	if err := finishRows(rows, "close delivery groups", rows.Err()); err != nil {
		return nil, err
	}
	for i := range groups {
		if groups[i].Repositories, err = readRepositories(ctx, q, "WHERE r.group_id = ?", ids[i]); err != nil {
			return nil, err
		}
	}
	return groups, nil
}

const repositorySelect = `SELECT r.id, r.uid, g.uid, r.repository_id, r.path, r.stage, r.base_commit, r.snapshot_commit, r.patch_sha256,
	r.target_branch, r.delivery_branch, r.status, r.recovery_class, r.recovery_revision, r.failure_reason, r.next_action,
	r.patch_path, r.delivery_commit, r.pr_number, r.pr_url, r.pr_head, r.ci_status, r.approval_status, r.protection_status,
	r.merge_authorized_head, r.merged_commit, coalesce(r.next_check_at, ''), r.version, coalesce(r.completed_at, '')
	FROM repository_deliveries r JOIN delivery_groups g ON g.id = r.group_id `

// readRepositories reads repository deliveries with their gates, in delivery order.
func readRepositories(ctx context.Context, q rowReader, where string, args ...any) ([]delivery.RepositoryDelivery, error) {
	rows, err := q.QueryContext(ctx, repositorySelect+where+" ORDER BY r.stage, r.path", args...)
	if err != nil {
		return nil, err
	}
	var repositories []delivery.RepositoryDelivery
	var ids []int64
	for rows.Next() {
		var r delivery.RepositoryDelivery
		var id int64
		if err := rows.Scan(&id, &r.UID, &r.GroupUID, &r.RepositoryID, &r.Path, &r.Stage, &r.BaseCommit, &r.SnapshotCommit, &r.PatchSHA256,
			&r.TargetBranch, &r.DeliveryBranch, &r.Status, &r.Recovery.Class, &r.Recovery.Revision, &r.Recovery.Reason, &r.Recovery.NextAction,
			&r.PatchPath, &r.DeliveryCommit, &r.PullRequest.Number, &r.PullRequest.URL, &r.PullRequest.Head, &r.CI, &r.Approvals, &r.Protection,
			&r.MergeAuthorizedHead, &r.MergedCommit, &r.NextCheckAt, &r.Version, &r.CompletedAt); err != nil {
			return nil, finishRows(rows, "close repository deliveries", err)
		}
		repositories, ids = append(repositories, r), append(ids, id)
	}
	if err := finishRows(rows, "close repository deliveries", rows.Err()); err != nil {
		return nil, err
	}
	for i := range repositories {
		if repositories[i].Gates, err = readGates(ctx, q, ids[i]); err != nil {
			return nil, err
		}
	}
	return repositories, nil
}

func readGates(ctx context.Context, q rowReader, downstreamID int64) ([]delivery.Gate, error) {
	rows, err := q.QueryContext(ctx, `SELECT u.uid, u.repository_id, u.path, t.kind, t.status, t.module, t.version, t.detail, coalesce(t.checked_at, '')
		FROM delivery_gates t JOIN repository_deliveries u ON u.id = t.upstream_id WHERE t.downstream_id = ? ORDER BY u.path, t.id`, downstreamID)
	if err != nil {
		return nil, err
	}
	gates := []delivery.Gate{}
	for rows.Next() {
		var gate delivery.Gate
		if err := rows.Scan(&gate.UpstreamUID, &gate.UpstreamRepository, &gate.UpstreamPath, &gate.Kind, &gate.Status,
			&gate.Module, &gate.Version, &gate.Detail, &gate.CheckedAt); err != nil {
			return nil, finishRows(rows, "close delivery gates", err)
		}
		gates = append(gates, gate)
	}
	if err := finishRows(rows, "close delivery gates", rows.Err()); err != nil {
		return nil, err
	}
	slices.SortStableFunc(gates, func(a, b delivery.Gate) int {
		return strings.Compare(a.UpstreamPath+"\x00"+gateRank(a.Kind), b.UpstreamPath+"\x00"+gateRank(b.Kind))
	})
	return gates, nil
}

func gateRank(kind delivery.GateKind) string {
	switch kind {
	case delivery.UpstreamMerge:
		return "0"
	case delivery.PackagePublished:
		return "1"
	default:
		return "2"
	}
}
