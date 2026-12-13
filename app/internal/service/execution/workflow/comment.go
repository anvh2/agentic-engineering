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

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	store "github.com/anvh2/agentic-engineering/app/internal/store"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/google/uuid"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// Comment delivers a Director comment. Mentioned agents receive it in their
// next turn; on a result in review, a mention starts that turn immediately.
func (s *Service) Comment(ctx context.Context, issueID, requestID, body string) (workflowapi.CommentResult, error) {
	return s.comment(ctx, issueID, requestID, body, 0, nil)
}

// SendConversationMessage targets participants in the current execution attempt.
func (s *Service) SendConversationMessage(ctx context.Context, issueID, requestID, body string, attempt int, agentIDs []string) (workflowapi.CommentResult, error) {
	if attempt < 1 {
		return workflowapi.CommentResult{}, erp.IssueInvalid
	}
	return s.comment(ctx, issueID, requestID, body, attempt, agentIDs)
}

func (s *Service) comment(ctx context.Context, issueID, requestID, body string, attempt int, agentIDs []string) (workflowapi.CommentResult, error) {
	logger := s.log.WithName("Service.comment").WithValues("issue_id", issueID)
	if err := s.readable(issueID); err != nil {
		return workflowapi.CommentResult{}, err
	}
	body = strings.TrimSpace(body)
	if body == "" || len(body) > collaborationapi.MaxMessageBytes {
		return workflowapi.CommentResult{}, erp.Invalid(erp.CommentLengthInvalid)
	}
	if id, err := uuid.Parse(requestID); err != nil || id.String() != requestID {
		return workflowapi.CommentResult{}, erp.Invalid(erp.CommentRequestInvalid)
	}
	s.mu.Lock()
	issue, err := s.board.WorkingIssue(ctx, issueID)
	if err != nil {
		s.mu.Unlock()
		return workflowapi.CommentResult{}, s.boardError(err)
	}
	if issue.Status == workmodel.Done {
		s.mu.Unlock()
		return workflowapi.CommentResult{}, erp.Invalid(erp.CommentNeedsReopen)
	}
	e := s.executions[issueID]
	digest := commentDigest(body, attempt, agentIDs)
	if e != nil && e.commentsSeen[requestID] {
		// A repeated request answers as the first one did, whatever the
		// execution has done since. The same ID for another message is refused.
		receipt, known := e.receipts[requestID]
		s.mu.Unlock()
		if !known {
			return workflowapi.CommentResult{Delivery: "recorded", Recipients: []string{}}, nil
		}
		if receipt.Digest != digest {
			return workflowapi.CommentResult{}, erp.Conflict
		}
		return workflowapi.CommentResult{Delivery: receipt.Delivery, Recipients: slices.Clone(receipt.Recipients)}, nil
	}
	var targets []participant
	if attempt > 0 {
		if e == nil || e.view.Attempt != attempt {
			s.mu.Unlock()
			return workflowapi.CommentResult{}, erp.Invalid(erp.CommentTargetInvalid)
		}
		targets = e.participantsByID(agentIDs)
		if len(targets) != len(agentIDs) {
			s.mu.Unlock()
			return workflowapi.CommentResult{}, erp.Invalid(erp.CommentTargetInvalid)
		}
	} else if e != nil {
		targets = e.mentioned(body)
	}
	if e != nil && (e.view.Phase == workflowapi.PhaseAccepting || e.view.Phase == workflowapi.PhaseAccepted) {
		s.mu.Unlock()
		return workflowapi.CommentResult{}, erp.Invalid(erp.CommentNotAccepted)
	}
	if _, err := s.board.AppendIssueComment(ctx, issueID, workapi.Comment{ID: requestID, Body: body}); err != nil {
		s.mu.Unlock()
		return workflowapi.CommentResult{}, s.boardError(err)
	}
	if e == nil {
		s.mu.Unlock()
		return workflowapi.CommentResult{Delivery: "recorded", Recipients: []string{}}, nil
	}
	result := workflowapi.CommentResult{Delivery: "recorded", Recipients: []string{}}
	for _, p := range targets {
		result.Recipients = append(result.Recipients, p.profile.Username)
	}
	if e.view.ObjectiveID == "" {
		queued := queuedComment{
			ID:       requestID,
			Body:     body,
			AgentIDs: agentIDs,
			Typed:    attempt > 0,
			Attempt:  e.view.Attempt,
		}
		e.queued = append(e.queued, queued)
		result.Delivery = "on_retry"
		if e.running {
			result.Delivery = "queued"
		}
		e.commentsSeen[requestID] = true
		e.receipts[requestID] = commentReceipt{
			Digest:     digest,
			Delivery:   result.Delivery,
			Recipients: slices.Clone(result.Recipients),
		}
		s.recordLocked(e, "comment", "Director", body)
		err := s.persistLocked(e)
		if err != nil {
			e.queued = e.queued[:len(e.queued)-1]
			delete(e.commentsSeen, requestID)
			delete(e.receipts, requestID)
		}
		s.mu.Unlock()
		return result, err
	}
	// Keep execution identity stable through durable message insertion and
	// queue registration. Acceptance and fresh starts use the same lock.
	objectiveID := e.view.ObjectiveID
	defer s.mu.Unlock()

	to := ""
	if len(targets) == 1 {
		to = targets[0].profile.Username
	}
	// The message is created once and attributed at creation: a repeated
	// request finds the original, whichever objective holds it.
	message, err := s.mailbox.PostIssueMessage(ctx, objectiveID, to, body, requestID,
		store.MessageBinding{IssueUID: issueID, Attempt: e.view.Attempt})
	if err != nil {
		logger.Error(err, "Store.PostIssueMessage")
		return workflowapi.CommentResult{}, fmt.Errorf("record comment: %w", err)
	}
	if err := s.queueDeliveries(ctx, message.Seq, targets); err != nil {
		logger.Error(err, "Durable.SaveMessageDeliveries")
		return workflowapi.CommentResult{}, fmt.Errorf("record delivery: %w", err)
	}

	e.commentsSeen[requestID] = true
	s.recordLocked(e, "comment", "Director", body)
	// The receipt is stored with the same checkpoint that records the outcome.
	remember := func() {
		e.receipts[requestID] = commentReceipt{
			Digest:     digest,
			Delivery:   result.Delivery,
			Recipients: slices.Clone(result.Recipients),
		}
	}
	if s.executions[issueID] != e || e.view.Phase == workflowapi.PhaseAccepting || e.view.Phase == workflowapi.PhaseAccepted || len(targets) == 0 {
		remember()
		return result, s.persistLocked(e)
	}
	for _, p := range targets {
		e.pending[p.duty] = append(e.pending[p.duty], pendingMessage{Seq: message.Seq, Body: body})
	}
	e.view.PendingComments = e.pendingCount()
	if e.running {
		result.Delivery = "queued"
		remember()
		return result, s.persistLocked(e)
	}
	if e.view.Phase == workflowapi.PhaseInReview && !s.closing {
		result.Delivery = "started"
		remember()
		// The Director's new input restarts the round budget once the
		// continuation holds its workspace; a continuation that never
		// starts must not erase the rounds already used.
		e.restartRounds = true
		return result, s.launchLocked(e, workflowapi.PhaseResponding)
	}
	result.Delivery = "on_retry"
	remember()
	return result, s.persistLocked(e)
}

