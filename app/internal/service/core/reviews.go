package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// SubmitReviewInput is what a reviewer may choose.
type SubmitReviewInput struct {
	Verdict      Verdict
	Summary      string
	Verification string // what the reviewer checked and the observed results
}

// SubmitReview records the verdict of the objective's reviewer and delivers it
// to the assignee as a message, atomically. Only a live turn of the reviewer
// may call it, and only while submitted work exists. A verdict is never
// acceptance: that stays with the Director.
func (s *Service) SubmitReview(ctx context.Context, p Principal, in SubmitReviewInput) (Review, error) {
	// Agents and older callers wrote lower case; the canonical form is UPPER_SNAKE_CASE (DB-20).
	in.Verdict = Verdict(strings.ToUpper(strings.TrimSpace(string(in.Verdict))))
	if in.Verdict != VerdictApproved && in.Verdict != VerdictChangesRequested {
		return Review{}, invalid("verdict must be %q or %q", VerdictApproved, VerdictChangesRequested)
	}
	if err := validateBody(in.Summary, MaxSummaryBytes, "review summary"); err != nil {
		return Review{}, err
	}
	if err := validateBody(in.Verification, MaxSummaryBytes, "review verification"); err != nil {
		return Review{}, err
	}
	if p.Duty != DutyReviewer {
		return Review{}, erp.Forbidden
	}
	payload, err := json.Marshal(in)
	if err != nil {
		return Review{}, s.translate(ctx, "encode review replay key", err)
	}
	// A turn can submit distinct verdicts. An exact replay uses the original
	// primary key and does not create another review or notification.
	review := Review{
		ID:           "rev_" + sha256Hex(p.TurnID+"\x00"+string(payload)),
		ObjectiveID:  p.ObjectiveID,
		Reviewer:     p.Username,
		TurnID:       p.TurnID,
		Verdict:      in.Verdict,
		Summary:      in.Summary,
		Verification: in.Verification,
	}
	var created bool
	err = s.tx(ctx, func(tx store.Coordination) error {
		if err := s.requireLiveTurn(ctx, tx, p); err != nil {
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
			return conflict("no submitted work to review")
		}
		assignee, err := tx.FindAssignee(ctx, p.ObjectiveID)
		if errors.Is(err, store.ErrMissing) {
			return conflict("objective has no assignee")
		}
		if err != nil {
			return err
		}
		now := s.now()
		review.CreatedAt = now.Format(time.RFC3339Nano)
		if err := tx.InsertReview(ctx, p.ParticipantID, review); err != nil {
			return err
		}
		body := ReviewNotice(in.Verdict, in.Summary, in.Verification)
		messageID, err := newID("msg")
		if err != nil {
			return err
		}
		message := coordination.MessageInsert{
			Message: Message{
				ID:          messageID,
				ObjectiveID: p.ObjectiveID,
				From:        p.Username,
				To:          assignee,
				Body:        body,
				CreatedAt:   now,
			},
			TurnID: &p.TurnID,
			Digest: sha256Hex(assignee + "\x00" + body),
			Key:    "review-" + review.ID,
		}
		_, err = tx.InsertMessage(ctx, message)
		created = err == nil
		return err
	})
	if err != nil {
		return Review{}, s.translate(ctx, "submit review", err)
	}
	if created {
		s.notifyMessage(p.ObjectiveID)
	}
	return review, nil
}

// ReviewNotice is the message body submit_review sends the assignee.
func ReviewNotice(verdict Verdict, summary, verification string) string {
	return fmt.Sprintf("Review verdict: %s\n\nFindings:\n%s\n\nVerification:\n%s", verdict, summary, verification)
}

// ListReviews is a trusted desktop read in submission order.
func (s *Service) ListReviews(ctx context.Context, objectiveID string) ([]Review, error) {
	out, err := s.store.ListReviews(ctx, objectiveID)
	return out, s.translate(ctx, "list reviews", err)
}

// requireReviewApproval enforces independent approval before acceptance.
func requireReviewApproval(ctx context.Context, tx store.Coordination, objectiveID string) error {
	reviewers, err := tx.CountReviewers(ctx, objectiveID)
	if err != nil {
		return err
	}
	if reviewers == 0 {
		return nil
	}
	verdict, err := tx.FindLatestVerdict(ctx, objectiveID)
	if errors.Is(err, store.ErrMissing) {
		return conflict("independent review is missing")
	}
	if err != nil {
		return err
	}
	if verdict != VerdictApproved {
		return conflict("independent review requested changes")
	}
	return nil
}
