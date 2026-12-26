package document

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	// FollowUpCap bounds the automatic Lead turns of one plan in a rolling
	// day (ADR-024).
	FollowUpCap = 12
	// followUpWindow is the rolling window of FollowUpCap.
	followUpWindow = 24 * time.Hour
	// planMessageLimit bounds the notes, and the carriers, read per plan.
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

// observe writes a note in the plan's home conversation for each plan issue
// that is in an event the Lead must act on, and one when every issue is done.
// A note already written, in any conversation, is not written again.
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
	written, err := s.cfg.Store.RecordPlanEvent(ctx, message)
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

// FollowUp is where a plan's follow-ups stand: its home conversation, the
// notes its Lead has not been given yet, how many automatic turns ran in the
// last day, and whether one is due now. Notes, carried notes and the cap are
// the plan's, in whichever conversation they were stored.
func (s *service) FollowUp(ctx context.Context, id int64) (api.FollowUp, error) {
	document, err := s.cfg.Store.Document(ctx, id, 0)
	if err != nil {
		return api.FollowUp{}, s.storeError(err, "Store.Document")
	}
	out := api.FollowUp{DocumentID: id, Plan: document.Key, State: document.FollowUps, Orchestration: document.Orchestration, Cap: FollowUpCap}
	// The home conversation itself says who the Lead is: a CONVERSATION link
	// only says where the plan was shown.
	if document.ConversationID != nil {
		home, err := s.cfg.Store.PlanHome(ctx, *document.ConversationID)
		if err != nil {
			return api.FollowUp{}, s.storeError(err, "Store.PlanHome")
		}
		out.Home, out.ConversationID, out.AgentID, out.ProjectID = home, home.ID, home.AgentID, home.ProjectID
	}
	carriers, err := s.cfg.Store.PlanCarriers(ctx, document.UID, document.Key, planMessageLimit)
	if err != nil {
		return api.FollowUp{}, s.storeError(err, "Store.PlanCarriers")
	}
	carried := map[string]bool{}
	since := time.Now().Add(-followUpWindow)
	for _, carrier := range carriers {
		if carrier.FollowUp.Automatic && carrier.FollowUp.Plan == document.Key && carrier.At.After(since) {
			out.Today++
		}
		// A turn that ended in an error (a provider limit, a stop) did not
		// act on its notes: they are given again.
		if carrier.ReplyError != "" {
			continue
		}
		for _, key := range carrier.FollowUp.Carries {
			carried[key] = true
		}
	}
	messages, err := s.cfg.Store.PlanNotes(ctx, id, planMessageLimit)
	if err != nil {
		return api.FollowUp{}, s.storeError(err, "Store.PlanNotes")
	}
	for _, message := range messages {
		if e := message.Metadata.PlanEvent; e != nil && !carried[e.Key] {
			out.Notes = append(out.Notes, api.Note{Key: e.Key, Issue: e.Issue, Kind: e.Kind, Text: message.Content, At: message.CreatedAt})
		}
	}
	out.Due = out.State == models.FollowUpsOn && out.Orchestration == models.OrchestrationRunning && out.AgentID != 0 && !out.Home.Archived &&
		len(out.Notes) > 0 && out.Today < out.Cap
	return out, nil
}

// SetHome gives a plan its home conversation. Only the Owner's desktop calls
// it: a caller that acts for an agent is refused.
func (s *service) SetHome(ctx context.Context, home api.SetHome) (api.Document, error) {
	if models.ActorFrom(ctx) != models.ActorHuman {
		return api.Document{}, erp.Forbidden
	}
	s.dispatching.Lock()
	err := s.cfg.Store.SetPlanHome(ctx, home)
	s.dispatching.Unlock()
	var refused store.HomeRefusedError
	if errors.As(err, &refused) {
		return api.Document{}, erp.Invalidf("%s", refused.Reason)
	}
	if errors.Is(err, store.ErrStale) {
		return api.Document{}, erp.Conflictf("the plan changed since you read it; try again")
	}
	if err != nil {
		return api.Document{}, s.storeError(err, "Store.SetPlanHome")
	}
	s.changed(home.DocumentID)
	// A plan that lost its home gets the notes of its current state there.
	s.enqueue(home.DocumentID)
	return s.Get(ctx, home.DocumentID, 0)
}

// HomeOptions lists where a plan's home can be.
func (s *service) HomeOptions(ctx context.Context, id int64) (api.HomeOptions, error) {
	options, err := s.cfg.Store.PlanHomeOptions(ctx, id)
	return options, s.storeError(err, "Store.PlanHomeOptions")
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
