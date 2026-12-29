package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const messagePageSize = 500

var mentionPattern = regexp.MustCompile(`(?:^|[^\w@])@([a-z][a-z0-9_-]*)`)

func (s *service) executionMessages(ctx context.Context, executionID, after int64) ([]models.Message, error) {
	logger := s.log.WithName("Workflow.executionMessages")
	var all []models.Message
	for {
		page, err := s.store.Messages(ctx, executionID, after, messagePageSize)
		if err != nil {
			logger.Error(err, "Store.Messages", "execution_id", executionID)
			return nil, err
		}
		all = append(all, page...)
		if len(page) < messagePageSize {
			return all, nil
		}
		after = page[len(page)-1].ID
	}
}

func (s *service) pendingByDuty(ctx context.Context, e *execution) (map[models.Duty][]models.Message, error) {
	logger := s.log.WithName("Workflow.pendingByDuty").WithValues("issue_id", e.row.IssueID)
	rows, err := s.store.IssueExecutions(ctx, e.row.IssueID)
	if err != nil {
		logger.Error(err, "Store.IssueExecutions")
		return nil, err
	}
	var messages []models.Message
	for _, row := range rows {
		earlier, err := s.executionMessages(ctx, row.ID, 0)
		if err != nil {
			return nil, err
		}
		messages = append(messages, earlier...)
	}
	pending := map[models.Duty][]models.Message{}
	for _, m := range e.members() {
		for _, message := range messages {
			if undelivered(message, m.agent.Username) {
				pending[m.duty] = append(pending[m.duty], message)
			}
		}
	}
	return pending, nil
}

func (s *service) pendingCount(ctx context.Context, e *execution) (int, error) {
	pending, err := s.pendingByDuty(ctx, e)
	if err != nil {
		return 0, err
	}
	return len(pending[models.DutyAssignee]) + len(pending[models.DutyReviewer]), nil
}

func undelivered(message models.Message, username string) bool {
	return deliverable(message) && slices.ContainsFunc(message.Metadata.Deliveries, func(d models.MessageDelivery) bool {
		return d.Recipient == username && d.Status != models.MessageDeliveryDelivered && d.ForwardedTo == ""
	})
}

// deliverable says whether a message is one the execution delivers to its
// agents and that can relaunch a reviewed execution: a Director message, or a
// message the Lead sent through the Lead channel. An ordinary agent message
// is neither.
func deliverable(message models.Message) bool {
	return message.SenderType == models.SenderTypeHuman || leadMessage(message)
}

func leadMessage(message models.Message) bool {
	return message.SenderType == models.SenderTypeAgent && message.Metadata.Lead
}

// leadLabel names the sender of a Lead message so that no agent mistakes it
// for the Director. It is empty for a Director message.
func leadLabel(message models.Message) string {
	if !leadMessage(message) {
		return ""
	}
	return "Message from the Lead (" + message.Sender + "), not the Director: "
}

func messageKey(executionID int64, key string) string {
	return strconv.FormatInt(executionID, 10) + ":" + key
}

func (s *service) post(ctx context.Context, e *execution, targets []*member, body, key string) error {
	to := ""
	if len(targets) == 1 {
		to = targets[0].agent.Username
	}
	message, err := s.mailbox.PostHumanMessage(ctx, e.row.IssueID, to, body, key)
	if err != nil {
		return fmt.Errorf("deliver Director comment: %w", err)
	}
	return s.queueDeliveries(ctx, message, targets)
}

// postLead stores a Lead message for one agent and queues its delivery.
func (s *service) postLead(ctx context.Context, e *execution, lead string, target *member, body, key string) error {
	message, err := s.mailbox.PostLeadMessage(ctx, e.row.IssueID, lead, target.agent.Username, body, key)
	if err != nil {
		return fmt.Errorf("deliver Lead message: %w", err)
	}
	return s.queueDeliveries(ctx, message, []*member{target})
}

func (s *service) queueDeliveries(ctx context.Context, message models.Message, targets []*member) error {
	logger := s.log.WithName("Workflow.queueDeliveries")
	var queued []models.MessageDelivery
	for _, m := range targets {
		known := slices.ContainsFunc(message.Metadata.Deliveries, func(d models.MessageDelivery) bool { return d.Recipient == m.agent.Username })
		if !known {
			queued = append(queued, models.MessageDelivery{Recipient: m.agent.Username, Status: models.MessageDeliveryQueued})
		}
	}
	if len(queued) == 0 {
		return nil
	}
	if err := s.store.SetMessageDeliveries(ctx, message.ID, queued); err != nil {
		logger.Error(err, "Store.SetMessageDeliveries", "message_id", message.ID)
		return fmt.Errorf("record delivery: %w", err)
	}
	return nil
}

func (s *service) settleDeliveries(ctx context.Context, m *member, messages []models.Message, status models.MessageDeliveryStatus, turnID int64, reason string) {
	logger := s.log.WithName("Workflow.settleDeliveries").WithValues("recipient", m.agent.Username)
	ctx, cancel := s.checkpointContext(ctx)
	defer cancel()
	for _, message := range messages {
		delivery := models.MessageDelivery{Recipient: m.agent.Username, Status: status, TurnID: &turnID, Error: reason}
		if err := s.store.SetMessageDeliveries(ctx, message.ID, []models.MessageDelivery{delivery}); err != nil {
			logger.Error(err, "Store.SetMessageDeliveries", "message_id", message.ID)
		}
	}
}

func (s *service) notice(ctx context.Context, e *execution, key, body string) {
	ctx, cancel := s.checkpointContext(ctx)
	defer cancel()
	digest := sha256.Sum256([]byte(body))
	unique := messageKey(e.row.ID, key+":"+hex.EncodeToString(digest[:6]))
	if err := s.mailbox.PostNotice(ctx, e.row.ID, e.attempt.ID, unique, body); err != nil {
		return
	}
	s.notify(e.row.IssueID)
}

func (e *execution) mentioned(body string) []*member {
	handles := map[string]bool{}
	for _, match := range mentionPattern.FindAllStringSubmatch(strings.ToLower(body), -1) {
		handles[match[1]] = true
	}
	var out []*member
	for _, m := range e.members() {
		if handles[m.agent.Username] {
			out = append(out, m)
		}
	}
	return out
}

func (e *execution) membersByAgent(ids []int64) []*member {
	var out []*member
	for _, m := range e.members() {
		if slices.Contains(ids, m.agent.ID) {
			out = append(out, m)
		}
	}
	return out
}
