package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"gorm.io/gorm"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const maxEventSummary = 1000

// rowReader reads through a transaction or the pool.
type rowReader interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// SaveDeliveryPlan stores the plan as a PLANNED group, replacing an earlier
// PLANNED one of the same attempt.
func (s *Store) SaveDeliveryPlan(ctx context.Context, issueUID string, attempt int, group deliveryapi.Group) error {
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
		var existing delivery.Delivery
		err = groupOfAttempt(ctx, tx, attemptID).One(&existing)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return insertDeliveryPlan(ctx, tx, attemptID, issueID, group, string(plan))
		}
		if err != nil {
			return err
		}
		if existing.Status != delivery.Planned {
			return store.ErrStale
		}
		if err := deletePlannedGroup(ctx, tx, existing.ID); err != nil {
			return err
		}
		return insertDeliveryPlan(ctx, tx, attemptID, issueID, group, string(plan))
	})
}

func deletePlannedGroup(ctx context.Context, tx *sql.Tx, groupID int64) error {
	for _, statement := range []string{
		`DELETE FROM delivery_events WHERE group_id = ?`,
		`DELETE FROM delivery_repositories WHERE group_id = ?`,
		`DELETE FROM deliveries WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, statement, groupID); err != nil {
			return err
		}
	}
	return nil
}

// groupOfAttempt selects the delivery group of an attempt; it has at most one.
func groupOfAttempt(ctx context.Context, tx *sql.Tx, attemptID int64) delivery.DeliveryQuerySet {
	return delivery.NewDeliveryQuerySet(ctx, bind(tx)).AttemptIDEq(attemptID)
}

func insertDeliveryPlan(ctx context.Context, tx *sql.Tx, attemptID, issueID int64, group deliveryapi.Group, plan string) error {
	db := bind(tx)
	now := utcNow()
	row := delivery.Delivery{
		UID:                 group.UID,
		AttemptID:           attemptID,
		IssueID:             issueID,
		Policy:              group.Policy,
		Status:              delivery.Planned,
		PlanRevision:        group.PlanRevision,
		Plan:                plan,
		RemoteAuthorization: group.RemoteAuthorization,
		AcceptNote:          group.Note,
		CreatedAt:           now,
		UpdatedAt:           now,
	}
	// A new delivery takes the table's first version.
	if err := row.Create(db.WithContext(ctx).Omit("version")); err != nil {
		return err
	}
	for _, repository := range group.Repositories {
		var registered projectmodel.Repository
		err := projectmodel.NewRepositoryQuerySet(ctx, db).UIDEq(repository.RepositoryID).One(&registered)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return store.ErrMissing
		}
		if err != nil {
			return err
		}
		stored := delivery.DeliveryRepository{
			UID:            repository.UID,
			GroupID:        row.ID,
			RepositoryID:   registered.ID,
			Path:           repository.Path,
			BaseCommit:     repository.BaseCommit,
			SnapshotCommit: repository.SnapshotCommit,
			PatchSHA256:    repository.PatchSHA256,
			TargetBranch:   repository.TargetBranch,
			DeliveryBranch: repository.DeliveryBranch,
			Status:         delivery.Pending,
			RecoveryClass:  delivery.RecoveryNone,
			CreatedAt:      now,
			UpdatedAt:      now,
			Operations:     "{}",
		}
		if err := stored.Create(db.WithContext(ctx).Omit("version")); err != nil {
			return err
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
	var group delivery.Delivery
	err = groupOfAttempt(ctx, tx, attemptID).One(&group)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if group.Status != delivery.Planned {
		return true, group.Status == delivery.GroupCompleted, nil
	}
	groupID, policy := group.ID, group.Policy
	now := utcNow()
	repositories, err := delivery.NewDeliveryRepositoryQuerySet(ctx, bind(tx)).GroupIDEq(groupID).Count()
	if err != nil {
		return true, false, err
	}
	// With nothing to deliver, any policy is already satisfied.
	if policy != delivery.KeepIsolated && repositories > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET status = 'PENDING', accepted_at = ?, updated_at = ?, version = version + 1
			WHERE id = ?`, now, now, groupID); err != nil {
			return true, false, err
		}
		return true, false, insertDeliveryEvent(ctx, tx, groupID, 0, deliveryapi.Event{
			Kind:    "ACCEPTED",
			Status:  string(delivery.GroupPending),
			Actor:   delivery.ActorDirector,
			Summary: "Execution accepted. Delivery policy: " + strings.ReplaceAll(strings.ToLower(string(policy)), "_", " ") + ".",
		})
	}
	if _, err := tx.ExecContext(ctx, `UPDATE delivery_repositories SET status = 'COMPLETED', completed_at = ?, updated_at = ?, version = version + 1
		WHERE group_id = ?`, now, now, groupID); err != nil {
		return true, false, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET status = 'COMPLETED', accepted_at = ?, completed_at = ?, updated_at = ?, version = version + 1
		WHERE id = ?`, now, now, now, groupID); err != nil {
		return true, false, err
	}
	return true, true, insertDeliveryEvent(ctx, tx, groupID, 0, deliveryapi.Event{
		Kind:    "ACCEPTED",
		Status:  string(delivery.GroupCompleted),
		Actor:   delivery.ActorDirector,
		Summary: "Execution accepted without publishing. Changes stay in the isolated workspaces.",
	})
}

func insertDeliveryEvent(ctx context.Context, tx *sql.Tx, groupID, repositoryID int64, event deliveryapi.Event) error {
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
func (s *Store) ChangeRepository(ctx context.Context, change store.Change) (deliveryapi.RepositoryDelivery, error) {
	var result deliveryapi.RepositoryDelivery
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var id, groupID int64
		var groupStatus string
		err := tx.QueryRowContext(ctx, `SELECT r.id, r.group_id, g.status FROM delivery_repositories r
			JOIN deliveries g ON g.id = r.group_id WHERE r.uid = ?`, change.UID).Scan(&id, &groupID, &groupStatus)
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
		// A change with no event kind is a silent update.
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

func readRepository(ctx context.Context, q rowReader, id int64) (deliveryapi.RepositoryDelivery, error) {
	repositories, err := readRepositories(ctx, q, "WHERE r.id = ?", id)
	if err != nil {
		return deliveryapi.RepositoryDelivery{}, err
	}
	if len(repositories) != 1 {
		return deliveryapi.RepositoryDelivery{}, store.ErrMissing
	}
	return repositories[0], nil
}

func applyFields(current deliveryapi.RepositoryDelivery, change store.Change) deliveryapi.RepositoryDelivery {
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
	if set.Recovery != nil {
		next.Recovery = *set.Recovery
		next.Recovery.Revision = current.Recovery.Revision + 1
	}
	if change.To == delivery.Completed {
		next.CompletedAt = utcNow()
	}
	return next
}

func writeRepository(ctx context.Context, tx *sql.Tx, id, version int64, next deliveryapi.RepositoryDelivery) error {
	// The write applies only to the version that was read.
	rows := delivery.NewDeliveryRepositoryQuerySet(ctx, bind(tx)).IDEq(id).VersionEq(version)
	return singleUpdate(rows.GetUpdater().
		SetStatus(next.Status).SetRecoveryClass(next.Recovery.Class).SetRecoveryRevision(next.Recovery.Revision).
		SetFailureReason(next.Recovery.Reason).SetNextAction(next.Recovery.NextAction).SetPatchPath(next.PatchPath).
		SetDeliveryCommit(next.DeliveryCommit).SetPRNumber(next.PullRequest.Number).SetPRURL(next.PullRequest.URL).
		SetPRHead(next.PullRequest.Head).SetCompletedAt(optional(next.CompletedAt)).SetVersion(version + 1).SetUpdatedAt(utcNow()).UpdateNum())
}

// settleGroup derives the group status from its repositories. The completion
// of the whole group is the only thing that moves the issue to Done.
func settleGroup(ctx context.Context, tx *sql.Tx, groupID int64) error {
	db := bind(tx)
	var repositories []delivery.DeliveryRepository
	if err := delivery.NewDeliveryRepositoryQuerySet(ctx, db).GroupIDEq(groupID).All(&repositories); err != nil {
		return err
	}
	var statuses []delivery.RepositoryStatus
	for _, repository := range repositories {
		statuses = append(statuses, repository.Status)
	}
	var group delivery.Delivery
	if err := delivery.NewDeliveryQuerySet(ctx, db).IDEq(groupID).One(&group); err != nil {
		return err
	}
	current, issueID := group.Status, group.IssueID
	derived := delivery.DeriveGroup(statuses)
	if derived == current {
		return nil
	}
	now := utcNow()
	if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET status = ?, completed_at = CASE WHEN ? = 'COMPLETED' THEN ? ELSE completed_at END,
		version = version + 1, updated_at = ? WHERE id = ?`, derived, derived, now, now, groupID); err != nil {
		return err
	}
	if derived != delivery.GroupCompleted {
		return nil
	}
	event := deliveryapi.Event{
		Kind:    "GROUP_COMPLETED",
		Status:  string(derived),
		Actor:   delivery.ActorRuntime,
		Summary: "The delivery policy is satisfied for every repository.",
	}
	if err := insertDeliveryEvent(ctx, tx, groupID, 0, event); err != nil {
		return err
	}
	var issue workmodel.Issue
	if err := workmodel.NewIssueQuerySet(ctx, db).IDEq(issueID).One(&issue); err != nil {
		return err
	}
	if issue.Status != workmodel.InReview {
		return nil
	}
	return updateIssueLifecycle(ctx, tx, issueID, workmodel.InReview, workmodel.Done, workapi.ActorRuntime)
}

