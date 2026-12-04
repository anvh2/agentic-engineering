package sqlite

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
)

// PendingWakeParticipants returns eligible, initialized participants with
// messages newer than their last wake notification. The durable budget and
// notification cursor are authoritatively checked in BeginTurn.
func (s *Coordination) PendingWakeParticipants(ctx context.Context, limit int) ([]coordination.ParticipantRecord, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT p.id, p.objective_id, p.username, p.agent, p.role, p.workdir
		FROM participants p
		JOIN objectives o ON o.id = p.objective_id
		WHERE o.status = 'ACTIVE' AND o.wakes_used < o.wake_budget
		AND EXISTS (SELECT 1 FROM sessions se
			WHERE se.participant_id = p.id AND se.state = 'ACTIVE'
			  AND se.native_session_id <> '')
		AND EXISTS (SELECT 1 FROM messages m
			WHERE m.objective_id = p.objective_id AND m.seq > p.notified_seq
			  AND m.from_username <> p.username
			  AND (m.to_username = '' OR m.to_username = p.username))
		ORDER BY p.created_at, p.id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	out := []coordination.ParticipantRecord{}
	for rows.Next() {
		var p coordination.ParticipantRecord
		if err := rows.Scan(&p.ID, &p.ObjectiveID, &p.Username, &p.Agent, &p.Role, &p.Workdir); err != nil {
			return nil, finishRows(rows, "close wake participant rows", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, finishRows(rows, "close wake participant rows", err)
	}
	if err := finishRows(rows, "close wake participant rows", nil); err != nil {
		return nil, err
	}
	return out, nil
}
