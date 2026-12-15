package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"time"

	"gorm.io/gorm"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const maxEventSummary = 1000

var repositoryTransitions = map[models.DeliveryRepositoryStatus][]models.DeliveryRepositoryStatus{
	models.DeliveryRepositoryStatusPending: {models.DeliveryRepositoryStatusRunning, models.DeliveryRepositoryStatusCompleted, models.DeliveryRepositoryStatusBlocked, models.DeliveryRepositoryStatusFailed},
	models.DeliveryRepositoryStatusRunning: {models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusCompleted, models.DeliveryRepositoryStatusBlocked, models.DeliveryRepositoryStatusFailed},
	models.DeliveryRepositoryStatusBlocked: {models.DeliveryRepositoryStatusPending, models.DeliveryRepositoryStatusFailed},
	models.DeliveryRepositoryStatusFailed:  {models.DeliveryRepositoryStatusPending},
}

const deliverySelect = `SELECT d.*, e.issue_id AS issue_id, i.project_id AS project_id, a.number AS attempt_number
	FROM deliveries d JOIN execution_attempts a ON a.id = d.attempt_id JOIN executions e ON e.id = a.execution_id
	JOIN issues i ON i.id = e.issue_id `

func (s *Store) Delivery(ctx context.Context, id int64) (api.Delivery, error) {
	deliveries, err := s.readDeliveries(ctx, "WHERE d.id = ?", id)
	if err != nil {
		return api.Delivery{}, err
	}
	if len(deliveries) != 1 {
		return api.Delivery{}, store.ErrMissing
	}
	return deliveries[0], nil
}

func (s *Store) AttemptDelivery(ctx context.Context, attemptID int64) (api.Delivery, error) {
	deliveries, err := s.readDeliveries(ctx, "WHERE d.attempt_id = ?", attemptID)
	if err != nil {
		return api.Delivery{}, err
	}
	if len(deliveries) != 1 {
		return api.Delivery{}, store.ErrMissing
	}
	return deliveries[0], nil
}

func (s *Store) IssueDelivery(ctx context.Context, issueID int64, attemptNumber int) (api.Delivery, error) {
	deliveries, err := s.readDeliveries(ctx, `WHERE e.issue_id = ? AND d.status <> 'PLANNED' AND (? = 0 OR a.number = ?)
		ORDER BY a.number DESC LIMIT 1`, issueID, attemptNumber, attemptNumber)
	if err != nil {
		return api.Delivery{}, err
	}
	if len(deliveries) != 1 {
		return api.Delivery{}, store.ErrMissing
	}
	return deliveries[0], nil
}

func (s *Store) IssueDeliveries(ctx context.Context, issueID int64, beforeAttempt, limit int) ([]api.Delivery, error) {
	return s.readDeliveries(ctx, `WHERE e.issue_id = ? AND d.status <> 'PLANNED' AND (? = 0 OR a.number < ?)
		ORDER BY a.number DESC LIMIT ?`, issueID, beforeAttempt, beforeAttempt, limit)
}

func (s *Store) ProjectDeliveries(ctx context.Context, projectID int64) ([]api.Delivery, error) {
	return s.readDeliveries(ctx, `WHERE i.project_id = ? AND d.status <> 'PLANNED' AND d.id = (
		SELECT d2.id FROM deliveries d2 JOIN execution_attempts a2 ON a2.id = d2.attempt_id JOIN executions e2 ON e2.id = a2.execution_id
		WHERE e2.issue_id = e.issue_id AND d2.status <> 'PLANNED' ORDER BY a2.number DESC LIMIT 1)
		ORDER BY i.id`, projectID)
}

func (s *Store) OpenDeliveries(ctx context.Context) ([]api.Delivery, error) {
	return s.readDeliveries(ctx, "WHERE d.status NOT IN ('PLANNED', 'COMPLETED') ORDER BY d.id")
}

func (s *Store) readDeliveries(ctx context.Context, where string, args ...any) ([]api.Delivery, error) {
	deliveries := []api.Delivery{}
	if err := s.orm.WithContext(ctx).Raw(deliverySelect+where, args...).Scan(&deliveries).Error; err != nil {
		return nil, err
	}
	for i := range deliveries {
		deliveries[i].Repositories = []models.DeliveryRepository{}
		err := models.NewDeliveryRepositoryQuerySet(ctx, s.orm).DeliveryIDEq(deliveries[i].ID).OrderAscByPath().All(&deliveries[i].Repositories)
		if err != nil {
			return nil, err
		}
	}
	return deliveries, nil
}

