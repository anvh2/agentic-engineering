package sqlite

import (
	"context"
	"strings"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

func (s *Coordination) FindReview(ctx context.Context, id string) (coordination.Review, error) {
	var r coordination.Review
	err := s.queries.QueryRowContext(ctx, `SELECT r.id, r.objective_id, p.username, r.turn_id, r.verdict, r.summary, r.verification, r.created_at
        FROM reviews r JOIN participants p ON p.id = r.participant_id WHERE r.id = ?`, id).
		Scan(&r.ID, &r.ObjectiveID, &r.Reviewer, &r.TurnID, &r.Verdict, &r.Summary, &r.Verification, &r.CreatedAt)
	return r, missing(err)
}

func (s *Coordination) HasHandoff(ctx context.Context, objectiveID string) (bool, error) {
	var found bool
	err := s.queries.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages WHERE objective_id = ? AND idempotency_key LIKE ? ESCAPE '\')`,
		objectiveID, strings.ReplaceAll(coordination.HandoffKeyPrefix, "_", `\_`)+"%").Scan(&found)
	return found, err
}

func (s *Coordination) FindAssignee(ctx context.Context, objectiveID string) (string, error) {
	var username string
	err := s.queries.QueryRowContext(ctx, `SELECT username FROM participants WHERE objective_id = ? AND duty = 'ASSIGNEE'`, objectiveID).Scan(&username)
	return username, missing(err)
}

func (s *Coordination) InsertReview(ctx context.Context, participantID string, r coordination.Review) error {
	_, err := s.queries.ExecContext(ctx, `INSERT INTO reviews(id, objective_id, participant_id, turn_id, verdict, summary, verification, created_at)
        VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, r.ObjectiveID, participantID, r.TurnID, r.Verdict, r.Summary, r.Verification, r.CreatedAt)
	return err
}

func (s *Coordination) ListReviews(ctx context.Context, objectiveID string) (_ []coordination.Review, err error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT r.id, r.objective_id, p.username, r.turn_id, r.verdict, r.summary, r.verification, r.created_at
        FROM reviews r JOIN participants p ON p.id = r.participant_id
        WHERE r.objective_id = ? ORDER BY r.rowid`, objectiveID)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close review rows", err) }()
	out := []coordination.Review{}
	for rows.Next() {
		var r coordination.Review
		if err := rows.Scan(&r.ID, &r.ObjectiveID, &r.Reviewer, &r.TurnID, &r.Verdict, &r.Summary, &r.Verification, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Coordination) CountReviewers(ctx context.Context, objectiveID string) (int, error) {
	var count int
	err := s.queries.QueryRowContext(ctx, `SELECT COUNT(*) FROM participants WHERE objective_id = ? AND duty = 'REVIEWER'`,
		objectiveID).Scan(&count)
	return count, err
}

func (s *Coordination) FindLatestVerdict(ctx context.Context, objectiveID string) (coordination.Verdict, error) {
	var verdict coordination.Verdict
	err := s.queries.QueryRowContext(ctx, `SELECT verdict FROM reviews WHERE objective_id = ? ORDER BY rowid DESC LIMIT 1`,
		objectiveID).Scan(&verdict)
	return verdict, missing(err)
}
