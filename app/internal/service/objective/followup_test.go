package objective

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func (f *fixture) conversation(agent int64) int64 {
	f.t.Helper()
	project := f.project
	created, err := f.db.CreateConversation(context.Background(), models.Conversation{Type: models.ConversationTypeAgent, RefID: strconv.FormatInt(agent, 10), ProjectID: &project})
	if err != nil {
		f.t.Fatal(err)
	}
	return created.ID
}

func (f *fixture) followUp(objective int64) api.FollowUp {
	f.t.Helper()
	f.settle()
	got, err := f.service.FollowUp(context.Background(), objective)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// wantNotes checks how many notes the Lead was not given yet.
func (f *fixture) wantNotes(objective int64, want int) api.FollowUp {
	f.t.Helper()
	got := f.followUp(objective)
	if len(got.Notes) != want {
		f.t.Fatalf("notes = %+v, want %d", got.Notes, want)
	}
	return got
}

// planned approves an objective from conversation with n started issues.
func (f *fixture) planned(title string, conversation int64, n int) (api.Objective, []int64) {
	f.t.Helper()
	objective := f.approved(title, conversation)
	var issues []int64
	for i := range n {
		issue := f.issue(title + " " + strconv.Itoa(i))
		f.plan(objective.ID, issue)
		issues = append(issues, issue)
	}
	f.settle()
	return objective, issues
}

func (f *fixture) fail(issue int64) {
	f.t.Helper()
	f.work(issue, models.ExecutionPhaseFailed, func(*models.ExecutionMetadata) {})
}

// prompt stores a prompt that carried notes, and the reply that followed it.
func (f *fixture) prompt(conversation int64, objective string, automatic bool, replyError string, keys ...string) {
	f.t.Helper()
	prompt := models.Message{
		Type:       models.MessageTypeText,
		SenderType: models.SenderTypeHuman,
		Sender:     models.UsernameHuman,
		Content:    "go",
		Metadata:   models.MessageMetadata{FollowUp: &models.MessageFollowUp{Objective: objective, Automatic: automatic, Carries: keys}},
	}
	reply := models.Message{
		Type:       models.MessageTypeText,
		SenderType: models.SenderTypeAgent,
		Sender:     "alex",
		Metadata:   models.MessageMetadata{Error: replyError},
	}
	if err := f.db.AppendChatMessages(context.Background(), conversation, []collaborationapi.ChatEntry{{Message: prompt}, {Message: reply}}); err != nil {
		f.t.Fatal(err)
	}
}

// noteKeys lists the objective notes stored in a conversation.
func (f *fixture) noteKeys(conversation int64) []string {
	f.t.Helper()
	messages, err := f.db.ChatMessages(context.Background(), conversation, 200)
	if err != nil {
		f.t.Fatal(err)
	}
	var keys []string
	for _, message := range messages {
		if noted := message.Metadata.ObjectiveEvent; noted != nil {
			keys = append(keys, noted.Key)
		}
	}
	return keys
}

func TestAReviewedIssueWritesOneNoteAndItsFollowUpIsDueWithoutASwitch(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	conversation := f.conversation(f.lead)
	objective, issues := f.planned("Retry", conversation, 2)
	f.review(issues[0])
	f.service.IssueChanged(issues[0])
	got := f.wantNotes(objective.ID, 1)
	note := got.Notes[0]
	if note.Kind != "reviewed" || !strings.Contains(note.Text, "passed independent review (round 2)") || !strings.Contains(note.Text, "antra issue integrate AEP-1") {
		t.Fatalf("note = %+v", note)
	}
	if !got.Due || got.State != models.FollowUpsOn || got.ConversationID != conversation || got.AgentID != f.lead {
		t.Fatalf("follow-up = %+v", got)
	}
	// A restart writes nothing twice.
	f.service.Close()
	f.open()
	f.service.IssueChanged(issues[0])
	f.wantNotes(objective.ID, 1)

	if due, err := f.service.DueFollowUps(ctx); err != nil || len(due) != 1 || due[0].ObjectiveID != objective.ID {
		t.Fatalf("due = %+v, %v", due, err)
	}
	if _, err := f.service.SetFollowUps(ctx, objective.ID, models.FollowUpsOff, byOwner); err != nil {
		t.Fatal(err)
	}
	if due, err := f.service.DueFollowUps(ctx); err != nil || len(due) != 0 {
		t.Fatalf("follow-ups the Owner turned off are due: %+v, %v", due, err)
	}
	if _, err := f.service.SetFollowUps(ctx, objective.ID, models.FollowUpsOn, byOwner); err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Orchestrate(ctx, objective.ID, models.OrchestrationPaused, byOwner); err != nil {
		t.Fatal(err)
	}
	if due, err := f.service.DueFollowUps(ctx); err != nil || len(due) != 0 {
		t.Fatalf("a paused objective has follow-ups due: %+v, %v", due, err)
	}
}

func TestCarriedNotesAreNotDueAgainAndTheDailyCapHoldsFollowUps(t *testing.T) {
	f := newFixture(t)
	conversation := f.conversation(f.lead)
	objective, issues := f.planned("Retry", conversation, 2)
	f.fail(issues[0])
	got := f.wantNotes(objective.ID, 1)
	if got.Notes[0].Kind != "failed" || !strings.Contains(got.Notes[0].Text, "attempt 1, 1 left") {
		t.Fatalf("failed note = %+v", got.Notes[0])
	}
	// A turn that ends on a provider limit did not act on its notes: they stay
	// due, and it still counts against the day's cap.
	f.prompt(conversation, objective.Key, true, "You've hit your 5-hour limit", got.Notes[0].Key)
	if failed := f.wantNotes(objective.ID, 1); !failed.Due || failed.Today != 1 {
		t.Fatalf("after a failed follow-up: %+v", failed)
	}
	f.prompt(conversation, objective.Key, true, "", got.Notes[0].Key)
	if after := f.wantNotes(objective.ID, 0); after.Due || after.Today != 2 {
		t.Fatalf("after the follow-up: %+v", after)
	}
	// The cap counts automatic turns only; the Owner's own messages do not.
	f.prompt(conversation, objective.Key, false, "", got.Notes[0].Key)
	for range FollowUpCap - 2 {
		f.prompt(conversation, objective.Key, true, "", got.Notes[0].Key)
	}
	f.work(issues[1], models.ExecutionPhaseStopped, func(metadata *models.ExecutionMetadata) { metadata.Cause = models.ExecutionCauseTurnLimit })
	capped := f.wantNotes(objective.ID, 1)
	if capped.Today != FollowUpCap || capped.Due || !strings.Contains(capped.Notes[0].Text, "turn limit") || !strings.Contains(capped.Notes[0].Text, "--continue") {
		t.Fatalf("capped = %+v", capped)
	}
}

func TestWorkThatIsContinuedAndEndsAgainIsANewEvent(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective, issues := f.planned("Retry", f.conversation(f.lead), 2)
	f.fail(issues[0])
	f.wantNotes(objective.ID, 1)
	if _, err := f.executions.Start(ctx, executionapi.StartRequest{IssueID: issues[0], Key: "continued by the lead"}); err != nil {
		t.Fatal(err)
	}
	f.fail(issues[0])
	if got := f.wantNotes(objective.ID, 2); !strings.Contains(got.Notes[1].Text, "attempt 2") {
		t.Fatalf("second note = %+v", got.Notes[1])
	}
	f.review(issues[0])
	f.wantNotes(objective.ID, 3)
	f.work(issues[0], models.ExecutionPhaseInReview, func(metadata *models.ExecutionMetadata) { metadata.ReviewRounds = 3 })
	if got := f.wantNotes(objective.ID, 4); !strings.Contains(got.Notes[3].Text, "round 3") {
		t.Fatalf("fourth note = %+v", got.Notes[3])
	}
}

func TestIssuesPlannedAfterACompletionAreANewCompletion(t *testing.T) {
	f := newFixture(t)
	objective, issues := f.planned("Grow", f.conversation(f.lead), 1)
	completions := func() int {
		found := 0
		for _, note := range f.followUp(objective.ID).Notes {
			if note.Kind == "completed" {
				found++
			}
		}
		return found
	}
	f.review(issues[0])
	f.service.IssueChanged(issues[0])
	f.settle()
	if got := completions(); got != 1 {
		t.Fatalf("completions after the only issue = %d, want 1", got)
	}
	added := f.issue("Grow later")
	f.plan(objective.ID, added)
	f.settle()
	if got := completions(); got != 1 {
		t.Fatalf("completions with open work = %d, want 1", got)
	}
	f.review(added)
	if got := completions(); got != 2 {
		t.Fatalf("completions after the added issue = %d, want 2", got)
	}
}

func TestAnotherConversationRepeatsNoNoteLosesNoneAndKeepsTheCap(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	first := f.conversation(f.lead)
	objective, issues := f.planned("Retry", first, 3)
	move := func(conversation int64) int64 {
		t.Helper()
		set := api.SetConversation{ObjectiveID: objective.ID, Version: f.get(objective.ID).Version, ConversationID: conversation, By: byOwner}
		moved, err := f.service.SetConversation(ctx, set)
		if err != nil {
			t.Fatal(err)
		}
		return *moved.ConversationID
	}
	f.fail(issues[0])
	given := f.wantNotes(objective.ID, 1).Notes[0].Key
	f.prompt(first, objective.Key, true, "", given)
	f.fail(issues[1])
	waiting := f.wantNotes(objective.ID, 1).Notes[0].Key

	second := move(0)
	got := f.wantNotes(objective.ID, 1)
	if got.Notes[0].Key != waiting || got.Today != 1 || got.ConversationID != second || second == first || got.AgentID != f.lead || !got.Due {
		t.Fatalf("after the move: %+v", got)
	}
	f.fail(issues[2])
	next := f.wantNotes(objective.ID, 2).Notes[1].Key
	if old := f.noteKeys(first); !slices.Equal(old, []string{given, waiting}) {
		t.Fatalf("notes in the old conversation = %v", old)
	}
	if fresh := f.noteKeys(second); !slices.Equal(fresh, []string{next}) {
		t.Fatalf("notes in the new conversation = %v", fresh)
	}
	f.prompt(second, objective.Key, true, "usage limit reached", waiting, next)
	for range FollowUpCap - 2 {
		f.prompt(second, objective.Key, true, "", given)
	}
	move(first)
	if back := f.wantNotes(objective.ID, 2); back.Today != FollowUpCap || back.Due || back.ConversationID != first {
		t.Fatalf("after moving back: %+v", back)
	}
	if len(f.executions.stopped) != 0 {
		t.Fatalf("a move stopped executions %v", f.executions.stopped)
	}
}

func TestAnObjectiveWithoutAConversationGetsItsNotesWhenItHasOne(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	objective, issues := f.planned("Retry", 0, 1)
	f.fail(issues[0])
	if got := f.wantNotes(objective.ID, 0); got.ConversationID != 0 || got.AgentID != 0 || got.Due {
		t.Fatalf("without a conversation: %+v", got)
	}
	conversation := f.conversation(f.lead)
	set := api.SetConversation{ObjectiveID: objective.ID, Version: f.get(objective.ID).Version, ConversationID: conversation, By: byOwner}
	if _, err := f.service.SetConversation(ctx, set); err != nil {
		t.Fatal(err)
	}
	if got := f.wantNotes(objective.ID, 1); got.ConversationID != conversation || !got.Due {
		t.Fatalf("with one: %+v", got)
	}
}

// The Lead learns outcomes, not histories: what its conversation grows by per
// issue does not depend on how much the issue's own sessions did.
func TestTheLeadsContextDoesNotGrowWithTheWorkOfTheIssues(t *testing.T) {
	f := newFixture(t)
	conversation := f.conversation(f.lead)
	objective, issues := f.planned("Retry", conversation, 6)
	long := strings.Repeat("tool output of the child session\n", 4000)
	for i, issue := range issues {
		f.work(issue, models.ExecutionPhaseFailed, func(metadata *models.ExecutionMetadata) {
			if i%2 == 1 {
				metadata.Detail, metadata.Error, metadata.Submission, metadata.Request.Description = long, long, long, long
			}
		})
	}
	const noteBudget = 400
	for _, note := range f.wantNotes(objective.ID, len(issues)).Notes {
		if len(note.Text) > noteBudget || strings.Contains(note.Text, "tool output") {
			t.Errorf("the note of %s has %d bytes, want at most %d and no child output", note.Issue, len(note.Text), noteBudget)
		}
	}
	messages, err := f.db.ChatMessages(context.Background(), conversation, 200)
	if err != nil || len(messages) != len(issues) {
		t.Fatalf("the Lead's conversation has %d messages (%v), want one per issue", len(messages), err)
	}
}

func TestEventsTheLeadNeedsNoNoteFor(t *testing.T) {
	objective := api.Objective{Summary: api.Summary{Objective: models.Objective{UID: "o", Key: "AEP-OBJ-1", Orchestration: models.OrchestrationRunning}}}
	issue := api.Issue{ID: 4, Key: "AEP-4", Status: models.IssueStatusInProgress}
	execution := func(phase models.ExecutionPhase, cause models.ExecutionCause) executionapi.Execution {
		row := models.Execution{ID: 1, Phase: phase, Metadata: models.ExecutionMetadata{Cause: cause}}
		return executionapi.Execution{Execution: row, Active: phase == models.ExecutionPhaseRunning}
	}
	for name, current := range map[string]executionapi.Execution{
		"never started":         {},
		"running":               execution(models.ExecutionPhaseRunning, ""),
		"in review, no verdict": execution(models.ExecutionPhaseInReview, ""),
		"stopped by a person":   execution(models.ExecutionPhaseStopped, models.ExecutionCauseOwnerStop),
		"resumed by Antra":      execution(models.ExecutionPhaseStopped, models.ExecutionCauseShutdown),
		"refused by a provider": execution(models.ExecutionPhaseFailed, models.ExecutionCauseProviderLimit),
	} {
		if happened, ok := eventOf(objective, issue, current); ok {
			t.Errorf("%s: event %+v", name, happened)
		}
	}
	escalated := execution(models.ExecutionPhaseFailed, models.ExecutionCauseEscalation)
	if happened, ok := eventOf(objective, issue, escalated); !ok || !strings.Contains(happened.text, "Director's decision") {
		t.Errorf("escalation: %+v, %v", happened, ok)
	}
	issue.Status = models.IssueStatusDone
	if happened, ok := eventOf(objective, issue, executionapi.Execution{}); !ok || happened.kind != "accepted" {
		t.Errorf("done issue: %+v, %v", happened, ok)
	}
}

func TestActionableLeadNote(t *testing.T) {
	for _, kind := range []string{"accepted", "reviewed", "failed", "stopped", "completed", "legacy"} {
		if got := actionableLeadNote(api.Note{Kind: kind}); got != (kind != "accepted") {
			t.Errorf("note %s actionable = %t", kind, got)
		}
	}
}

func TestAcceptedNoteAloneDoesNotWakeLead(t *testing.T) {
	f := newFixture(t)
	objective, issues := f.planned("Follow-up efficiency", f.conversation(f.lead), 2)
	if !f.service.note(context.Background(), objective, event{
		key: objective.UID + ":fixture:accepted", issue: "AEP-1", kind: "accepted", text: "Accepted",
	}) {
		t.Fatal("accepted note not recorded")
	}
	if got := f.wantNotes(objective.ID, 1); got.Due {
		t.Fatalf("informational note woke Lead: %+v", got)
	}
	f.fail(issues[1])
	if got := f.wantNotes(objective.ID, 2); !got.Due {
		t.Fatalf("actionable note did not wake Lead: %+v", got)
	}
}
