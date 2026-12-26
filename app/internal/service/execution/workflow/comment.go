package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	dispositionRecorded  = "recorded"
	dispositionQueued    = "queued"
	dispositionStarted   = "started"
	dispositionOnRetry   = "on_retry"
	dispositionDelivered = "delivered"
)

func (s *service) Comment(ctx context.Context, issueID int64, key, body string) (executionapi.CommentResult, error) {
	return s.comment(ctx, issueID, key, body, 0, nil)
}

func (s *service) SendConversationMessage(ctx context.Context, issueID int64, key, body string, attempt int, agentIDs []int64) (executionapi.CommentResult, error) {
	if attempt < 1 {
		return executionapi.CommentResult{}, erp.IssueInvalid
	}
	return s.comment(ctx, issueID, key, body, attempt, agentIDs)
}

func (s *service) comment(ctx context.Context, issueID int64, key, body string, attempt int, agentIDs []int64) (executionapi.CommentResult, error) {
	logger := s.log.WithName("Workflow.comment").WithValues("issue_id", issueID)
	var none executionapi.CommentResult
	body = strings.TrimSpace(body)
	if body == "" || len(body) > collaborationapi.MaxMessageBytes {
		return none, erp.Invalid(erp.CommentLengthInvalid)
	}
	if id, err := uuid.Parse(key); err != nil || id.String() != key {
		return none, erp.Invalid(erp.CommentRequestInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	issue, err := s.store.Issue(ctx, issueID)
	if errors.Is(err, store.ErrMissing) {
		return none, erp.IssueNotFound
	}
	if err != nil {
		logger.Error(err, "Store.Issue")
		return none, erp.IssueExecutionFailed
	}
	actor := models.ActorFrom(ctx)
	if issue.Status == models.IssueStatusDone && actor == models.ActorHuman {
		return none, erp.Invalid(erp.CommentNeedsReopen)
	}
	// A Done issue takes record-only agent comments without touching its execution.
	var e *execution
	if issue.Status != models.IssueStatusDone {
		e, err = s.executionLocked(ctx, issueID)
		if err != nil {
			return none, erp.IssueExecutionFailed
		}
	}
	checksum := commentChecksum(body, attempt, agentIDs)
	if e != nil {
		if receipt, known := e.row.Metadata.CommentReceipts[key]; known {
			if receipt.Checksum != checksum {
				return none, erp.Conflict
			}
			return replayed(receipt), nil
		}
	}
	targets, err := commentTargets(e, body, attempt, agentIDs)
	if err != nil {
		return none, err
	}
	if e != nil && (e.row.Phase == models.ExecutionPhaseAccepting || e.row.Phase == models.ExecutionPhaseAccepted) {
		return none, erp.Invalid(erp.CommentNotAccepted)
	}
	saved, err := s.store.AddIssueComment(ctx, issueID, models.IssueComment{Key: &key, Actor: actor, Content: body})
	if errors.Is(err, store.ErrStale) {
		return none, erp.Conflict
	}
	if err != nil {
		logger.Error(err, "Store.AddIssueComment")
		return none, erp.IssueExecutionFailed
	}
	result := executionapi.CommentResult{Disposition: dispositionRecorded, Recipients: []string{}}
	// Only the Director's comments are delivered to the execution's agents and
	// can relaunch a reviewed execution. A comment from an agent is recorded on
	// the issue and never speaks with the Director's authority.
	if actor != models.ActorHuman || e == nil || e.row.Phase == models.ExecutionPhaseCancelled {
		return result, nil
	}
	for _, m := range targets {
		result.Recipients = append(result.Recipients, m.agent.Username)
	}
	if !e.prepared() {
		e.row.Metadata.QueuedComments = append(e.row.Metadata.QueuedComments, models.ExecutionQueuedComment{
			CommentID: saved.ID, AgentIDs: agentIDs, Typed: attempt > 0, AttemptNumber: e.attempt.Number,
		})
		result.Disposition = dispositionOnRetry
		if e.running {
			result.Disposition = dispositionQueued
		}
		return result, s.remember(e, key, checksum, result)
	}
	if err := s.post(ctx, e, targets, body, commentKey(saved)); err != nil {
		return none, err
	}
	if len(targets) == 0 {
		return result, s.remember(e, key, checksum, result)
	}
	return s.settleLocked(e, key, checksum, result, true)
}

// settleLocked decides what a message that was just posted does next: it
// waits for the running turn, relaunches a reviewed execution, or waits for
// the retry. restart says whether the sender may reset the review-round
// count; only the Director may, so a Lead cannot loop past the caps.
func (s *service) settleLocked(e *execution, key, checksum string, result executionapi.CommentResult, restart bool) (executionapi.CommentResult, error) {
	if e.running {
		result.Disposition = dispositionQueued
		return result, s.remember(e, key, checksum, result)
	}
	if e.row.Phase == models.ExecutionPhaseInReview && !s.closing {
		result.Disposition = dispositionStarted
		if err := s.remember(e, key, checksum, result); err != nil {
			return executionapi.CommentResult{}, err
		}
		e.restartRounds = restart
		return result, s.launchLocked(e)
	}
	result.Disposition = dispositionOnRetry
	return result, s.remember(e, key, checksum, result)
}

// LeadMessage delivers a message from the issue's Lead to one agent of the
// running or reviewed execution. It is delivered like a Director comment but
// stored as the Lead's own agent message, never resets the review-round
// count and is refused when the execution cannot take it now.
func (s *service) LeadMessage(ctx context.Context, issueID int64, lead, to, key, body string) (executionapi.CommentResult, error) {
	logger := s.log.WithName("Workflow.LeadMessage").WithValues("issue_id", issueID)
	var none executionapi.CommentResult
	body = strings.TrimSpace(body)
	if body == "" || len(body) > collaborationapi.MaxMessageBytes || strings.TrimSpace(lead) == "" {
		return none, erp.Invalid(erp.CommentLengthInvalid)
	}
	if id, err := uuid.Parse(key); err != nil || id.String() != key {
		return none, erp.Invalid(erp.CommentRequestInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	issue, err := s.store.Issue(ctx, issueID)
	if errors.Is(err, store.ErrMissing) {
		return none, erp.IssueNotFound
	}
	if err != nil {
		logger.Error(err, "Store.Issue")
		return none, erp.IssueExecutionFailed
	}
	if issue.Status == models.IssueStatusDone {
		return none, erp.Invalid(erp.CommentNeedsReopen)
	}
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		return none, erp.IssueExecutionFailed
	}
	if e == nil || !e.prepared() || e.row.Phase == models.ExecutionPhaseCancelled || e.row.Phase == models.ExecutionPhaseAccepting || e.row.Phase == models.ExecutionPhaseAccepted {
		return none, erp.Invalid(erp.CommentNotAccepted)
	}
	target := &e.assignee
	if to != "" {
		target = nil
		for _, m := range e.members() {
			if m.agent.Username == to {
				target = m
			}
		}
		if target == nil {
			return none, erp.Invalid(erp.CommentTargetInvalid)
		}
	}
	checksum := commentChecksum("lead\x00"+lead+"\x00"+target.agent.Username+"\x00"+body, 0, nil)
	if receipt, known := e.row.Metadata.CommentReceipts[key]; known {
		if receipt.Checksum != checksum {
			return none, erp.Conflict
		}
		return replayed(receipt), nil
	}
	if err := s.postLead(ctx, e, lead, target, body, key); err != nil {
		return none, err
	}
	result := executionapi.CommentResult{Disposition: dispositionRecorded, Recipients: []string{target.agent.Username}}
	return s.settleLocked(e, key, checksum, result, false)
}

func commentTargets(e *execution, body string, attempt int, agentIDs []int64) ([]*member, error) {
	if attempt == 0 {
		if e == nil {
			return nil, nil
		}
		return e.mentioned(body), nil
	}
	if e == nil || e.attempt.Number != attempt {
		return nil, erp.Invalid(erp.CommentTargetInvalid)
	}
	targets := e.membersByAgent(agentIDs)
	if len(targets) != len(agentIDs) {
		return nil, erp.Invalid(erp.CommentTargetInvalid)
	}
	return targets, nil
}

func (s *service) remember(e *execution, key, checksum string, result executionapi.CommentResult) error {
	previous := e.row.Metadata.CommentReceipts
	receipts := maps.Clone(previous)
	if receipts == nil {
		receipts = map[string]models.CommentReceipt{}
	}
	receipt := models.CommentReceipt{Checksum: checksum, Recipients: slices.Clone(result.Recipients)}
	if result.Disposition != dispositionRecorded {
		receipt.Delivery = models.MessageDeliveryQueued
	}
	receipts[key] = receipt
	e.row.Metadata.CommentReceipts = receipts
	if err := s.persistLocked(e); err != nil {
		e.row.Metadata.CommentReceipts = previous
		return err
	}
	return nil
}

func replayed(receipt models.CommentReceipt) executionapi.CommentResult {
	result := executionapi.CommentResult{Disposition: dispositionRecorded, Recipients: slices.Clone(receipt.Recipients)}
	if receipt.Delivery == models.MessageDeliveryQueued {
		result.Disposition = dispositionQueued
	}
	if receipt.Delivery == models.MessageDeliveryDelivered {
		result.Disposition = dispositionDelivered
	}
	if result.Recipients == nil {
		result.Recipients = []string{}
	}
	return result
}

func commentChecksum(body string, attempt int, agentIDs []int64) string {
	ids := slices.Clone(agentIDs)
	slices.Sort(ids)
	var b strings.Builder
	b.WriteString(body + "\x00" + strconv.Itoa(attempt))
	for _, id := range slices.Compact(ids) {
		b.WriteString("\x00" + strconv.FormatInt(id, 10))
	}
	sum := sha256.Sum256([]byte(b.String()))
	return hex.EncodeToString(sum[:])
}
