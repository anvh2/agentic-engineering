package document

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

const (
	// FollowUpCap bounds the automatic Lead turns of one plan in a rolling
	// day (ADR-024).
	FollowUpCap = 12
	// followUpWindow is the rolling window of FollowUpCap.
	followUpWindow = 24 * time.Hour
	// planMessageLimit bounds the notes and carriers read per plan.
	planMessageLimit = 400
)

// planEvent is something that happened to a plan issue that the Lead must
// act on. Key is stable for the event, so it is recorded once.
type planEvent struct {
	key, issue, kind, text string
}

// eventOf names the event a plan issue is in, if any: reviewed and waiting
// for the Director, accepted, or stopped for a reason the Lead did not give.
func eventOf(plan models.Document, issue workapi.Issue, current executionapi.Execution) (planEvent, bool) {
	base := fmt.Sprintf("%s:%d", plan.UID, issue.ID)
	if issue.Status == models.IssueStatusDone {
		return planEvent{key: base + ":done", issue: issue.Key, kind: "accepted",
			text: issue.Key + " was accepted by the Director. Integrate it if you have not, and check what it unblocks."}, true
	}
	if current.ID == 0 || current.Active {
		return planEvent{}, false
	}
	at := fmt.Sprintf("%s:%d", base, current.ID)
	switch current.Phase {
	case models.ExecutionPhaseInReview:
		if current.Metadata.Verdict != models.ReviewVerdictApproved {
			return planEvent{}, false
		}
		return planEvent{key: at + ":reviewed", issue: issue.Key, kind: "reviewed",
			text: fmt.Sprintf("%s passed independent review (round %d) and waits for the Director's acceptance. Review and integrate the change; its dependents can then start with `antra issue start <issue> --after-review`.", issue.Key, current.Metadata.ReviewRounds)}, true
	case models.ExecutionPhaseFailed:
		return planEvent{key: at + ":failed", issue: issue.Key, kind: "failed",
			text: fmt.Sprintf("%s failed (attempt %d, %d left). Read `antra issue conversation %s`, then continue, reassign or ask the Owner.", issue.Key, current.Attempt, current.AttemptsLeft, issue.Key)}, true
	case models.ExecutionPhaseStopped, models.ExecutionPhaseInterrupted:
		cause := current.Metadata.Cause
		if cause == models.ExecutionCauseOwnerStop {
			return planEvent{}, false
		}
		reason := strings.ToLower(strings.ReplaceAll(string(cause), "_", " "))
		if reason == "" {
			reason = strings.ToLower(string(current.Phase))
		}
		next := fmt.Sprintf("Continue it with `antra issue start %s --continue` when the cause is cleared.", issue.Key)
		switch cause {
		case models.ExecutionCauseEscalation:
			next = "It waits for the Director's decision; tell the Owner what is needed."
		case models.ExecutionCauseProviderLimit:
			next = "Wait for the provider limit to reset; do not continue it before."
		case models.ExecutionCauseBudget:
			next = "The budget stopped it; the Owner decides whether to continue."
		}
		return planEvent{key: fmt.Sprintf("%s:%s:%s", at, current.Phase, cause), issue: issue.Key, kind: "stopped",
			text: fmt.Sprintf("%s stopped: %s (attempt %d). %s", issue.Key, reason, current.Attempt, next)}, true
	}
	return planEvent{}, false
}

// observe writes a note in the plan's conversation for each plan issue that
// is in an event the Lead must act on, and one when every issue is done.
// A note already written is not written again.
func (s *service) observe(ctx context.Context, plan models.Document, links []models.DocumentLink, executions Executions) {
	if plan.ConversationID == nil || executions == nil {
		return
	}
	logger := s.log.WithValues("document_id", plan.ID)
	done, wrote := 0, false
	for _, link := range links {
		issue, err := s.cfg.Store.Issue(ctx, link.TargetID)
		if err != nil {
			continue
		}
		if issue.Status == models.IssueStatusDone {
			done++
		}
		current, err := executions.Get(ctx, issue.ID)
		if err != nil {
			logger.Error(err, "Executions.Get", "issue_id", issue.ID)
			continue
		}
		if event, ok := eventOf(plan, issue, current); ok {
			wrote = s.note(ctx, plan, event) || wrote
		}
	}
	if len(links) > 0 && done == len(links) {
		wrote = s.note(ctx, plan, planEvent{key: plan.UID + ":completed", kind: "completed",
			text: "Every issue of " + plan.Key + " is done. Verify the integrated result and hand off to the Owner."}) || wrote
	}
	if wrote {
		s.changed(plan.ID)
	}
}