// writeRepositoryState replaces one of the JSON state columns of a repository
// delivery, inside the transaction that read it.
func writeRepositoryState(ctx context.Context, tx *sql.Tx, id int64, column string, state any) error {
	document, err := json.Marshal(state)
	if err != nil {
		return err
	}
	return singleWrite(tx.ExecContext(ctx, `UPDATE delivery_repositories SET `+column+` = ? WHERE id = ?`, string(document), id))
}

// repositoryRow selects a repository delivery by its public ID.
func repositoryRow(ctx context.Context, tx *sql.Tx, uid string) delivery.DeliveryRepositoryQuerySet {
	return delivery.NewDeliveryRepositoryQuerySet(ctx, bind(tx)).UIDEq(uid)
}

// operations reads the operation ledger of a repository delivery.
func operations(ctx context.Context, tx *sql.Tx, uid string) (delivery.DeliveryRepository, map[delivery.OperationKind]delivery.OperationState, error) {
	var repository delivery.DeliveryRepository
	if err := repositoryRow(ctx, tx, uid).One(&repository); err != nil {
		return repository, nil, missing(err)
	}
	ledger := map[delivery.OperationKind]delivery.OperationState{}
	return repository, ledger, json.Unmarshal([]byte(repository.Operations), &ledger)
}

