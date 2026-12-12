package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// SubmitReviewInput is what a reviewer may choose.
type SubmitReviewInput struct {
	Verdict      collmodel.Verdict
	Summary      string
	Verification string // what the reviewer checked and the observed results
}

// SubmitReview records the verdict of the objective's reviewer and delivers it
// to the assignee as a message, atomically. Only a live turn of the reviewer
// may call it, and only while submitted work exists. A verdict is never
// acceptance: that stays with the Director.
func (s *Service) SubmitReview(ctx context.Context, p coordination.Principal, in SubmitReviewInput) (collmodel.Review, error) {
	// Agents and older callers wrote lower case; the canonical form is UPPER_SNAKE_CASE (DB-20).
	in.Verdict = collmodel.Verdict(strings.ToUpper(strings.TrimSpace(string(in.Verdict))))
	if in.Verdict != collmodel.VerdictApproved && in.Verdict != collmodel.VerdictChangesRequested {
		return collmodel.Review{}, erp.Invalidf("verdict must be %q or %q", collmodel.VerdictApproved, collmodel.VerdictChangesRequested)
	}
	if err := validateBody(in.Summary, MaxSummaryBytes, "review summary"); err != nil {
		return collmodel.Review{}, err
	}
	if err := validateBody(in.Verification, MaxSummaryBytes, "review verification"); err != nil {
		return collmodel.Review{}, err
	}
	if p.Duty != coordination.DutyReviewer {
		return collmodel.Review{}, erp.Forbidden
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return collmodel.Review{}, s.translate(ctx, "encode review replay key", err)
	}
	// A turn can submit distinct verdicts. An exact replay uses the original
	// primary key and does not create another review or notification.
	review := collmodel.Review{
		ID:           "rev_" + ident.SHA256(p.TurnID+"\x00"+string(payload)),
		ObjectiveID:  p.ObjectiveID,
		Reviewer:     p.Username,
		TurnID:       p.TurnID,
		Verdict:      in.Verdict,
		Summary:      in.Summary,
		Verification: in.Verification,
	}
	var created bool
	err = s.tx(ctx, func(tx store.Coordination) error {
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
		body := ReviewNotice(in.Verdict, in.Summary, in.Verification)
		messageID, err := ident.New("msg")
		if err != nil {
			return err
		}
		message := collmodel.MessageInsert{
			Message: collmodel.Message{
				ID:          messageID,
				ObjectiveID: p.ObjectiveID,
				From:        p.Username,
				To:          assignee,
				Body:        body,
				CreatedAt:   now,
			},
			TurnID: &p.TurnID,
			Digest: ident.SHA256(assignee + "\x00" + body),
			Key:    "review-" + review.ID,
			Review: &review,
		}
		_, err = tx.InsertMessage(ctx, message)
		created = err == nil
		return err
	})
	if err != nil {
		return collmodel.Review{}, s.translate(ctx, "submit review", err)
	}
	if created {
		s.notifyMessage(p.ObjectiveID)
	}
	return review, nil
}

// ReviewNotice is the message body submit_review sends the assignee.
func ReviewNotice(verdict collmodel.Verdict, summary, verification string) string {
	return fmt.Sprintf("Review verdict: %s\n\nFindings:\n%s\n\nVerification:\n%s", verdict, summary, verification)
}

// ListReviews is a trusted desktop read in submission order.
func (s *Service) ListReviews(ctx context.Context, objectiveID string) ([]collmodel.Review, error) {
	out, err := s.store.ListReviews(ctx, objectiveID)
	return out, s.translate(ctx, "list reviews", err)
}

// RequireReviewApproval enforces independent approval before acceptance.
func RequireReviewApproval(ctx context.Context, tx store.Coordination, objectiveID string) error {
	reviewers, err := tx.CountReviewers(ctx, objectiveID)
	if err != nil {
		return err
	}
	if reviewers == 0 {
		return nil
	}
	verdict, err := tx.FindLatestVerdict(ctx, objectiveID)
	if errors.Is(err, store.ErrMissing) {
		return erp.Conflictf("independent review is missing")
	}
	if err != nil {
		return err
	}
	if verdict != collmodel.VerdictApproved {
		return erp.Conflictf("independent review requested changes")
	}
	return nil
}
