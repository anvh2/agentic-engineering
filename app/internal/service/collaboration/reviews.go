package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// SubmitReview records the verdict of the objective's reviewer and delivers it
// to the assignee as a message, atomically. Only a live turn of the reviewer
// may call it, and only while submitted work exists. A verdict is never
// acceptance: that stays with the Director.
func (s *Service) SubmitReview(ctx context.Context, p runtimeapi.Principal, in collaborationapi.SubmitReviewInput) (collaborationapi.Review, error) {
	// Agents and older callers wrote lower case; the canonical form is UPPER_SNAKE_CASE (DB-20).
	in.Verdict = collmodel.Verdict(strings.ToUpper(strings.TrimSpace(string(in.Verdict))))
	if in.Verdict != collmodel.VerdictApproved && in.Verdict != collmodel.VerdictChangesRequested {
		return collaborationapi.Review{}, erp.Invalidf("verdict must be %q or %q", collmodel.VerdictApproved, collmodel.VerdictChangesRequested)
	}
	if err := validateBody(in.Summary, collaborationapi.MaxSummaryBytes, "review summary"); err != nil {
		return collaborationapi.Review{}, err
	}
	if err := validateBody(in.Verification, collaborationapi.MaxSummaryBytes, "review verification"); err != nil {
		return collaborationapi.Review{}, err
	}
	if p.Duty != runtimemodel.DutyReviewer {
		return collaborationapi.Review{}, erp.Forbidden
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return collaborationapi.Review{}, s.translate(ctx, "encode review replay key", err)
	}
	// A turn can submit distinct verdicts. An exact replay uses the original
	// primary key and does not create another review or notification.
	review := collaborationapi.Review{
		ID:           "rev_" + ident.SHA256(p.TurnID+"\x00"+string(payload)),
		ObjectiveID:  p.ObjectiveID,
		Reviewer:     p.Username,
		TurnID:       p.TurnID,
		Verdict:      in.Verdict,
		Summary:      in.Summary,
		Verification: in.Verification,
	}
	var created bool
	err = s.tx(ctx, func(tx store.Tx) error {
		if err := s.live.RequireLiveTurn(ctx, tx, p); err != nil {
			return err
		}
		prior, err := tx.FindReview(ctx, review.ID)
		if err == nil {
			review = prior
			return nil
		}
		if !errors.Is(err, store.ErrMissing) {
			return err
		}
		submitted, err := tx.HasHandoff(ctx, p.ObjectiveID)
		if err != nil {
			return err
		}
		if !submitted {
			return erp.Conflictf("no submitted work to review")
		}
		assignee, err := tx.FindAssignee(ctx, p.ObjectiveID)
		if errors.Is(err, store.ErrMissing) {
			return erp.Conflictf("objective has no assignee")
		}
		if err != nil {
			return err
		}
		now := s.now()
		review.CreatedAt = now.Format(time.RFC3339Nano)
		body := collaborationapi.ReviewNotice(in.Verdict, in.Summary, in.Verification)
		messageID, err := ident.New("msg")
		if err != nil {
			return err
		}
		message := store.MessageInsert{
			Message: collaborationapi.Message{
				ID:          messageID,
				ObjectiveID: p.ObjectiveID,
				From:        p.Username,
				To:          assignee,
				Body:        body,
				CreatedAt:   now,
			},
			TurnID: &p.TurnID,
			Digest: ident.SHA256(assignee + "\x00" + body),
			Key:    collmodel.ReviewKeyPrefix + review.ID,
			Review: &review,
		}
		_, err = tx.InsertMessage(ctx, message)
		created = err == nil
		return err
	})
	if err != nil {
		return collaborationapi.Review{}, s.translate(ctx, "submit review", err)
	}
	if created {
		s.notifyMessage(p.ObjectiveID)
	}
	return review, nil
}

// ListReviews is a trusted desktop read in submission order.
func (s *Service) ListReviews(ctx context.Context, objectiveID string) ([]collaborationapi.Review, error) {
	out, err := s.store.ListReviews(ctx, objectiveID)
	return out, s.translate(ctx, "list reviews", err)
}
