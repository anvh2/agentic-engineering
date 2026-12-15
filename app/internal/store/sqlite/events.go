package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"reflect"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Store) WriteExecutionEvents(ctx context.Context, events []models.ExecutionEvent) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		for _, event := range events {
			if event.Payload == nil {
				event.Payload = []models.ExecutionObservation{}
			}
			var stored models.ExecutionEvent
			err := models.NewExecutionEventQuerySet(ctx, db).TurnIDEq(event.TurnID).SequenceEq(event.Sequence).One(&stored)
			if err == nil {
				if stored.Kind != event.Kind || !reflect.DeepEqual(stored.Payload, event.Payload) {
					return store.ErrStale
				}
				continue
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			count, err := models.NewExecutionTurnQuerySet(ctx, db).IDEq(event.TurnID).Count()
			if err != nil {
				return err
			}
			if count == 0 {
				return store.ErrMissing
			}
			event.ID = 0
			if err := event.Create(db.WithContext(ctx)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) RecentExecutionEvents(ctx context.Context, executionID int64, limit int) ([]models.ExecutionEvent, error) {
	var events []models.ExecutionEvent
	err := s.orm.WithContext(ctx).Raw(`SELECT * FROM (
		SELECT ev.* FROM execution_events ev JOIN execution_turns t ON t.id = ev.turn_id
		JOIN execution_attempts a ON a.id = t.attempt_id WHERE a.execution_id = ? AND ev.payload <> '[]' ORDER BY ev.id DESC LIMIT ?
	) ORDER BY id`, executionID, limit).Scan(&events).Error
	return events, err
}