func (s *Store) SaveDeliveryPlan(ctx context.Context, plan api.Delivery) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var existing models.Delivery
		err := models.NewDeliveryQuerySet(ctx, db).AttemptIDEq(plan.AttemptID).One(&existing)
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err == nil && existing.Status != models.DeliveryStatusPlanned {
			return store.ErrStale
		}
		if err == nil {
			for _, statement := range []string{
				`DELETE FROM delivery_events WHERE delivery_id = ?`,
				`DELETE FROM delivery_repositories WHERE delivery_id = ?`,
				`DELETE FROM deliveries WHERE id = ?`,
			} {
				if _, err := tx.ExecContext(ctx, statement, existing.ID); err != nil {
					return err
				}
			}
		}
		attempts, err := models.NewExecutionAttemptQuerySet(ctx, db).IDEq(plan.AttemptID).Count()
		if err != nil {
			return err
		}
		if attempts == 0 {
			return store.ErrMissing
		}
		now := time.Now().UTC()
		delivery := plan.Delivery
		delivery.ID, delivery.Status, delivery.Version, delivery.CreatedAt, delivery.UpdatedAt, delivery.CompletedAt = 0, models.DeliveryStatusPlanned, 1, now, now, nil
		if err := delivery.Create(db.WithContext(ctx)); err != nil {
			return err
		}
		for _, repository := range plan.Repositories {
			repository.ID, repository.DeliveryID, repository.Status, repository.Version = 0, delivery.ID, models.DeliveryRepositoryStatusPending, 1
			repository.CreatedAt, repository.UpdatedAt, repository.CompletedAt = now, now, nil
			if repository.Metadata.Recovery == nil {
				repository.Metadata.Recovery = &models.DeliveryRecovery{Class: models.RecoveryClassNone}
			}
			if err := repository.Create(db.WithContext(ctx)); err != nil {
				return err
			}
		}
		return nil
	})
}

func activateDelivery(ctx context.Context, db *gorm.DB, attemptID int64) (found, completed bool, err error) {
	var delivery models.Delivery
	err = models.NewDeliveryQuerySet(ctx, db).AttemptIDEq(attemptID).One(&delivery)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if delivery.Status != models.DeliveryStatusPlanned {
		return true, delivery.Status == models.DeliveryStatusCompleted, nil
	}
	repositories, err := models.NewDeliveryRepositoryQuerySet(ctx, db).DeliveryIDEq(delivery.ID).Count()
	if err != nil {
		return true, false, err
	}
	now := time.Now().UTC()
	if delivery.Policy != models.DeliveryPolicyKeepIsolated && repositories > 0 {
		if err := setDeliveryStatus(ctx, db, delivery, models.DeliveryStatusPending, now); err != nil {
			return true, false, err
		}
		summary := "Execution accepted. Delivery policy: " + strings.ReplaceAll(strings.ToLower(string(delivery.Policy)), "_", " ") + "."
		return true, false, insertDeliveryEvent(ctx, db, delivery.ID, nil, models.DeliveryEventKindAccepted, models.ActorHuman, summary)
	}
	err = db.WithContext(ctx).Exec(`UPDATE delivery_repositories SET status = 'COMPLETED', completed_at = ?1, updated_at = ?1, version = version + 1
		WHERE delivery_id = ?2`, now, delivery.ID).Error
	if err != nil {
		return true, false, err
	}
	if err := setDeliveryStatus(ctx, db, delivery, models.DeliveryStatusCompleted, now); err != nil {
		return true, false, err
	}
	return true, true, insertDeliveryEvent(ctx, db, delivery.ID, nil, models.DeliveryEventKindAccepted, models.ActorHuman,
		"Execution accepted without publishing. Changes stay in the isolated workspaces.")
}

func setDeliveryStatus(ctx context.Context, db *gorm.DB, delivery models.Delivery, status models.DeliveryStatus, now time.Time) error {
	updates := map[string]any{"status": status, "version": gorm.Expr("version + 1"), "updated_at": now}
	if status == models.DeliveryStatusCompleted {
		updates["completed_at"] = now
	}
	result := db.WithContext(ctx).Model(&models.Delivery{}).Where("id = ? AND version = ?", delivery.ID, delivery.Version).Updates(updates)
	return singleUpdate(result.RowsAffected, result.Error)
}

