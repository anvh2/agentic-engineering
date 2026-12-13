package sqlite

import (
	"context"
	"strings"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

// A review is the REVIEW message the assignee reads: its verdict, summary and
// verification are columns of the message, and the review's id is the part of
// the message's idempotency key after the prefix.

// reviewOf converts the stored REVIEW message.
func reviewOf(row collmodel.Message) collaborationapi.Review {
	review := collaborationapi.Review{Reviewer: row.FromUsername, CreatedAt: row.CreatedAt}
	if row.Generation != nil {
		review.ObjectiveID = *row.Generation
	}
	if row.IdempotencyKey != nil {
		review.ID = strings.TrimPrefix(*row.IdempotencyKey, collmodel.ReviewKeyPrefix)
	}
	if row.FromTurnID != nil {
		review.TurnID = *row.FromTurnID
	}
	if row.Verdict != nil {
		review.Verdict = collmodel.Verdict(*row.Verdict)
	}
	if row.Summary != nil {
		review.Summary = *row.Summary
	}
	if row.Verification != nil {
		review.Verification = *row.Verification
	}
	return review
}

func (s *Store) FindReview(ctx context.Context, id string) (collaborationapi.Review, error) {
	var row collmodel.Message
	err := collmodel.NewMessageQuerySet(ctx, s.orm).TypeEq(string(collmodel.MessageReview)).
		IdempotencyKeyEq(collmodel.ReviewKeyPrefix + id).One(&row)
	if err != nil {
		return collaborationapi.Review{}, missing(err)
	}
	return reviewOf(row), nil
}

func (s *Store) HasHandoff(ctx context.Context, objectiveID string) (bool, error) {
	found, err := collmodel.NewMessageQuerySet(ctx, s.orm).GenerationEq(objectiveID).TypeEq(string(collmodel.MessageHandoff)).Count()
	return found > 0, err
}

func (s *Store) FindAssignee(ctx context.Context, objectiveID string) (string, error) {
	var row runtimemodel.Participant
	err := runtimemodel.NewParticipantQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyAssignee).One(&row)
	return row.Username, missing(err)
}

func (s *Store) ListReviews(ctx context.Context, objectiveID string) ([]collaborationapi.Review, error) {
	var rows []collmodel.Message
	err := collmodel.NewMessageQuerySet(ctx, s.orm).GenerationEq(objectiveID).TypeEq(string(collmodel.MessageReview)).
		OrderAscBySeq().All(&rows)
	if err != nil {
		return nil, err
	}
	reviews := make([]collaborationapi.Review, 0, len(rows))
	for _, row := range rows {
		reviews = append(reviews, reviewOf(row))
	}
	return reviews, nil
}

func (s *Store) CountReviewers(ctx context.Context, objectiveID string) (int, error) {
	count, err := runtimemodel.NewParticipantQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyReviewer).Count()
	return int(count), err
}

func (s *Store) FindLatestVerdict(ctx context.Context, objectiveID string) (collmodel.Verdict, error) {
	var row collmodel.Message
	err := collmodel.NewMessageQuerySet(ctx, s.orm).GenerationEq(objectiveID).TypeEq(string(collmodel.MessageReview)).
		OrderDescBySeq().One(&row)
	if err != nil {
		return "", missing(err)
	}
	return reviewOf(row).Verdict, nil
}