// commentDigest identifies what a Director request asks for, so that a repeat
// is recognised and a different message under the same ID is not.
func commentDigest(body string, attempt int, agentIDs []string) string {
	ids := slices.Clone(agentIDs)
	slices.Sort(ids)
	sum := sha256.Sum256([]byte(body + "\x00" + strconv.Itoa(attempt) + "\x00" + strings.Join(slices.Compact(ids), "\x00")))
	return hex.EncodeToString(sum[:])
}

var mentionPattern = regexp.MustCompile(`(?:^|[^\w@])@([a-z][a-z0-9_-]*)`)

func (e *execution) participantsByID(ids []string) []participant {
	var out []participant
	for _, p := range []participant{e.assignee, e.reviewer} {
		for _, id := range ids {
			if id != "" && p.profile.ID == id {
				out = append(out, p)
				break
			}
		}
	}
	return out
}

func (e *execution) mentioned(body string) []participant {
	handles := map[string]bool{}
	for _, match := range mentionPattern.FindAllStringSubmatch(strings.ToLower(body), -1) {
		handles[match[1]] = true
	}
	var out []participant
	for _, p := range []participant{e.assignee, e.reviewer} {
		if handles[p.profile.Username] {
			out = append(out, p)
		}
	}
	return out
}

func (e *execution) pendingCount() int {
	return len(e.pending[runtimemodel.DutyAssignee]) + len(e.pending[runtimemodel.DutyReviewer])
}
