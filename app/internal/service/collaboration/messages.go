package collaboration

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func (s *service) SendMessage(ctx context.Context, principal executionapi.Principal, input api.SendMessageInput) (models.Message, error) {
	logger := s.log.WithName("Collaboration.SendMessage")
	if err := validateBody(input.Body, api.MaxMessageBytes, "message body"); err != nil {
		return models.Message{}, err
	}
	if input.IdempotencyKey == "" || len(input.IdempotencyKey) > api.MaxIdempotencyKeyBytes {
		return models.Message{}, erp.Invalidf("idempotency_key is required and at most %d bytes", api.MaxIdempotencyKeyBytes)
	}
	if strings.HasPrefix(input.IdempotencyKey, api.HandoffKeyPrefix) || strings.HasPrefix(input.IdempotencyKey, api.ReviewKeyPrefix) {
		return models.Message{}, erp.Invalidf("an idempotency_key may not start with %q or %q", api.HandoffKeyPrefix, api.ReviewKeyPrefix)
	}
	if input.To == principal.Username {
		return models.Message{}, erp.Invalidf("cannot send a message to yourself")
	}
	_, err := s.store.LiveTurn(ctx, principal.TurnID)
	if errors.Is(err, store.ErrMissing) {
		return models.Message{}, erp.Unauthenticated
	}
	if err != nil {
		logger.Error(err, "Store.LiveTurn")
		return models.Message{}, erp.Internal
	}
	if err := s.requireRecipient(ctx, principal.ExecutionID, input.To); err != nil {
		return models.Message{}, err
	}
	conversation, err := s.store.ExecutionConversation(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.ExecutionConversation")
		return models.Message{}, erp.Internal
	}
	message := models.Message{
		ConversationID: conversation.ID,
		ExecutionID:    &principal.ExecutionID,
		AttemptID:      &principal.AttemptID,
		TurnID:         &principal.TurnID,
		Key:            &input.IdempotencyKey,
		Checksum:       checksum(input.To, input.Body),
		Type:           models.MessageTypeText,
		SenderType:     models.SenderTypeAgent,
		Sender:         principal.Username,
		Recipient:      input.To,
		Content:        input.Body,
	}
	stored, created, err := s.store.SaveMessage(ctx, message)
	if errors.Is(err, store.ErrStale) {
		return models.Message{}, erp.Conflictf("idempotency_key was already used with different content")
	}
	if err != nil {
		logger.Error(err, "Store.SaveMessage")
		return models.Message{}, erp.Internal
	}
	if created {
		s.notifyMessage(principal.ExecutionID)
	}
	return stored, nil
}

func (s *service) PostHumanMessage(ctx context.Context, issueID int64, to, body, key string) (models.Message, error) {
	return s.postToExecution(ctx, issueID, models.Message{SenderType: models.SenderTypeHuman, Sender: models.UsernameHuman, Recipient: to}, body, key)
}

// PostLeadMessage stores a message from the issue's Lead. It is an agent
// message that carries the Lead's username and the Lead mark, so the
// execution delivers it like a Director comment and labels it as the Lead's.
func (s *service) PostLeadMessage(ctx context.Context, issueID int64, lead, to, body, key string) (models.Message, error) {
	if strings.TrimSpace(lead) == "" || lead == models.UsernameHuman {
		return models.Message{}, erp.Invalidf("lead is required")
	}
	return s.postToExecution(ctx, issueID, models.Message{
		SenderType: models.SenderTypeAgent, Sender: lead, Recipient: to, Metadata: models.MessageMetadata{Lead: true},
	}, body, key)
}

func (s *service) postToExecution(ctx context.Context, issueID int64, message models.Message, body, key string) (models.Message, error) {
	logger := s.log.WithName("Collaboration.postToExecution")
	to := message.Recipient
	if err := validateBody(body, api.MaxMessageBytes, "message body"); err != nil {
		return models.Message{}, err
	}
	if key == "" {
		generated, err := ident.New("hum")
		if err != nil {
			logger.Error(err, "ident.New")
			return models.Message{}, erp.Internal
		}
		key = generated
	}
	execution, err := s.store.ActiveExecution(ctx, issueID)
	if errors.Is(err, store.ErrMissing) {
		return models.Message{}, erp.Conflictf("the issue has no running execution to message")
	}
	if err != nil {
		logger.Error(err, "Store.ActiveExecution")
		return models.Message{}, erp.Internal
	}
	if err := s.requireRecipient(ctx, execution.ID, to); err != nil {
		return models.Message{}, err
	}
	attempts, err := s.store.Attempts(ctx, execution.ID)
	if err != nil {
		logger.Error(err, "Store.Attempts")
		return models.Message{}, erp.Internal
	}
	conversation, err := s.store.ExecutionConversation(ctx, execution.ID)
	if err != nil {
		logger.Error(err, "Store.ExecutionConversation")
		return models.Message{}, erp.Internal
	}
	message.ConversationID = conversation.ID
	message.ExecutionID = &execution.ID
	message.Key = &key
	message.Checksum = checksum(to, body)
	message.Type = models.MessageTypeText
	message.Content = body
	if n := len(attempts); n > 0 {
		message.AttemptID = &attempts[n-1].ID
	}
	stored, created, err := s.store.SaveMessage(ctx, message)
	if errors.Is(err, store.ErrStale) {
		return models.Message{}, erp.Conflictf("idempotency_key was already used with different content")
	}
	if err != nil {
		logger.Error(err, "Store.SaveMessage")
		return models.Message{}, erp.Internal
	}
	if created {
		s.notifyMessage(execution.ID)
	}
	return stored, nil
}