// StartOperation records the intent of an operation, or returns the record an
// earlier start left. The original intent is kept, so a retry repeats exactly
// what was first decided (for example the commit time).
func (s *Store) StartOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, intent json.RawMessage) (deliveryapi.Operation, error) {
	operation := deliveryapi.Operation{Kind: kind}
	if len(intent) == 0 {
		intent = json.RawMessage("{}")
	}
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		repository, ledger, err := operations(ctx, tx, repositoryUID)
		if err != nil {
			return err
		}
		now := utcNow()
		entry, resumed := ledger[kind]
		operation.Resumed = resumed
		if !resumed {
			entry = delivery.OperationState{Status: delivery.OperationPending, Intent: intent, Result: json.RawMessage("{}"), Attempts: 1, CreatedAt: now, UpdatedAt: now}
		}
		operation.Status, operation.Error, operation.Attempts = entry.Status, entry.Error, entry.Attempts
		operation.Intent, operation.Result = entry.Intent, entry.Result
		if resumed && entry.Status != delivery.OperationSucceeded {
			entry.Status, entry.Error, entry.Attempts, entry.UpdatedAt = delivery.OperationPending, "", entry.Attempts+1, now
			operation.Attempts, operation.Status, operation.Error = entry.Attempts, entry.Status, ""
		}
		if resumed && entry.Status == delivery.OperationSucceeded {
			return nil
		}
		ledger[kind] = entry
		return writeRepositoryState(ctx, tx, repository.ID, "operations", ledger)
	})
	return operation, err
}

