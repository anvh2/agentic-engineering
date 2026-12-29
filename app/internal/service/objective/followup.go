package objective

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	// FollowUpCap bounds the automatic Lead turns of one objective in a
	// rolling day (ADR-024).
	FollowUpCap = 12
	// followUpWindow is the rolling window of FollowUpCap.
	followUpWindow = 24 * time.Hour
	// noteLimit bounds the notes, and the carriers, read per objective.
	noteLimit = 400
)

// event is something that happened to a planned issue that needs the Lead's
// judgement. key is stable for it, so it is recorded once.
type event struct {
	key, issue, kind, text string
}

// eventOf names the event a planned issue is in, if any. The text is all the
// Lead gets: the work itself stays in the issue's own sessions.
func eventOf(objective api.Objective, issue api.Issue, current executionapi.Execution) (event, bool) {
	base := fmt.Sprintf("%s:%d", objective.UID, issue.ID)
	if issue.Status == models.IssueStatusDone {
		return event{key: base + ":done", issue: issue.Key, kind: "accepted", text: issue.Key + " was accepted by the Director. Antra reconciles dependencies automatically; no Lead action is required for this event alone."}, true
	}
	if current.ID == 0 || current.Active {
		return event{}, false
	}
	// The attempt and the review round are part of the key: work that is
	// continued and fails or passes review again is a new event.
	at := fmt.Sprintf("%s:%d:%d", base, current.ID, current.Attempt)
	if current.Phase == models.ExecutionPhaseInReview && issue.Reviewed && !issue.Integrated {
		text := fmt.Sprintf("%s passed independent review (round %d). Integrate the reviewed change, then run `antra issue integrate %s`: the issues that wait for it start once Antra finds the whole change in the branch.",
			issue.Key, current.Metadata.ReviewRounds, issue.Key)
		key := fmt.Sprintf("%s:reviewed:%d", at, current.Metadata.ReviewRounds)
		return event{key: key, issue: issue.Key, kind: "reviewed", text: text}, true
	}
	cause := current.Metadata.Cause
	if !halted(current.Phase) || cause == models.ExecutionCauseOwnerStop {
		return event{}, false
	}
	if _, resumes := resumeAt(objective, current); resumes && objective.Orchestration == models.OrchestrationRunning {
		return event{}, false
	}
	if current.Phase == models.ExecutionPhaseFailed && cause == "" {
		text := fmt.Sprintf("%s failed (attempt %d, %d left). Read `antra issue conversation %s`, then continue, reassign or ask the Owner.", issue.Key, current.Attempt, current.AttemptsLeft, issue.Key)
		return event{key: at + ":failed", issue: issue.Key, kind: "failed", text: text}, true
	}
	reason := strings.ToLower(strings.ReplaceAll(string(cause), "_", " "))
	if reason == "" {
		reason = strings.ToLower(string(current.Phase))
	}
	text := fmt.Sprintf("%s stopped: %s (attempt %d). %s", issue.Key, reason, current.Attempt, nextStep(issue.Key, cause))
	return event{key: at + ":" + reason, issue: issue.Key, kind: "stopped", text: text}, true
}

func nextStep(issue string, cause models.ExecutionCause) string {
	switch cause {
	case models.ExecutionCauseEscalation:
		return "It waits for the Director's decision; tell the Owner what is needed."
	case models.ExecutionCauseBudget:
		return "The budget stopped it; the Owner decides whether to continue."
	case models.ExecutionCauseProviderLimit, models.ExecutionCauseProviderError:
		return "The provider still refuses it; tell the Owner, who decides when to continue."
	default:
		return fmt.Sprintf("Continue it with `antra issue start %s --continue` when the cause is cleared.", issue)
	}
}

// observe writes a note in the primary conversation for each planned issue
// that is in an event, and one when all of them are finished; issues planned
// after that are a new completion. A note already written, in any
// conversation, is not written again.
func (s *Service) observe(ctx context.Context, objective api.Objective, current map[int64]executionapi.Execution) {
	if objective.ConversationID == nil {
		return
	}
	wrote, planned := false, 0
	for _, issue := range objective.Issues {
		if !issue.Planned {
			continue
		}
		planned++
		if happened, ok := eventOf(objective, issue, current[issue.ID]); ok {
			wrote = s.note(ctx, objective, happened) || wrote
		}
	}
	if objective.Stage == api.StageDeliveryReview {
		finished := event{
			key:  fmt.Sprintf("%s:completed:%d", objective.UID, planned),
			kind: "completed",
			text: "Every planned issue passed review. Verify the integrated result and write the delivery report, so the Owner can accept the objective.",
		}
		wrote = s.note(ctx, objective, finished) || wrote
	}
	if wrote {
		s.changed(objective.ID)
	}
}

