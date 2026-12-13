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

	"gorm.io/gorm"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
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
func (s *Store) SaveDeliveryPlan(ctx context.Context, issueUID string, attempt int, group delivery.Group) error {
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
		var existing delivery.GroupRow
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
func groupOfAttempt(ctx context.Context, tx *sql.Tx, attemptID int64) delivery.GroupRowQuerySet {
	return delivery.NewGroupRowQuerySet(ctx, bind(tx)).AttemptIDEq(attemptID)
}

func insertDeliveryPlan(ctx context.Context, tx *sql.Tx, attemptID, issueID int64, group delivery.Group, plan string) error {
	db := bind(tx)
	now := utcNow()
	row := delivery.GroupRow{
		UID:                   group.UID,
		AttemptID:             attemptID,
		IssueID:               issueID,
		Policy:                group.Policy,
		Status:                delivery.Planned,
		PlanRevision:          group.PlanRevision,
		Plan:                  plan,
		RemoteAuthorization:   group.RemoteAuthorization,
		DependencyConfirmedAt: optional(group.DependencyConfirmedAt),
		AcceptNote:            group.Note,
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	// A new delivery takes the table's first version.
	if err := row.Create(db.WithContext(ctx).Omit("version")); err != nil {
		return err
	}
	rows := make(map[string]int64, len(group.Repositories))
	uids := make(map[string]string, len(group.Repositories))
	for _, repository := range group.Repositories {
		var registered projectmodel.RepositoryRecord
		err := projectmodel.NewRepositoryRecordQuerySet(ctx, db).UIDEq(repository.RepositoryID).One(&registered)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return store.ErrMissing
		}
		if err != nil {
			return err
		}
		stored := delivery.RepositoryRow{
			UID:              repository.UID,
			GroupID:          row.ID,
			RepositoryID:     registered.ID,
			Path:             repository.Path,
			Stage:            repository.Stage,
			BaseCommit:       repository.BaseCommit,
			SnapshotCommit:   repository.SnapshotCommit,
			PatchSHA256:      repository.PatchSHA256,
			TargetBranch:     repository.TargetBranch,
			DeliveryBranch:   repository.DeliveryBranch,
			Status:           delivery.Pending,
			RecoveryClass:    delivery.RecoveryNone,
			CIStatus:         delivery.Unknown,
			ApprovalStatus:   delivery.Unknown,
			ProtectionStatus: delivery.Unknown,
			CreatedAt:        now,
			UpdatedAt:        now,
			Gates:            "[]",
			Operations:       "{}",
		}
		if err := stored.Create(db.WithContext(ctx).Omit("version")); err != nil {
			return err
		}
		rows[repository.RepositoryID] = stored.ID
		uids[repository.RepositoryID] = repository.UID
	}
	gates := map[string][]delivery.GateState{}
	for _, dependency := range group.Plan.Dependencies {
		for _, kind := range dependency.Kinds {
			gate := delivery.GateState{UpstreamUID: uids[dependency.Upstream], Kind: kind, Status: delivery.GatePending}
			if kind.Package() {
				gate.Module, gate.Version = dependency.Module, dependency.Version
				if !group.Policy.Remote() {
					gate.Status = delivery.GateNotRequired
				}
			}
			downstream := uids[dependency.Downstream]
			gates[downstream] = append(gates[downstream], gate)
		}
	}
	for downstream, list := range gates {
		document, err := json.Marshal(list)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE delivery_repositories SET gates = ? WHERE uid = ?`, string(document), downstream); err != nil {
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
	var group delivery.GroupRow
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
	repositories, err := delivery.NewRepositoryRowQuerySet(ctx, bind(tx)).GroupIDEq(groupID).Count()
	if err != nil {
		return true, false, err
	}
	// With nothing to deliver, any policy is already satisfied.
	if policy != delivery.KeepIsolated && repositories > 0 {
		if _, err := tx.ExecContext(ctx, `UPDATE deliveries SET status = 'PENDING', accepted_at = ?, updated_at = ?, version = version + 1
			WHERE id = ?`, now, now, groupID); err != nil {
			return true, false, err
		}
		return true, false, insertDeliveryEvent(ctx, tx, groupID, 0, delivery.Event{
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
	return true, true, insertDeliveryEvent(ctx, tx, groupID, 0, delivery.Event{
		Kind:    "ACCEPTED",
		Status:  string(delivery.GroupCompleted),
		Actor:   delivery.ActorDirector,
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
func (s *Store) ChangeRepository(ctx context.Context, change delivery.Change) (delivery.RepositoryDelivery, error) {
	var result delivery.RepositoryDelivery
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
	// The write applies only to the version that was read.
	rows := delivery.NewRepositoryRowQuerySet(ctx, bind(tx)).IDEq(id).VersionEq(version)
	return singleUpdate(rows.GetUpdater().
		SetStatus(next.Status).SetRecoveryClass(next.Recovery.Class).SetRecoveryRevision(next.Recovery.Revision).
		SetFailureReason(next.Recovery.Reason).SetNextAction(next.Recovery.NextAction).SetPatchPath(next.PatchPath).
		SetDeliveryCommit(next.DeliveryCommit).SetPRNumber(next.PullRequest.Number).SetPRURL(next.PullRequest.URL).
		SetPRHead(next.PullRequest.Head).SetCIStatus(next.CI).SetApprovalStatus(next.Approvals).
		SetProtectionStatus(next.Protection).SetMergeAuthorizedHead(next.MergeAuthorizedHead).
		SetMergedCommit(next.MergedCommit).SetNextCheckAt(optional(next.NextCheckAt)).
		SetCompletedAt(optional(next.CompletedAt)).SetVersion(version + 1).SetUpdatedAt(utcNow()).UpdateNum())
}

// settleGroup derives the group status from its repositories. The completion
// of the whole group is the only thing that moves the issue to Done.
func settleGroup(ctx context.Context, tx *sql.Tx, groupID int64) error {
	db := bind(tx)
	var repositories []delivery.RepositoryRow
	if err := delivery.NewRepositoryRowQuerySet(ctx, db).GroupIDEq(groupID).All(&repositories); err != nil {
		return err
	}
	var statuses []delivery.RepositoryStatus
	for _, repository := range repositories {
		statuses = append(statuses, repository.Status)
	}
	var group delivery.GroupRow
	if err := delivery.NewGroupRowQuerySet(ctx, db).IDEq(groupID).One(&group); err != nil {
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
	event := delivery.Event{
		Kind:    "GROUP_COMPLETED",
		Status:  string(derived),
		Actor:   delivery.ActorRuntime,
		Summary: "The delivery policy is satisfied for every repository.",
	}
	if err := insertDeliveryEvent(ctx, tx, groupID, 0, event); err != nil {
		return err
	}
	var issue workmodel.IssueRow
	if err := workmodel.NewIssueRowQuerySet(ctx, db).IDEq(issueID).One(&issue); err != nil {
		return err
	}
	if issue.Status != workmodel.InReview {
		return nil
	}
	return updateIssueLifecycle(ctx, tx, issueID, workmodel.InReview, workmodel.Done, workmodel.ActorRuntime)
}

// ChangeGate updates one dependency gate of a repository delivery.
func (s *Store) ChangeGate(ctx context.Context, change delivery.GateChange) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		var downstream delivery.RepositoryRow
		if err := repositoryRow(ctx, tx, change.DownstreamUID).One(&downstream); err != nil {
			return missing(err)
		}
		var gates []delivery.GateState
		if err := json.Unmarshal([]byte(downstream.Gates), &gates); err != nil {
			return err
		}
		index := slices.IndexFunc(gates, func(g delivery.GateState) bool {
			return g.UpstreamUID == change.UpstreamUID && g.Kind == change.Kind
		})
		if index < 0 {
			return store.ErrStale
		}
		gates[index].Status, gates[index].Detail, gates[index].CheckedAt = change.Status, change.Detail, optional(utcNow())
		if err := writeRepositoryState(ctx, tx, downstream.ID, "gates", gates); err != nil {
			return err
		}
		if change.Event == nil {
			return nil
		}
		return insertDeliveryEvent(ctx, tx, downstream.GroupID, downstream.ID, *change.Event)
	})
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
func repositoryRow(ctx context.Context, tx *sql.Tx, uid string) delivery.RepositoryRowQuerySet {
	return delivery.NewRepositoryRowQuerySet(ctx, bind(tx)).UIDEq(uid)
}

// operations reads the operation ledger of a repository delivery.
func operations(ctx context.Context, tx *sql.Tx, uid string) (delivery.RepositoryRow, map[delivery.OperationKind]delivery.OperationState, error) {
	var repository delivery.RepositoryRow
	if err := repositoryRow(ctx, tx, uid).One(&repository); err != nil {
		return repository, nil, missing(err)
	}
	ledger := map[delivery.OperationKind]delivery.OperationState{}
	return repository, ledger, json.Unmarshal([]byte(repository.Operations), &ledger)
}

// StartOperation records the intent of an operation, or returns the record an
// earlier start left. The original intent is kept, so a retry repeats exactly
// what was first decided (for example the commit time).
func (s *Store) StartOperation(ctx context.Context, repositoryUID string, kind delivery.OperationKind, intent json.RawMessage) (delivery.Operation, error) {
	operation := delivery.Operation{Kind: kind}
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
func (s *Store) PendingOperations(ctx context.Context) ([]delivery.PendingOperation, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT r.uid, g.uid, o.key FROM delivery_repositories r, json_each(r.operations) o
		JOIN deliveries g ON g.id = r.group_id
		WHERE json_extract(o.value, '$.status') = 'PENDING' ORDER BY json_extract(o.value, '$.createdAt'), r.id, o.key`)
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
func (s *Store) DueDeliveries(ctx context.Context, now time.Time, limit int) ([]delivery.RepositoryRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.uid, r.uid FROM delivery_repositories r JOIN deliveries g ON g.id = r.group_id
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
func (s *Store) DeliveryEvents(ctx context.Context, groupUID string, limit int) ([]delivery.Event, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT * FROM (
		SELECT e.seq, g.uid, coalesce(r.uid, ''), coalesce(r.path, ''), e.kind, e.status, e.actor, e.summary, e.created_at
		FROM delivery_events e JOIN deliveries g ON g.id = e.group_id LEFT JOIN delivery_repositories r ON r.id = e.delivery_id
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

const groupSelect = `SELECT g.id, g.uid, i.uid, coalesce(p.uid, ''), a.number, g.policy, g.status, g.plan_revision, g.plan,
	g.remote_authorization, coalesce(g.dependency_confirmed_at, ''), g.accept_note, g.version, g.created_at,
	coalesce(g.accepted_at, ''), coalesce(g.completed_at, '')
	FROM deliveries g JOIN issues i ON i.id = g.issue_id JOIN execution_attempts a ON a.id = g.attempt_id
	LEFT JOIN projects p ON p.id = i.project_id `

// DeliveryGroup returns one group by its public ID.
func (s *Store) DeliveryGroup(ctx context.Context, groupUID string) (delivery.Group, error) {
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
func (s *Store) IssueDelivery(ctx context.Context, issueUID string, attempt int) (delivery.Group, error) {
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
func (s *Store) IssueDeliveries(ctx context.Context, issueUID string, beforeAttempt, limit int) ([]delivery.Group, error) {
	return readGroups(ctx, s.db, `WHERE i.uid = ? AND g.status <> 'PLANNED' AND (? = 0 OR a.number < ?)
		ORDER BY a.number DESC LIMIT ?`, issueUID, beforeAttempt, beforeAttempt, limit)
}

// ProjectDeliveries returns the latest activated group of each issue of a project.
func (s *Store) ProjectDeliveries(ctx context.Context, projectID string) ([]delivery.Group, error) {
	return readGroups(ctx, s.db, `WHERE p.uid = ? AND g.status <> 'PLANNED' AND g.id = (
		SELECT g2.id FROM deliveries g2 JOIN execution_attempts a2 ON a2.id = g2.attempt_id
		WHERE g2.issue_id = g.issue_id AND g2.status <> 'PLANNED' ORDER BY a2.number DESC LIMIT 1)
		ORDER BY i.issue_key`, projectID)
}

// OpenDeliveries returns activated groups that are not completed.
func (s *Store) OpenDeliveries(ctx context.Context) ([]delivery.Group, error) {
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

const repositorySelect = `SELECT r.id, r.uid, g.uid, rp.uid, r.path, r.stage, r.base_commit, r.snapshot_commit, r.patch_sha256,
	r.target_branch, r.delivery_branch, r.status, r.recovery_class, r.recovery_revision, r.failure_reason, r.next_action,
	r.patch_path, r.delivery_commit, r.pr_number, r.pr_url, r.pr_head, r.ci_status, r.approval_status, r.protection_status,
	r.merge_authorized_head, r.merged_commit, coalesce(r.next_check_at, ''), r.version, coalesce(r.completed_at, '')
	FROM delivery_repositories r JOIN deliveries g ON g.id = r.group_id JOIN repositories rp ON rp.id = r.repository_id `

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

// readGates reads the gates of a repository delivery, by upstream path and then
// in the order the conditions can be met.
func readGates(ctx context.Context, q rowReader, downstreamID int64) ([]delivery.Gate, error) {
	rows, err := q.QueryContext(ctx, `SELECT u.uid, rp.uid, u.path, json_extract(t.value, '$.kind'), json_extract(t.value, '$.status'),
		json_extract(t.value, '$.module'), json_extract(t.value, '$.version'), json_extract(t.value, '$.detail'),
		coalesce(json_extract(t.value, '$.checkedAt'), '')
		FROM delivery_repositories d, json_each(d.gates) t
		JOIN delivery_repositories u ON u.uid = json_extract(t.value, '$.upstreamId')
		JOIN repositories rp ON rp.id = u.repository_id WHERE d.id = ?
		ORDER BY u.path, CASE json_extract(t.value, '$.kind') WHEN 'UPSTREAM_MERGE' THEN 0 WHEN 'PACKAGE_PUBLISHED' THEN 1 ELSE 2 END`, downstreamID)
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
	return gates, finishRows(rows, "close delivery gates", rows.Err())
}