func insertDeliveryEvent(ctx context.Context, db *gorm.DB, deliveryID int64, repositoryID *int64, kind models.DeliveryEventKind, actor models.Actor, summary string) error {
	if len(summary) > maxEventSummary {
		summary = strings.ToValidUTF8(summary[:maxEventSummary], "")
	}
	event := models.DeliveryEvent{DeliveryID: deliveryID, DeliveryRepositoryID: repositoryID, Kind: kind, Actor: actor, Summary: summary, CreatedAt: time.Now().UTC()}
	return event.Create(db.WithContext(ctx))
}

func (s *Store) ChangeRepository(ctx context.Context, change api.Change) (models.DeliveryRepository, error) {
	var changed models.DeliveryRepository
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var current models.DeliveryRepository
		if err := models.NewDeliveryRepositoryQuerySet(ctx, db).IDEq(change.ID).One(&current); err != nil {
			return missing(err)
		}
		var delivery models.Delivery
		if err := models.NewDeliveryQuerySet(ctx, db).IDEq(current.DeliveryID).One(&delivery); err != nil {
			return err
		}
		if delivery.Status == models.DeliveryStatusPlanned || current.Status != change.From {
			return store.ErrStale
		}
		if change.ExpectedVersion != nil && current.Version != *change.ExpectedVersion {
			return store.ErrStale
		}
		if change.From != change.To && !slices.Contains(repositoryTransitions[change.From], change.To) {
			return store.ErrStale
		}
		now := time.Now().UTC()
		next := current
		next.Status, next.Version, next.UpdatedAt = change.To, current.Version+1, now
		if change.Recovery != nil {
			next.Metadata.Recovery = change.Recovery
		}
		if change.To == models.DeliveryRepositoryStatusCompleted {
			next.CompletedAt = &now
		}
		columns := []string{"status", "version", "metadata", "completed_at", "updated_at"}
		result := db.WithContext(ctx).Model(&next).Where("version = ?", current.Version).Select(columns).Updates(&next)
		if err := singleUpdate(result.RowsAffected, result.Error); err != nil {
			return err
		}
		if change.Event != nil {
			if err := insertDeliveryEvent(ctx, db, delivery.ID, &next.ID, change.Event.Kind, change.Event.Actor, change.Event.Summary); err != nil {
				return err
			}
		}
		if err := settleDelivery(ctx, db, delivery.ID); err != nil {
			return err
		}
		changed = next
		return nil
	})
	return changed, err
}

func settleDelivery(ctx context.Context, db *gorm.DB, deliveryID int64) error {
	var repositories []models.DeliveryRepository
	if err := models.NewDeliveryRepositoryQuerySet(ctx, db).DeliveryIDEq(deliveryID).All(&repositories); err != nil {
		return err
	}
	var delivery models.Delivery
	if err := models.NewDeliveryQuerySet(ctx, db).IDEq(deliveryID).One(&delivery); err != nil {
		return err
	}
	derived := deriveDelivery(repositories)
	if derived == delivery.Status {
		return nil
	}
	if err := setDeliveryStatus(ctx, db, delivery, derived, time.Now().UTC()); err != nil {
		return err
	}
	if derived != models.DeliveryStatusCompleted {
		return nil
	}
	err := insertDeliveryEvent(ctx, db, deliveryID, nil, models.DeliveryEventKindCompleted, models.ActorRuntime, "The delivery policy is satisfied for every repository.")
	if err != nil {
		return err
	}
	var issue models.Issue
	err = db.WithContext(ctx).Raw(`SELECT i.* FROM issues i JOIN executions e ON e.issue_id = i.id
		JOIN execution_attempts a ON a.execution_id = e.id WHERE a.id = ?`, delivery.AttemptID).Scan(&issue).Error
	if err != nil || issue.Status != models.IssueStatusInReview {
		return err
	}
	return updateIssueLifecycle(ctx, db, issue.ID, models.IssueStatusInReview, models.IssueStatusDone, models.ActorRuntime, false, "")
}

func deriveDelivery(repositories []models.DeliveryRepository) models.DeliveryStatus {
	var completed, failed, blocked, pending int
	for _, repository := range repositories {
		switch repository.Status {
		case models.DeliveryRepositoryStatusCompleted:
			completed++
		case models.DeliveryRepositoryStatusFailed:
			failed++
		case models.DeliveryRepositoryStatusBlocked:
			blocked++
		case models.DeliveryRepositoryStatusPending:
			pending++
		case models.DeliveryRepositoryStatusRunning:
			return models.DeliveryStatusRunning
		}
	}
	switch {
	case completed == len(repositories):
		return models.DeliveryStatusCompleted
	case failed+blocked > 0 && completed > 0:
		return models.DeliveryStatusPartialSuccess
	case failed > 0:
		return models.DeliveryStatusFailed
	case blocked > 0:
		return models.DeliveryStatusBlocked
	case completed > 0 && pending > 0:
		return models.DeliveryStatusRunning
	default:
		return models.DeliveryStatusPending
	}
}