func (s *Service) note(ctx context.Context, objective api.Objective, happened event) bool {
	logger := s.log.WithName("Service.note").WithValues("objective_id", objective.ID, "key", happened.key)
	metadata := models.MessageMetadata{ObjectiveEvent: &models.MessageObjectiveEvent{Key: happened.key, Issue: happened.issue, Kind: happened.kind}}
	message := models.Message{
		Type:       models.MessageTypeText,
		SenderType: models.SenderTypeSystem,
		Sender:     models.UsernameSystem,
		Content:    objective.Key + ": " + happened.text,
		Metadata:   metadata,
	}
	written, err := s.store.RecordNote(ctx, objective.ID, message)
	if err != nil {
		logger.Error(err, "Store.RecordNote")
		return false
	}
	return written
}

// SetFollowUps turns the Lead's follow-ups on or off, or holds them after a
// provider limit. Only the Owner's desktop does it.
func (s *Service) SetFollowUps(ctx context.Context, id int64, state models.FollowUps, by api.By) (api.Objective, error) {
	logger := s.log.WithName("Service.SetFollowUps").WithValues("objective_id", id)
	if by.Actor != models.ActorHuman {
		return api.Objective{}, erp.Forbidden
	}
	if state != models.FollowUpsOn && state != models.FollowUpsOff && state != models.FollowUpsHeld {
		return api.Objective{}, erp.Invalidf("unknown follow-up state %q", state)
	}
	err := s.store.SetFollowUps(ctx, id, state, by)
	if errors.Is(err, store.ErrMissing) {
		return api.Objective{}, erp.NotFound
	}
	if errors.Is(err, store.ErrStale) {
		return api.Objective{}, erp.Conflictf("only follow-ups that are on can be held")
	}
	if err != nil {
		logger.Error(err, "Store.SetFollowUps")
		return api.Objective{}, erp.Internal
	}
	s.changed(id)
	return s.Get(ctx, id)
}

// FollowUp is where an objective's follow-ups stand: its conversation, the
// notes its Lead has not been given yet, how many automatic turns ran in the
// last day, and whether one is due now. Notes, carried notes and the cap are
// the objective's, in whichever conversation they were stored.
func (s *Service) FollowUp(ctx context.Context, id int64) (api.FollowUp, error) {
	logger := s.log.WithName("Service.FollowUp").WithValues("objective_id", id)
	objective, err := s.Get(ctx, id)
	if err != nil {
		return api.FollowUp{}, err
	}
	carriers, err := s.store.NoteCarriers(ctx, objective.UID, noteLimit)
	if err != nil {
		logger.Error(err, "Store.NoteCarriers")
		return api.FollowUp{}, erp.Internal
	}
	messages, err := s.store.ObjectiveNotes(ctx, objective.UID, noteLimit)
	if err != nil {
		logger.Error(err, "Store.ObjectiveNotes")
		return api.FollowUp{}, erp.Internal
	}
	conversation := objective.Conversation
	out := api.FollowUp{
		ObjectiveID:    id,
		Objective:      objective.Key,
		Conversation:   conversation,
		State:          objective.FollowUps,
		Orchestration:  objective.Orchestration,
		ProjectID:      conversation.ProjectID,
		ConversationID: conversation.ID,
		AgentID:        conversation.AgentID,
		Notes:          []api.Note{},
		Cap:            FollowUpCap,
	}
	carried := map[string]bool{}
	since := time.Now().Add(-followUpWindow)
	for _, carrier := range carriers {
		if carrier.FollowUp.Automatic && carrier.At.After(since) {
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
	for _, message := range messages {
		if noted := message.Metadata.ObjectiveEvent; noted != nil && !carried[noted.Key] {
			note := api.Note{
				Key:   noted.Key,
				Issue: noted.Issue,
				Kind:  noted.Kind,
				Text:  message.Content,
				At:    message.CreatedAt,
			}
			out.Notes = append(out.Notes, note)
		}
	}
	out.Due = out.State == models.FollowUpsOn && out.Orchestration == models.OrchestrationRunning && out.AgentID != 0 && !conversation.Archived &&
		slices.ContainsFunc(out.Notes, actionableLeadNote) && out.Today < out.Cap
	return out, nil
}

// Accepted-issue notes remain visible and can travel with the next actionable
// follow-up, but must not consume an automatic model turn by themselves.
// Unknown note kinds stay actionable for compatibility with older records.
func actionableLeadNote(note api.Note) bool {
	return note.Kind != "accepted"
}

// DueFollowUps lists the running objectives whose Lead has a follow-up due.
func (s *Service) DueFollowUps(ctx context.Context) ([]api.FollowUp, error) {
	logger := s.log.WithName("Service.DueFollowUps")
	objectives, err := s.store.RunningObjectives(ctx)
	if err != nil {
		logger.Error(err, "Store.RunningObjectives")
		return nil, erp.Internal
	}
	var due []api.FollowUp
	for _, objective := range objectives {
		if objective.FollowUps != models.FollowUpsOn {
			continue
		}
		followUp, err := s.FollowUp(ctx, objective.ID)
		if err != nil {
			return nil, err
		}
		if followUp.Due {
			due = append(due, followUp)
		}
	}
	return due, nil
}
