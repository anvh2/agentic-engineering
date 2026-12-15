package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var participantColumns = []string{"agent_id", "harness", "duty", "workdir", "metadata", "updated_at"}

func (s *Store) Participant(ctx context.Context, id int64) (models.ExecutionParticipant, error) {
	var participant models.ExecutionParticipant
	err := models.NewExecutionParticipantQuerySet(ctx, s.orm).IDEq(id).One(&participant)
	return participant, missing(err)
}

func (s *Store) Participants(ctx context.Context, executionID int64) ([]models.ExecutionParticipant, error) {
	var participants []models.ExecutionParticipant
	err := models.NewExecutionParticipantQuerySet(ctx, s.orm).ExecutionIDEq(executionID).OrderAscByUsername().All(&participants)
	return participants, err
}

func (s *Store) SaveParticipants(ctx context.Context, participants []models.ExecutionParticipant) error {
	return withTransaction(ctx, s.db, func(tx *sql.Tx) error {
		db := bind(tx)
		now := time.Now().UTC()
		for _, participant := range participants {
			count, err := models.NewAgentQuerySet(ctx, db).IDEq(participant.AgentID).Count()
			if err != nil {
				return err
			}
			if count == 0 {
				return store.ErrMissing
			}
			var stored models.ExecutionParticipant
			err = models.NewExecutionParticipantQuerySet(ctx, db).ExecutionIDEq(participant.ExecutionID).UsernameEq(participant.Username).One(&stored)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				participant.ID, participant.CreatedAt, participant.UpdatedAt = 0, now, now
				if err := participant.Create(db.WithContext(ctx)); err != nil {
					return err
				}
				continue
			}
			if err != nil {
				return err
			}
			participant.ID, participant.UpdatedAt = stored.ID, now
			if err := db.WithContext(ctx).Model(&participant).Select(participantColumns).Updates(&participant).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) AdvanceReadCursor(ctx context.Context, participantID, messageID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE execution_participants SET read_message_id = MAX(read_message_id, ?1), updated_at = ?2
		WHERE id = ?3 AND read_message_id < ?1`, messageID, time.Now().UTC(), participantID)
	return err
}