func (s *service) note(ctx context.Context, plan models.Document, event planEvent) bool {
	message := models.Message{
		Type: models.MessageTypeText, SenderType: models.SenderTypeSystem, Sender: models.UsernameSystem,
		Content:  plan.Key + ": " + event.text,
		Metadata: models.MessageMetadata{PlanEvent: &models.MessagePlanEvent{Key: event.key, DocumentID: plan.ID, Plan: plan.Key, Issue: event.issue, Kind: event.kind}},
	}
	written, err := s.cfg.Store.RecordPlanEvent(ctx, *plan.ConversationID, message)
	if err != nil {
		s.log.Error(err, "Store.RecordPlanEvent", "document_id", plan.ID, "key", event.key)
		return false
	}
	if written {
		s.log.Info("recorded a plan event", "plan", plan.Key, "issue", event.issue, "kind", event.kind)
	}
	return written
}

// SetFollowUps turns the plan's Lead follow-ups on or off. Only the Owner's
// desktop calls it.
func (s *service) SetFollowUps(ctx context.Context, id int64, state models.FollowUps) (api.Document, error) {
	if state != models.FollowUpsOn && state != models.FollowUpsOff && state != models.FollowUpsHeld {
		return api.Document{}, erp.Invalidf("unknown follow-up state %q", state)
	}
	document, err := s.cfg.Store.Document(ctx, id, 0)
	if err != nil {
		return api.Document{}, s.storeError(err, "Store.Document")
	}
	if document.Type != models.DocumentTypePlan {
		return api.Document{}, erp.Invalidf("%s is not a plan", document.Key)
	}
	if err := s.cfg.Store.SetFollowUps(ctx, id, state); err != nil {
		return api.Document{}, s.storeError(err, "Store.SetFollowUps")
	}
	s.changed(id)
	return s.Get(ctx, id, 0)
}

// FollowUp is where a plan's follow-ups stand: the notes its Lead has not
// been given yet, how many automatic turns ran in the last day, and whether
// one is due now.
func (s *service) FollowUp(ctx context.Context, id int64) (api.FollowUp, error) {
	document, err := s.cfg.Store.Document(ctx, id, 0)
	if err != nil {
		return api.FollowUp{}, s.storeError(err, "Store.Document")
	}
	out := api.FollowUp{DocumentID: id, Plan: document.Key, State: document.FollowUps, Orchestration: document.Orchestration, ProjectID: document.ProjectID, Cap: FollowUpCap}
	if document.ConversationID == nil {
		return out, nil
	}
	out.ConversationID = *document.ConversationID
	if i := slices.IndexFunc(document.Conversations, func(c api.Conversation) bool { return c.ID == out.ConversationID }); i >= 0 {
		out.AgentID = document.Conversations[i].AgentID
	}
	messages, err := s.cfg.Store.PlanMessages(ctx, out.ConversationID, planMessageLimit)
	if err != nil {
		return api.FollowUp{}, s.storeError(err, "Store.PlanMessages")
	}
	carried := map[string]bool{}
	since := time.Now().Add(-followUpWindow)
	for i, message := range messages {
		f := message.Metadata.FollowUp
		if f == nil || f.Plan != document.Key {
			continue
		}
		if f.Automatic && message.CreatedAt.After(since) {
			out.Today++
		}
		// A turn that ended in an error (a provider limit, a stop) did not
		// act on its notes: they are given again.
		if i+1 < len(messages) && failedReply(messages[i+1]) {
			continue
		}
		for _, key := range f.Carries {
			carried[key] = true
		}
	}
	for _, message := range messages {
		if e := message.Metadata.PlanEvent; e != nil && e.DocumentID == id && !carried[e.Key] {
			out.Notes = append(out.Notes, api.Note{Key: e.Key, Issue: e.Issue, Kind: e.Kind, Text: message.Content, At: message.CreatedAt})
		}
	}
	out.Due = out.State == models.FollowUpsOn && out.Orchestration == models.OrchestrationRunning && out.AgentID != 0 &&
		len(out.Notes) > 0 && out.Today < out.Cap
	return out, nil
}

func failedReply(message models.Message) bool {
	return message.SenderType == models.SenderTypeAgent && message.Metadata.Error != ""
}

// DueFollowUps lists the running plans whose Lead has a follow-up due.
func (s *service) DueFollowUps(ctx context.Context) ([]api.FollowUp, error) {
	plans, err := s.cfg.Store.RunningPlans(ctx)
	if err != nil {
		return nil, s.storeError(err, "Store.RunningPlans")
	}
	var due []api.FollowUp
	for _, plan := range plans {
		if plan.FollowUps != models.FollowUpsOn {
			continue
		}
		followUp, err := s.FollowUp(ctx, plan.ID)
		if err != nil {
			return nil, err
		}
		if followUp.Due {
			due = append(due, followUp)
		}
	}
	return due, nil
}
