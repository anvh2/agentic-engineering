package sqlite

import (
	"context"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// A review is a REVIEW message: its structured evidence sits beside the notice
// body the assignee reads, and its identifier is the suffix of the idempotency
// key the notice was written with.
const (
	reviewKeyPrefix = "review-"
	reviewColumns   = `substr(m.idempotency_key, 8), m.generation, m.from_username, coalesce(m.from_turn_id, ''), m.verdict, m.summary, m.verification, m.created_at`
)

func scanReview(row interface{ Scan(...any) error }) (coordination.Review, error) {
	var r coordination.Review
	err := row.Scan(&r.ID, &r.ObjectiveID, &r.Reviewer, &r.TurnID, &r.Verdict, &r.Summary, &r.Verification, &r.CreatedAt)
	return r, err
}

func (s *Coordination) FindReview(ctx context.Context, id string) (coordination.Review, error) {
	r, err := scanReview(s.queries.QueryRowContext(ctx, `SELECT `+reviewColumns+` FROM messages m
        WHERE m.kind = 'REVIEW' AND m.idempotency_key = ?`, reviewKeyPrefix+id))
	return r, missing(err)
}

func (s *Coordination) HasHandoff(ctx context.Context, objectiveID string) (bool, error) {
	var found bool
	err := s.queries.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM messages WHERE generation = ? AND kind = 'HANDOFF')`, objectiveID).Scan(&found)
	return found, err
}

func (s *Coordination) FindAssignee(ctx context.Context, objectiveID string) (string, error) {
	var username string
	err := s.queries.QueryRowContext(ctx, `SELECT username FROM execution_participants WHERE generation = ? AND duty = 'ASSIGNEE'`, objectiveID).Scan(&username)
	return username, missing(err)
}

func (s *Coordination) ListReviews(ctx context.Context, objectiveID string) (_ []coordination.Review, err error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT `+reviewColumns+` FROM messages m
        WHERE m.generation = ? AND m.kind = 'REVIEW' ORDER BY m.seq`, objectiveID)
	if err != nil {
		return nil, err
	}
	defer func() { err = finishRows(rows, "close review rows", err) }()
	out := []coordination.Review{}
	for rows.Next() {
		r, err := scanReview(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Coordination) CountReviewers(ctx context.Context, objectiveID string) (int, error) {
	var count int
	err := s.queries.QueryRowContext(ctx, `SELECT COUNT(*) FROM execution_participants WHERE generation = ? AND duty = 'REVIEWER'`,
		objectiveID).Scan(&count)
	return count, err
}

func (s *Coordination) FindLatestVerdict(ctx context.Context, objectiveID string) (coordination.Verdict, error) {
	var verdict coordination.Verdict
	err := s.queries.QueryRowContext(ctx, `SELECT verdict FROM messages WHERE generation = ? AND kind = 'REVIEW' ORDER BY seq DESC LIMIT 1`,
		objectiveID).Scan(&verdict)
	return verdict, missing(err)
}
