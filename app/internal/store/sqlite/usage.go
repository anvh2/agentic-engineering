package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"gorm.io/gorm/clause"

	api "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *Store) SaveUsage(ctx context.Context, usage models.Usage) error {
	usage.ID = 0
	return usage.Create(s.orm.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}))
}

// LastSessionCost returns the cumulative cost last recorded for the native
// session sessionID in the conversation.
func (s *Store) LastSessionCost(ctx context.Context, conversationID int64, sessionID string) (int64, error) {
	var cost int64
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(u.metadata, '$.cumulative.cost_micro_usd') FROM usage u
		JOIN messages m ON m.id = u.message_id
		WHERE m.conversation_id = ? AND json_extract(u.metadata, '$.session_id') = ?
		AND json_extract(u.metadata, '$.cumulative.cost_micro_usd') IS NOT NULL
		ORDER BY m.id DESC LIMIT 1`, conversationID, sessionID).Scan(&cost)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, store.ErrMissing
	}
	return cost, err
}

// SessionUsage lists what earlier turns of the same native session reported.
// A session that went on in a later execution has one row in each, and the
// harness's running totals cover them all.
func (s *Store) SessionUsage(ctx context.Context, turnID int64, harness models.Harness, model string) ([]models.Usage, error) {
	var usage []models.Usage
	err := s.orm.WithContext(ctx).Raw(`SELECT r.* FROM usage r JOIN execution_turns t ON t.id = r.turn_id
		WHERE t.session_id IN (SELECT se.id FROM execution_sessions se JOIN execution_sessions own
			ON se.id = own.id OR (own.native_session_id <> '' AND se.native_session_id = own.native_session_id)
			WHERE own.id = (SELECT session_id FROM execution_turns WHERE id = ?1)) AND t.id < ?1
		AND r.harness = ?2 AND r.model = ?3 ORDER BY t.id`, turnID, harness, model).Scan(&usage).Error
	return usage, err
}

func (s *Store) ExecutionSpend(ctx context.Context, executionID int64) (api.SpendTotals, error) {
	var totals api.SpendTotals
	err := s.db.QueryRowContext(ctx, `SELECT coalesce(sum(u.cost_micro_usd), 0),
		count(u.cost_micro_usd), count(CASE WHEN u.cost_micro_usd IS NULL THEN 1 END)
		FROM usage u JOIN execution_turns t ON t.id = u.turn_id JOIN execution_attempts a ON a.id = t.attempt_id
		WHERE a.execution_id = ?`, executionID).Scan(&totals.CostMicroUSD, &totals.ReportedRecords, &totals.UnreportedRecords)
	if err != nil {
		return totals, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT count(*),
		count(CASE WHEN t.status <> 'RUNNING' AND (NOT EXISTS (SELECT 1 FROM usage r WHERE r.turn_id = t.id)
			OR EXISTS (SELECT 1 FROM usage r WHERE r.turn_id = t.id AND r.coverage = 'PARTIAL')) THEN 1 END)
		FROM execution_turns t JOIN execution_attempts a ON a.id = t.attempt_id WHERE a.execution_id = ?`, executionID).
		Scan(&totals.TurnsCounted, &totals.TurnsWithoutUsage)
	return totals, err
}