func (s *service) PostNotice(ctx context.Context, executionID, attemptID int64, key, body string) error {
	logger := s.log.WithName("Collaboration.PostNotice")
	conversation, err := s.store.ExecutionConversation(ctx, executionID)
	if err != nil {
		logger.Error(err, "Store.ExecutionConversation", "execution_id", executionID)
		return erp.Internal
	}
	message := models.Message{
		ConversationID: conversation.ID,
		ExecutionID:    &executionID,
		AttemptID:      &attemptID,
		Key:            &key,
		Checksum:       checksum(models.UsernameHuman, body),
		Type:           models.MessageTypeText,
		SenderType:     models.SenderTypeSystem,
		Sender:         models.UsernameSystem,
		Recipient:      models.UsernameHuman,
		Content:        body,
	}
	_, created, err := s.store.SaveMessage(ctx, message)
	if errors.Is(err, store.ErrStale) {
		return nil
	}
	if err != nil {
		logger.Error(err, "Store.SaveMessage", "execution_id", executionID)
		return erp.Internal
	}
	if created {
		s.notifyMessage(executionID)
	}
	return nil
}

func (s *service) ReadMessages(ctx context.Context, principal executionapi.Principal, afterID int64, limit int) (api.MessagePage, error) {
	logger := s.log.WithName("Collaboration.ReadMessages")
	if limit <= 0 {
		limit = api.DefaultReadLimit
	}
	limit = min(limit, api.MaxReadLimit)
	if afterID < api.AfterUnread {
		return api.MessagePage{}, erp.Invalidf("after must be >= -1")
	}
	_, err := s.store.LiveTurn(ctx, principal.TurnID)
	if errors.Is(err, store.ErrMissing) {
		return api.MessagePage{}, erp.Unauthenticated
	}
	if err != nil {
		logger.Error(err, "Store.LiveTurn")
		return api.MessagePage{}, erp.Internal
	}
	if afterID == api.AfterUnread {
		participant, err := s.store.Participant(ctx, principal.ParticipantID)
		if err != nil {
			logger.Error(err, "Store.Participant")
			return api.MessagePage{}, erp.Internal
		}
		afterID = participant.ReadMessageID
	}
	page, err := s.inboxPage(ctx, principal.ExecutionID, principal.Username, afterID, limit, api.MaxReadPageBytes)
	if err != nil {
		logger.Error(err, "Store.Inbox")
		return api.MessagePage{}, erp.Internal
	}
	if len(page.Messages) == 0 {
		return page, nil
	}
	err = s.store.AdvanceReadCursor(ctx, principal.ParticipantID, page.NextAfterID)
	if err != nil {
		logger.Error(err, "Store.AdvanceReadCursor")
		return api.MessagePage{}, erp.Internal
	}
	return page, nil
}

func (s *service) UnreadMessages(ctx context.Context, participantID int64, maxBytes int) (api.MessagePage, error) {
	logger := s.log.WithName("Collaboration.UnreadMessages")
	if maxBytes <= 0 || maxBytes > api.MaxReadPageBytes {
		maxBytes = api.MaxReadPageBytes
	}
	participant, err := s.store.Participant(ctx, participantID)
	if errors.Is(err, store.ErrMissing) {
		return api.MessagePage{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Participant")
		return api.MessagePage{}, erp.Internal
	}
	page, err := s.inboxPage(ctx, participant.ExecutionID, participant.Username, participant.ReadMessageID, api.DefaultReadLimit, maxBytes)
	if err != nil {
		logger.Error(err, "Store.Inbox")
		return api.MessagePage{}, erp.Internal
	}
	return page, nil
}

func (s *service) MarkFetched(ctx context.Context, participantID, messageID int64) error {
	logger := s.log.WithName("Collaboration.MarkFetched")
	if messageID <= 0 {
		return nil
	}
	err := s.store.AdvanceReadCursor(ctx, participantID, messageID)
	if errors.Is(err, store.ErrMissing) {
		return erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.AdvanceReadCursor")
		return erp.Internal
	}
	return nil
}

func (s *service) inboxPage(ctx context.Context, executionID int64, username string, afterID int64, limit, maxBytes int) (api.MessagePage, error) {
	page := api.MessagePage{Messages: []models.Message{}, NextAfterID: afterID}
	messages, err := s.store.Inbox(ctx, executionID, username, afterID, limit+1)
	if err != nil {
		return page, err
	}
	if len(messages) > limit {
		messages, page.HasMore = messages[:limit], true
	}
	bytes := 0
	for i, message := range messages {
		if bytes+len(message.Content) > maxBytes {
			messages, page.HasMore = messages[:i], true
			break
		}
		bytes += len(message.Content)
	}
	page.Messages = append(page.Messages, messages...)
	if n := len(messages); n > 0 {
		page.NextAfterID = messages[n-1].ID
	}
	return page, nil
}

func (s *service) requireRecipient(ctx context.Context, executionID int64, username string) error {
	logger := s.log.WithName("Collaboration.requireRecipient")
	if username == "" || username == models.UsernameHuman {
		return nil
	}
	participants, err := s.store.Participants(ctx, executionID)
	if err != nil {
		logger.Error(err, "Store.Participants")
		return erp.Internal
	}
	if !slices.ContainsFunc(participants, func(participant models.ExecutionParticipant) bool { return participant.Username == username }) {
		return erp.NotFound
	}
	return nil
}

func validateBody(value string, limit int, what string) error {
	if strings.TrimSpace(value) == "" {
		return erp.Invalidf("%s is required", what)
	}
	if len(value) > limit {
		return erp.Invalidf("%s exceeds %d bytes", what, limit)
	}
	if !utf8.ValidString(value) {
		return erp.Invalidf("%s must be valid UTF-8", what)
	}
	return nil
}

func checksum(to, body string) *string {
	digest := ident.SHA256(to + "\x00" + body)
	return &digest
}
