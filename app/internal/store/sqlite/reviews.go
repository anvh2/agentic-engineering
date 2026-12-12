package sqlite

import (
	"context"
	"strings"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// A review is a REVIEW message: its structured evidence sits beside the notice
// body the assignee reads, and its identifier is the suffix of the idempotency
// key the notice was written with.
const reviewKeyPrefix = "review-"

func reviewOf(row collmodel.MessageRow) collmodel.Review {
	review := collmodel.Review{
		ID:           strings.TrimPrefix(row.IdempotencyKey, reviewKeyPrefix),
		Reviewer:     row.FromUsername,
		Summary:      row.Summary,
		Verification: row.Verification,
		CreatedAt:    row.CreatedAt,
	}
	if row.Generation != nil {
		review.ObjectiveID = *row.Generation
	}
	if row.FromTurnID != nil {
		review.TurnID = *row.FromTurnID
	}
	if row.Verdict != nil {
		review.Verdict = collmodel.Verdict(*row.Verdict)
	}
	return review
}

func (s *Store) FindReview(ctx context.Context, id string) (collmodel.Review, error) {
	var row collmodel.MessageRow
	err := collmodel.NewMessageRowQuerySet(ctx, s.orm).KindEq(collmodel.MessageReview).
		IdempotencyKeyEq(reviewKeyPrefix + id).One(&row)
	if err != nil {
		return collmodel.Review{}, missing(err)
	}
	return reviewOf(row), nil
}

func (s *Store) HasHandoff(ctx context.Context, objectiveID string) (bool, error) {
	found, err := collmodel.NewMessageRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		KindEq(collmodel.MessageHandoff).Count()
	return found > 0, err
}

func (s *Store) FindAssignee(ctx context.Context, objectiveID string) (string, error) {
	var row runtimemodel.ParticipantRow
	err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyAssignee).One(&row)
	return row.Username, missing(err)
}

func (s *Store) ListReviews(ctx context.Context, objectiveID string) ([]collmodel.Review, error) {
	var rows []collmodel.MessageRow
	err := collmodel.NewMessageRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).KindEq(collmodel.MessageReview).
		OrderAscBySeq().All(&rows)
	if err != nil {
		return nil, err
	}
	reviews := make([]collmodel.Review, 0, len(rows))
	for _, row := range rows {
		reviews = append(reviews, reviewOf(row))
	}
	return reviews, nil
}

func (s *Store) CountReviewers(ctx context.Context, objectiveID string) (int, error) {
	count, err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyReviewer).Count()
	return int(count), err
}

func (s *Store) FindLatestVerdict(ctx context.Context, objectiveID string) (collmodel.Verdict, error) {
	var row collmodel.MessageRow
	err := collmodel.NewMessageRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).KindEq(collmodel.MessageReview).
		OrderDescBySeq().One(&row)
	if err != nil {
		return "", missing(err)
	}
	return reviewOf(row).Verdict, nil
}
