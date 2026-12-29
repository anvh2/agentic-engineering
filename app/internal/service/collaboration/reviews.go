package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *service) HandOff(ctx context.Context, input api.HandoffInput) error {
	logger := s.log.WithName("Collaboration.HandOff")
	if err := validateBody(input.Body, api.MaxMessageBytes, "handoff"); err != nil {
		return err
	}
	participants, err := s.store.Participants(ctx, input.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Participants")
		return erp.Internal
	}
	assignee, found := duty(participants, models.DutyAssignee)
	if !found {
		return erp.Conflictf("the execution has no assignee")
	}
	if err := s.requireRecipient(ctx, input.ExecutionID, input.Reviewer); err != nil {
		return err
	}
	conversation, err := s.store.ExecutionConversation(ctx, input.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.ExecutionConversation")
		return erp.Internal
	}
	key, turn := api.HandoffKeyPrefix+strconv.FormatInt(input.TurnID, 10), &input.TurnID
	if input.TurnID == 0 {
		key, turn = api.HandoffKeyPrefix+"carried-"+strconv.FormatInt(input.ExecutionID, 10), nil
	}
	message := models.Message{
		ConversationID: conversation.ID,
		ExecutionID:    &input.ExecutionID,
		AttemptID:      &input.AttemptID,
		TurnID:         turn,
		Key:            &key,
		Checksum:       checksum(input.Reviewer, input.Body),
		Type:           models.MessageTypeHandoff,
		SenderType:     models.SenderTypeAgent,
		Sender:         assignee.Username,
		Recipient:      input.Reviewer,
		Content:        input.Body,
	}
	_, created, err := s.store.SaveMessage(ctx, message)
	if errors.Is(err, store.ErrStale) {
		return nil
	}
	if err != nil {
		logger.Error(err, "Store.SaveMessage")
		return erp.Internal
	}
	if created {
		s.notifyMessage(input.ExecutionID)
	}
	return nil
}

func (s *service) SubmitReview(ctx context.Context, principal executionapi.Principal, input api.SubmitReviewInput) (models.Message, error) {
	logger := s.log.WithName("Collaboration.SubmitReview")
	input.Verdict = models.ReviewVerdict(strings.ToUpper(strings.TrimSpace(string(input.Verdict))))
	if input.Verdict != models.ReviewVerdictApproved && input.Verdict != models.ReviewVerdictChangesRequested {
		return models.Message{}, erp.Invalidf("verdict must be %q or %q", models.ReviewVerdictApproved, models.ReviewVerdictChangesRequested)
	}
	if err := validateBody(input.Summary, api.MaxSummaryBytes, "review summary"); err != nil {
		return models.Message{}, err
	}
	if err := validateBody(input.Verification, api.MaxSummaryBytes, "review verification"); err != nil {
		return models.Message{}, err
	}
	if principal.Duty != models.DutyReviewer {
		return models.Message{}, erp.Forbidden
	}
	// A live reviewer turn can submit from concurrent native tool calls.
	// Serialize validation and persistence so a second payload cannot erase
	// the first verdict or race the finding continuity check.
	s.reviewMu.Lock()
	defer s.reviewMu.Unlock()
	payload, err := json.Marshal(input)
	if err != nil {
		logger.Error(err, "json.Marshal")
		return models.Message{}, erp.Internal
	}
	key := api.ReviewKeyPrefix + ident.SHA256(strconv.FormatInt(principal.TurnID, 10)+"\x00"+string(payload))
	_, err = s.store.LiveTurn(ctx, principal.TurnID)
	if errors.Is(err, store.ErrMissing) {
		return models.Message{}, erp.Unauthenticated
	}
	if err != nil {
		logger.Error(err, "Store.LiveTurn")
		return models.Message{}, erp.Internal
	}
	prior, err := s.store.Review(ctx, key)
	if err == nil {
		return prior, nil
	}
	if !errors.Is(err, store.ErrMissing) {
		logger.Error(err, "Store.Review")
		return models.Message{}, erp.Internal
	}
	reviews, err := s.store.Reviews(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Reviews")
		return models.Message{}, erp.Internal
	}
	for _, review := range reviews {
		if review.TurnID != nil && *review.TurnID == principal.TurnID {
			return models.Message{}, erp.Conflictf("one final review verdict is allowed per turn")
		}
	}
	submitted, err := s.store.HasHandoff(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.HasHandoff")
		return models.Message{}, erp.Internal
	}
	if !submitted {
		return models.Message{}, erp.Conflictf("no submitted work to review")
	}
	participants, err := s.store.Participants(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Participants")
		return models.Message{}, erp.Internal
	}
	assignee, found := duty(participants, models.DutyAssignee)
	if !found {
		return models.Message{}, erp.Conflictf("the execution has no assignee")
	}
	conversation, err := s.store.ExecutionConversation(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.ExecutionConversation")
		return models.Message{}, erp.Internal
	}
	metadata, err := s.reviewMetadata(ctx, principal.ExecutionID, input)
	if err != nil {
		return models.Message{}, err
	}
	body := ReviewNotice(input.Verdict, input.Summary, input.Verification)
	if len(metadata.Findings) > 0 {
		body += "\n\nStructured findings:\n" + formatFindings(metadata.Findings)
	}
	message := models.Message{
		ConversationID: conversation.ID,
		ExecutionID:    &principal.ExecutionID,
		AttemptID:      &principal.AttemptID,
		TurnID:         &principal.TurnID,
		Key:            &key,
		Checksum:       checksum(assignee.Username, body),
		Type:           models.MessageTypeReview,
		Verdict:        input.Verdict,
		SenderType:     models.SenderTypeAgent,
		Sender:         principal.Username,
		Recipient:      assignee.Username,
		Content:        body,
		Metadata:       models.MessageMetadata{Review: metadata},
	}
	stored, created, err := s.store.SaveMessage(ctx, message)
	if err != nil {
		logger.Error(err, "Store.SaveMessage")
		return models.Message{}, erp.Internal
	}
	if created {
		s.notifyMessage(principal.ExecutionID)
	}
	return stored, nil
}

func ReviewNotice(verdict models.ReviewVerdict, summary, verification string) string {
	return fmt.Sprintf("Review verdict: %s\n\nFindings:\n%s\n\nVerification:\n%s", verdict, summary, verification)
}

func duty(participants []models.ExecutionParticipant, want models.Duty) (models.ExecutionParticipant, bool) {
	for _, participant := range participants {
		if participant.Duty == want {
			return participant, true
		}
	}
	return models.ExecutionParticipant{}, false
}