func (s *Store) StartOperation(ctx context.Context, repositoryID int64, kind models.DeliveryOperationKind, intent models.DeliveryOperationData) (api.Operation, error) {
	var operation api.Operation
	err := withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var repository models.DeliveryRepository
		if err := models.NewDeliveryRepositoryQuerySet(ctx, db).IDEq(repositoryID).One(&repository); err != nil {
			return missing(err)
		}
		now := time.Now().UTC()
		entry, resumed := repository.Metadata.Operations[kind]
		operation.Resumed = resumed
		if !resumed {
			entry = models.DeliveryOperationState{Status: models.DeliveryOperationStatusPending, Intent: intent, Attempts: 1, CreatedAt: now, UpdatedAt: now}
		}
		if resumed && entry.Status == models.DeliveryOperationStatusSucceeded {
			operation.DeliveryOperationState = entry
			return nil
		}
		if resumed {
			entry.Status, entry.Error, entry.Attempts, entry.UpdatedAt = models.DeliveryOperationStatusPending, "", entry.Attempts+1, now
		}
		operation.DeliveryOperationState = entry
		return writeOperation(ctx, db, repository, kind, entry, now)
	})
	return operation, err
}

func (s *Store) FinishOperation(ctx context.Context, repositoryID int64, kind models.DeliveryOperationKind, status models.DeliveryOperationStatus, result *models.DeliveryOperationData, failure string) error {
	if status != models.DeliveryOperationStatusSucceeded && status != models.DeliveryOperationStatusFailed {
		return store.ErrStale
	}
	if len(failure) > maxEventSummary {
		failure = strings.ToValidUTF8(failure[:maxEventSummary], "")
	}
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		var repository models.DeliveryRepository
		if err := models.NewDeliveryRepositoryQuerySet(ctx, db).IDEq(repositoryID).One(&repository); err != nil {
			return missing(err)
		}
		entry, started := repository.Metadata.Operations[kind]
		if !started {
			return store.ErrMissing
		}
		if entry.Status == status {
			return nil
		}
		if entry.Status != models.DeliveryOperationStatusPending {
			return store.ErrStale
		}
		now := time.Now().UTC()
		entry.Status, entry.Result, entry.Error, entry.UpdatedAt = status, result, failure, now
		return writeOperation(ctx, db, repository, kind, entry, now)
	})
}

func writeOperation(ctx context.Context, db *gorm.DB, repository models.DeliveryRepository, kind models.DeliveryOperationKind, entry models.DeliveryOperationState, now time.Time) error {
	operations := make(map[models.DeliveryOperationKind]models.DeliveryOperationState, len(repository.Metadata.Operations)+1)
	for stored, state := range repository.Metadata.Operations {
		operations[stored] = state
	}
	operations[kind] = entry
	version := repository.Version
	repository.Metadata.Operations, repository.UpdatedAt = operations, now
	result := db.WithContext(ctx).Model(&repository).Where("version = ?", version).Select([]string{"metadata", "updated_at"}).Updates(&repository)
	return singleUpdate(result.RowsAffected, result.Error)
}

func (s *Store) PendingOperations(ctx context.Context) ([]api.PendingOperation, error) {
	pending := []api.PendingOperation{}
	err := s.orm.WithContext(ctx).Raw(`SELECT r.delivery_id AS delivery_id, r.id AS delivery_repository_id, o.key AS kind
		FROM delivery_repositories r, json_each(r.metadata, '$.operations') o
		WHERE json_extract(o.value, '$.status') = 'PENDING'
		ORDER BY json_extract(o.value, '$.created_at'), r.id, o.key`).Scan(&pending).Error
	return pending, err
}

func (s *Store) DeliveryEvents(ctx context.Context, deliveryID int64, limit int) ([]api.Event, error) {
	events := []api.Event{}
	err := s.orm.WithContext(ctx).Raw(`SELECT * FROM (
		SELECT e.*, coalesce(r.path, '') AS repository_path FROM delivery_events e
		LEFT JOIN delivery_repositories r ON r.id = e.delivery_repository_id
		WHERE e.delivery_id = ? ORDER BY e.id DESC LIMIT ?) ORDER BY id`, deliveryID, limit).Scan(&events).Error
	return events, err
}