// FinishOperation records the outcome of a started operation. Recording the
// same outcome again is a no-op; recording a different one is stale.
func (s *Store) FinishOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, status delivery.OperationStatus, result json.RawMessage, failure string) error {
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
		repository, ledger, err := operations(ctx, tx, repositoryUID)
		if err != nil {
			return err
		}
		entry, started := ledger[kind]
		if !started {
			return store.ErrMissing
		}
		if entry.Status == status {
			return nil
		}
		if entry.Status != delivery.OperationPending {
			return store.ErrStale
		}
		entry.Status, entry.Result, entry.Error, entry.UpdatedAt = status, result, failure, utcNow()
		ledger[kind] = entry
		return writeRepositoryState(ctx, tx, repository.ID, "operations", ledger)
	})
}

// PendingOperations returns operations whose outcome was never recorded, in
// the order they were first started.
func (s *Store) PendingOperations(ctx context.Context) ([]store.PendingOperation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.uid, g.uid, o.key FROM delivery_repositories r, json_each(r.operations) o
		JOIN deliveries g ON g.id = r.group_id
		WHERE json_extract(o.value, '$.status') = 'PENDING' ORDER BY json_extract(o.value, '$.createdAt'), r.id, o.key`)
	if err != nil {
		return nil, err
	}
	var result []store.PendingOperation
	for rows.Next() {
		var pending store.PendingOperation
		if err := rows.Scan(&pending.RepositoryUID, &pending.GroupUID, &pending.Kind); err != nil {
			return nil, finishRows(rows, "close pending operations", err)
		}
		result = append(result, pending)
	}
	return result, finishRows(rows, "close pending operations", rows.Err())
}

// DeliveryEvents returns the newest limit events of a group, oldest first.
func (s *Store) DeliveryEvents(ctx context.Context, groupUID string, limit int) ([]deliveryapi.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (
		SELECT e.seq, g.uid, coalesce(r.uid, ''), coalesce(r.path, ''), e.kind, e.status, e.actor, e.summary, e.created_at
		FROM delivery_events e JOIN deliveries g ON g.id = e.group_id LEFT JOIN delivery_repositories r ON r.id = e.delivery_id
		WHERE g.uid = ? ORDER BY e.seq DESC LIMIT ?) ORDER BY seq`, groupUID, limit)
	if err != nil {
		return nil, err
	}
	events := []deliveryapi.Event{}
	for rows.Next() {
		var event deliveryapi.Event
		if err := rows.Scan(&event.Seq, &event.GroupUID, &event.RepositoryUID, &event.RepositoryPath, &event.Kind,
			&event.Status, &event.Actor, &event.Summary, &event.At); err != nil {
			return nil, finishRows(rows, "close delivery events", err)
		}
		events = append(events, event)
	}
	return events, finishRows(rows, "close delivery events", rows.Err())
}

const groupSelect = `SELECT g.id, g.uid, i.uid, coalesce(p.uid, ''), a.number, g.policy, g.status, g.plan_revision, g.plan,
	g.remote_authorization, g.accept_note, g.version, g.created_at,
	coalesce(g.accepted_at, ''), coalesce(g.completed_at, '')
	FROM deliveries g JOIN issues i ON i.id = g.issue_id JOIN execution_attempts a ON a.id = g.attempt_id
	LEFT JOIN projects p ON p.id = i.project_id `

// DeliveryGroup returns one group by its public ID.
func (s *Store) DeliveryGroup(ctx context.Context, groupUID string) (deliveryapi.Group, error) {
	groups, err := readGroups(ctx, s.db, "WHERE g.uid = ?", groupUID)
	if err != nil {
		return deliveryapi.Group{}, err
	}
	if len(groups) != 1 {
		return deliveryapi.Group{}, store.ErrMissing
	}
	return groups[0], nil
}

// IssueDelivery returns an issue's group of the attempt; attempt 0 selects the
// latest activated one.
func (s *Store) IssueDelivery(ctx context.Context, issueUID string, attempt int) (deliveryapi.Group, error) {
	groups, err := readGroups(ctx, s.db, `WHERE i.uid = ? AND g.status <> 'PLANNED' AND (? = 0 OR a.number = ?)
		ORDER BY a.number DESC LIMIT 1`, issueUID, attempt, attempt)
	if err != nil {
		return deliveryapi.Group{}, err
	}
	if len(groups) != 1 {
		return deliveryapi.Group{}, store.ErrMissing
	}
	return groups[0], nil
}

