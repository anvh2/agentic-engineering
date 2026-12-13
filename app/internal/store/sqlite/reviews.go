package sqlite

import (
	"context"
	"strings"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// A review is the REVIEW message the assignee reads: its verdict, summary and
// verification are columns of the message, and the review's id is the part of
// the message's idempotency key after the prefix.

const reviewColumns = `generation, idempotency_key, from_username, from_turn_id, verdict, summary, verification, created_at`

// scanReview reads a review from the columns of reviewColumns.
func scanReview(scan func(...any) error) (collmodel.Review, error) {
	var review collmodel.Review
	var key string
	var turn *string
	err := scan(&review.ObjectiveID, &key, &review.Reviewer, &turn, &review.Verdict, &review.Summary, &review.Verification, &review.CreatedAt)
	review.ID = strings.TrimPrefix(key, collmodel.ReviewKeyPrefix)
	if turn != nil {
		review.TurnID = *turn
	}
	return review, err
}

func (s *Store) FindReview(ctx context.Context, id string) (collmodel.Review, error) {
	review, err := scanReview(s.queries.QueryRowContext(ctx, `SELECT `+reviewColumns+` FROM messages
		WHERE type = 'REVIEW' AND idempotency_key = ?`, collmodel.ReviewKeyPrefix+id).Scan)
	return review, missing(err)
}

func (s *Store) HasHandoff(ctx context.Context, objectiveID string) (bool, error) {
	var found int
	err := s.queries.QueryRowContext(ctx, `SELECT count(*) FROM messages WHERE generation = ? AND type = 'HANDOFF'`, objectiveID).Scan(&found)
	return found > 0, err
}

func (s *Store) FindAssignee(ctx context.Context, objectiveID string) (string, error) {
	var row runtimemodel.ParticipantRow
	err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyAssignee).One(&row)
	return row.Username, missing(err)
}

func (s *Store) ListReviews(ctx context.Context, objectiveID string) ([]collmodel.Review, error) {
	rows, err := s.queries.QueryContext(ctx, `SELECT `+reviewColumns+` FROM messages
		WHERE generation = ? AND type = 'REVIEW' ORDER BY seq`, objectiveID)
	if err != nil {
		return nil, err
	}
	reviews := []collmodel.Review{}
	for rows.Next() {
		review, err := scanReview(rows.Scan)
		if err != nil {
			return nil, finishRows(rows, "close reviews", err)
		}
		reviews = append(reviews, review)
	}
	return reviews, finishRows(rows, "close reviews", rows.Err())
}

func (s *Store) CountReviewers(ctx context.Context, objectiveID string) (int, error) {
	count, err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyReviewer).Count()
	return int(count), err
}

func (s *Store) FindLatestVerdict(ctx context.Context, objectiveID string) (collmodel.Verdict, error) {
	var verdict string
	err := s.queries.QueryRowContext(ctx, `SELECT verdict FROM messages
		WHERE generation = ? AND type = 'REVIEW' ORDER BY seq DESC LIMIT 1`, objectiveID).Scan(&verdict)
	return collmodel.Verdict(verdict), missing(err)
}
