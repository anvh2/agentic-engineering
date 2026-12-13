package sqlite

import (
	"context"
	"fmt"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// A review's structured evidence has its own row; its notice is the REVIEW
// message the assignee reads.

// insertReview records the evidence of the review whose notice is the message
// at seq. The reviewer is the participant that sent the notice.
func (s *Store) insertReview(ctx context.Context, review collmodel.Review, turnID *string, seq int64) error {
	if turnID == nil {
		return fmt.Errorf("%w: a review needs the turn that recorded it", store.ErrMissing)
	}
	var reviewer runtimemodel.ParticipantRow
	err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(review.ObjectiveID).
		UsernameEq(review.Reviewer).One(&reviewer)
	if err != nil {
		return missing(err)
	}
	row := collmodel.ReviewRow{
		ID:            review.ID,
		Generation:    review.ObjectiveID,
		ParticipantID: reviewer.ID,
		TurnID:        *turnID,
		MessageSeq:    seq,
		Verdict:       string(review.Verdict),
		Summary:       review.Summary,
		Verification:  review.Verification,
		CreatedAt:     review.CreatedAt,
	}
	return row.Create(s.orm.WithContext(ctx))
}

// reviewOf joins the row with the username of the participant that wrote it.
func reviewOf(row collmodel.ReviewRow, reviewer string) collmodel.Review {
	return collmodel.Review{
		ID:           row.ID,
		ObjectiveID:  row.Generation,
		Reviewer:     reviewer,
		TurnID:       row.TurnID,
		Verdict:      collmodel.Verdict(row.Verdict),
		Summary:      row.Summary,
		Verification: row.Verification,
		CreatedAt:    row.CreatedAt,
	}
}

func (s *Store) FindReview(ctx context.Context, id string) (collmodel.Review, error) {
	var row collmodel.ReviewRow
	if err := collmodel.NewReviewRowQuerySet(ctx, s.orm).IDEq(id).One(&row); err != nil {
		return collmodel.Review{}, missing(err)
	}
	return s.withReviewer(ctx, row)
}

// withReviewer names the participant of a review row.
func (s *Store) withReviewer(ctx context.Context, row collmodel.ReviewRow) (collmodel.Review, error) {
	var reviewer runtimemodel.ParticipantRow
	if err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).IDEq(row.ParticipantID).One(&reviewer); err != nil {
		return collmodel.Review{}, err
	}
	return reviewOf(row, reviewer.Username), nil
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
	var rows []collmodel.ReviewRow
	if err := collmodel.NewReviewRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).OrderAscByMessageSeq().All(&rows); err != nil {
		return nil, err
	}
	reviews := make([]collmodel.Review, 0, len(rows))
	for _, row := range rows {
		review, err := s.withReviewer(ctx, row)
		if err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	return reviews, nil
}

func (s *Store) CountReviewers(ctx context.Context, objectiveID string) (int, error) {
	count, err := runtimemodel.NewParticipantRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).
		DutyEq(runtimemodel.DutyReviewer).Count()
	return int(count), err
}

func (s *Store) FindLatestVerdict(ctx context.Context, objectiveID string) (collmodel.Verdict, error) {
	var row collmodel.ReviewRow
	err := collmodel.NewReviewRowQuerySet(ctx, s.orm).GenerationEq(objectiveID).OrderDescByMessageSeq().One(&row)
	if err != nil {
		return "", missing(err)
	}
	return collmodel.Verdict(row.Verdict), nil
}