// IssueDeliveries returns activated groups older than beforeAttempt, newest first.
func (s *Store) IssueDeliveries(ctx context.Context, issueUID string, beforeAttempt, limit int) ([]deliveryapi.Group, error) {
	return readGroups(ctx, s.db, `WHERE i.uid = ? AND g.status <> 'PLANNED' AND (? = 0 OR a.number < ?)
		ORDER BY a.number DESC LIMIT ?`, issueUID, beforeAttempt, beforeAttempt, limit)
}

// ProjectDeliveries returns the latest activated group of each issue of a project.
func (s *Store) ProjectDeliveries(ctx context.Context, projectID string) ([]deliveryapi.Group, error) {
	return readGroups(ctx, s.db, `WHERE p.uid = ? AND g.status <> 'PLANNED' AND g.id = (
		SELECT g2.id FROM deliveries g2 JOIN execution_attempts a2 ON a2.id = g2.attempt_id
		WHERE g2.issue_id = g.issue_id AND g2.status <> 'PLANNED' ORDER BY a2.number DESC LIMIT 1)
		ORDER BY i.issue_key`, projectID)
}

// OpenDeliveries returns activated groups that are not completed.
func (s *Store) OpenDeliveries(ctx context.Context) ([]deliveryapi.Group, error) {
	return readGroups(ctx, s.db, "WHERE g.status NOT IN ('PLANNED', 'COMPLETED') ORDER BY g.id")
}

func readGroups(ctx context.Context, q rowReader, where string, args ...any) ([]deliveryapi.Group, error) {
	rows, err := q.QueryContext(ctx, groupSelect+where, args...)
	if err != nil {
		return nil, err
	}
	var groups []deliveryapi.Group
	var ids []int64
	for rows.Next() {
		var group deliveryapi.Group
		var id int64
		var plan string
		if err := rows.Scan(&id, &group.UID, &group.IssueUID, &group.ProjectID, &group.Attempt, &group.Policy, &group.Status,
			&group.PlanRevision, &plan, &group.RemoteAuthorization, &group.Note, &group.Version,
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

const repositorySelect = `SELECT r.uid, g.uid, rp.uid, r.path, r.base_commit, r.snapshot_commit, r.patch_sha256,
	r.target_branch, r.delivery_branch, r.status, r.recovery_class, r.recovery_revision, r.failure_reason, r.next_action,
	r.patch_path, r.delivery_commit, r.pr_number, r.pr_url, r.pr_head, r.version, coalesce(r.completed_at, '')
	FROM delivery_repositories r JOIN deliveries g ON g.id = r.group_id JOIN repositories rp ON rp.id = r.repository_id `

// readRepositories reads repository deliveries in path order.
func readRepositories(ctx context.Context, q rowReader, where string, args ...any) ([]deliveryapi.RepositoryDelivery, error) {
	rows, err := q.QueryContext(ctx, repositorySelect+where+" ORDER BY r.path", args...)
	if err != nil {
		return nil, err
	}
	var repositories []deliveryapi.RepositoryDelivery
	for rows.Next() {
		var r deliveryapi.RepositoryDelivery
		if err := rows.Scan(&r.UID, &r.GroupUID, &r.RepositoryID, &r.Path, &r.BaseCommit, &r.SnapshotCommit, &r.PatchSHA256,
			&r.TargetBranch, &r.DeliveryBranch, &r.Status, &r.Recovery.Class, &r.Recovery.Revision, &r.Recovery.Reason, &r.Recovery.NextAction,
			&r.PatchPath, &r.DeliveryCommit, &r.PullRequest.Number, &r.PullRequest.URL, &r.PullRequest.Head, &r.Version, &r.CompletedAt); err != nil {
			return nil, finishRows(rows, "close repository deliveries", err)
		}
		repositories = append(repositories, r)
	}
	return repositories, finishRows(rows, "close repository deliveries", rows.Err())
}
