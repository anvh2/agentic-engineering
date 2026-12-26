package document

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	api "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// planInConversation creates an approved plan from a Lead conversation with
// two linked issues, the second waiting for the first.
func planInConversation(t *testing.T, f *fixture) (api.Document, int64, int64, int64) {
	t.Helper()
	ctx := context.Background()
	project := f.project
	conversation, err := f.store.CreateConversation(ctx, models.Conversation{Type: models.ConversationTypeAgent, RefID: strconv.FormatInt(f.dev, 10), ProjectID: &project})
	if err != nil {
		t.Fatal(err)
	}
	created, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: models.DocumentTypePlan, Title: "Retry", Content: "# Retry", Author: agentAuthor, ConversationID: conversation.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.service.Approve(ctx, created.ID, 1); err != nil {
		t.Fatal(err)
	}
	first, second := f.issue("schema", true), f.issue("api", true)
	for _, link := range []api.IssueLink{{DocumentID: created.ID, IssueID: first}, {DocumentID: created.ID, IssueID: second, DependsOn: []int64{first}}} {
		if err := f.service.LinkIssue(ctx, link); err != nil {
			t.Fatal(err)
		}
	}
	f.awaitStart(first)
	return created, conversation.ID, first, second
}

func (f *fixture) view(issueID int64, e executionapi.Execution) {
	f.executions.mu.Lock()
	if f.executions.views == nil {
		f.executions.views = map[int64]executionapi.Execution{}
	}
	e.ID, e.IssueID = issueID*10, issueID
	f.executions.views[issueID] = e
	f.executions.mu.Unlock()
}

// awaitNotes waits until the plan has n notes its Lead was not given.
func awaitNotes(t *testing.T, s Service, id int64, n int) api.FollowUp {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := s.FollowUp(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Notes) == n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("notes = %+v, want %d", got.Notes, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAReviewedIssueWritesOneNoteAndAFollowUpIsDueOnlyWhenTheOwnerTurnedThemOn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan, conversation, first, _ := planInConversation(t, f)
	approved := executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseInReview, Metadata: models.ExecutionMetadata{Verdict: models.ReviewVerdictApproved, ReviewRounds: 2}}}
	f.view(first, approved)
	f.service.IssueChanged(first)
	f.service.IssueChanged(first)
	got := awaitNotes(t, f.service, plan.ID, 1)
	note := got.Notes[0]
	if note.Kind != "reviewed" || !strings.Contains(note.Text, "passed independent review (round 2)") || !strings.Contains(note.Text, "--after-review") {
		t.Fatalf("note = %+v", note)
	}
	if got.Due || got.State != models.FollowUpsOff || got.ConversationID != conversation || got.AgentID != f.dev {
		t.Fatalf("follow-ups off: %+v", got)
	}
	// A restart (a second service on the same store) writes nothing twice.
	again := f.open()
	again.IssueChanged(first)
	time.Sleep(200 * time.Millisecond)
	awaitNotes(t, again, plan.ID, 1)

	if _, err := f.service.SetFollowUps(ctx, plan.ID, models.FollowUpsOn); err != nil {
		t.Fatal(err)
	}
	due, err := f.service.DueFollowUps(ctx)
	if err != nil || len(due) != 1 || due[0].DocumentID != plan.ID || len(due[0].Notes) != 1 {
		t.Fatalf("due = %+v, %v", due, err)
	}
	if _, err := f.service.Orchestrate(ctx, plan.ID, models.OrchestrationPaused); err != nil {
		t.Fatal(err)
	}
	if due, _ := f.service.DueFollowUps(ctx); len(due) != 0 {
		t.Fatalf("a paused plan has follow-ups due: %+v", due)
	}
}

func TestCarriedNotesAreNotDueAgainAndTheDailyCapHoldsFollowUps(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	plan, conversation, first, second := planInConversation(t, f)
	if _, err := f.service.SetFollowUps(ctx, plan.ID, models.FollowUpsOn); err != nil {
		t.Fatal(err)
	}
	f.view(first, executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseFailed}, Attempt: 2, AttemptsLeft: 1})
	f.service.IssueChanged(first)
	got := awaitNotes(t, f.service, plan.ID, 1)
	if got.Notes[0].Kind != "failed" || !strings.Contains(got.Notes[0].Text, "attempt 2, 1 left") {
		t.Fatalf("failed note = %+v", got.Notes[0])
	}
	carry := func(automatic bool, keys ...string) {
		entry := models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeHuman, Sender: models.UsernameHuman, Content: "follow up",
			Metadata: models.MessageMetadata{FollowUp: &models.MessageFollowUp{Plan: plan.Key, Automatic: automatic, Carries: keys}}}
		if err := f.store.AppendChatMessages(ctx, conversation, []collaborationapi.ChatEntry{{Message: entry}}); err != nil {
			t.Fatal(err)
		}
	}
	// A follow-up turn that ends on a provider limit did not act on its
	// notes: they stay due (it still counts against the day's cap).
	carry(true, got.Notes[0].Key)
	limitReply := models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "lead",
		Metadata: models.MessageMetadata{Error: "You've hit your 5-hour limit · resets 4:50am"}}
	if err := f.store.AppendChatMessages(ctx, conversation, []collaborationapi.ChatEntry{{Message: limitReply}}); err != nil {
		t.Fatal(err)
	}
	if failed := awaitNotes(t, f.service, plan.ID, 1); !failed.Due || failed.Today != 1 {
		t.Fatalf("after a failed follow-up: %+v", failed)
	}
	carry(true, got.Notes[0].Key)
	if after := awaitNotes(t, f.service, plan.ID, 0); after.Due || after.Today != 2 {
		t.Fatalf("after the follow-up: %+v", after)
	}
	// The cap counts automatic turns only; the Owner's own messages do not.
	carry(false)
	for range FollowUpCap - 2 {
		carry(true)
	}
	f.view(second, executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseStopped, Metadata: models.ExecutionMetadata{Cause: models.ExecutionCauseShutdown}}, Attempt: 1})
	f.service.IssueChanged(second)
	capped := awaitNotes(t, f.service, plan.ID, 1)
	if capped.Today != FollowUpCap || capped.Due || !strings.Contains(capped.Notes[0].Text, "application shutdown") || !strings.Contains(capped.Notes[0].Text, "--continue") {
		t.Fatalf("capped = %+v", capped)
	}
}

var ownerContext = models.WithActor(context.Background(), models.ActorHuman)

// lead adds an active agent with the Lead role.
func (f *fixture) lead() int64 {
	f.t.Helper()
	ctx := context.Background()
	role, err := f.store.SaveRole(ctx, models.Role{Name: "Lead", Instructions: "lead", Status: models.RoleStatusActive})
	if err != nil {
		f.t.Fatal(err)
	}
	id, err := f.store.SaveAgent(ctx, models.Agent{Username: "alex", Name: "Alex", RoleID: role, Status: models.AgentStatusActive, Harness: models.HarnessClaude})
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *fixture) conversation(agent int64) int64 {
	f.t.Helper()
	project := f.project
	conversation, err := f.store.CreateConversation(context.Background(), models.Conversation{Type: models.ConversationTypeAgent, RefID: strconv.FormatInt(agent, 10), ProjectID: &project})
	if err != nil {
		f.t.Fatal(err)
	}
	return conversation.ID
}

// sqlHome writes a plan's home directly: the states of data written before a
// home belonged to one plan, which no operation produces any more.
func (f *fixture) sqlHome(documentID, conversation int64) {
	f.t.Helper()
	db, err := sql.Open("sqlite", "file:"+f.path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		f.t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), `UPDATE documents SET conversation_id = ? WHERE id = ?`, conversation, documentID); err != nil {
		f.t.Fatal(err)
	}
}

// linkedPlan creates an approved plan from conversation with n issues.
func (f *fixture) linkedPlan(conversation int64, title string, n int) (api.Document, []int64) {
	f.t.Helper()
	ctx := context.Background()
	created, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: models.DocumentTypePlan, Title: title, Content: "# " + title, Author: agentAuthor, ConversationID: conversation})
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.service.Approve(ctx, created.ID, 1); err != nil {
		f.t.Fatal(err)
	}
	var issues []int64
	for i := range n {
		issue := f.issue(title+" "+strconv.Itoa(i), false)
		if err := f.service.LinkIssue(ctx, api.IssueLink{DocumentID: created.ID, IssueID: issue}); err != nil {
			f.t.Fatal(err)
		}
		issues = append(issues, issue)
	}
	return created, issues
}

// move is the Owner giving the plan a home: a new one with its Lead when
// conversation is zero.
func (f *fixture) move(id, conversation int64) api.Document {
	f.t.Helper()
	current, err := f.service.Get(ownerContext, id, 0)
	if err != nil {
		f.t.Fatal(err)
	}
	moved, err := f.service.SetHome(ownerContext, api.SetHome{DocumentID: id, Version: current.Version, ConversationID: conversation})
	if err != nil {
		f.t.Fatal(err)
	}
	return moved
}

// prompt stores a prompt that carried notes, and the reply that followed it.
func (f *fixture) prompt(conversation int64, plan string, automatic bool, replyError string, keys ...string) {
	f.t.Helper()
	entries := []collaborationapi.ChatEntry{
		{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeHuman, Sender: models.UsernameHuman, Content: "go",
			Metadata: models.MessageMetadata{FollowUp: &models.MessageFollowUp{Plan: plan, Automatic: automatic, Carries: keys}}}},
		{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "alex", Metadata: models.MessageMetadata{Error: replyError}}},
	}
	if err := f.store.AppendChatMessages(context.Background(), conversation, entries); err != nil {
		f.t.Fatal(err)
	}
}

// noteKeys lists the plan-event notes stored in a conversation.
func (f *fixture) noteKeys(conversation int64) []string {
	f.t.Helper()
	messages, err := f.store.ChatMessages(context.Background(), conversation, 200)
	if err != nil {
		f.t.Fatal(err)
	}
	var keys []string
	for _, message := range messages {
		if e := message.Metadata.PlanEvent; e != nil {
			keys = append(keys, e.Key)
		}
	}
	return keys
}

func failedExecution(attempt int) executionapi.Execution {
	return executionapi.Execution{Execution: models.Execution{Phase: models.ExecutionPhaseFailed}, Attempt: attempt, AttemptsLeft: 1}
}

func TestAMoveRepeatsNoNoteLosesNoneAndKeepsTheCap(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	lead := f.lead()
	first := f.conversation(lead)
	plan, issues := f.linkedPlan(first, "Retry", 3)
	if _, err := f.service.SetFollowUps(ctx, plan.ID, models.FollowUpsOn); err != nil {
		t.Fatal(err)
	}
	// One note given to the Lead, one still waiting.
	f.view(issues[0], failedExecution(1))
	f.service.IssueChanged(issues[0])
	given := awaitNotes(t, f.service, plan.ID, 1).Notes[0].Key
	f.prompt(first, plan.Key, true, "", given)
	f.view(issues[1], failedExecution(1))
	f.service.IssueChanged(issues[1])
	waiting := awaitNotes(t, f.service, plan.ID, 1).Notes[0].Key

	moved := f.move(plan.ID, 0)
	home := *moved.ConversationID
	got := awaitNotes(t, f.service, plan.ID, 1)
	if got.Notes[0].Key != waiting || got.Today != 1 || got.ConversationID != home || got.AgentID != lead || got.Home.ID != home || got.ProjectID != f.project || !got.Due {
		t.Fatalf("after the move: %+v", got)
	}
	// The plan is looked at again and writes nothing twice; its next event
	// arrives in the new home only.
	f.view(issues[2], failedExecution(1))
	f.service.IssueChanged(issues[2])
	next := awaitNotes(t, f.service, plan.ID, 2).Notes[1].Key
	if old := f.noteKeys(first); !slices.Equal(old, []string{given, waiting}) {
		t.Fatalf("notes in the old conversation = %v", old)
	}
	if fresh := f.noteKeys(home); !slices.Equal(fresh, []string{next}) {
		t.Fatalf("notes in the new conversation = %v", fresh)
	}
	due, err := f.service.DueFollowUps(ctx)
	if err != nil || len(due) != 1 || due[0].ConversationID != home {
		t.Fatalf("due = %+v, %v", due, err)
	}

	// A turn that failed in the new home returns its notes and counts.
	f.prompt(home, plan.Key, true, "usage limit reached", waiting, next)
	if got := awaitNotes(t, f.service, plan.ID, 2); got.Today != 2 {
		t.Fatalf("after a failed turn: %+v", got)
	}
	for range FollowUpCap - 2 {
		f.prompt(home, plan.Key, true, "")
	}
	// Moving back keeps the count of both conversations.
	f.move(plan.ID, first)
	back := awaitNotes(t, f.service, plan.ID, 2)
	if back.Today != FollowUpCap || back.Due || back.ConversationID != first {
		t.Fatalf("after moving back: %+v", back)
	}
	if len(f.executions.stopped) != 0 {
		t.Fatalf("a move stopped executions %v", f.executions.stopped)
	}
}

func TestPlansThatShareAConversationKeepTheirOwnNotes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	conversation := f.conversation(f.lead())
	older, olderIssues := f.linkedPlan(conversation, "Older", 1)
	newer, newerIssues := f.linkedPlan(conversation, "Newer", 1)
	f.sqlHome(newer.ID, conversation)
	f.view(olderIssues[0], failedExecution(1))
	f.service.IssueChanged(olderIssues[0])
	olderNote := awaitNotes(t, f.service, older.ID, 1).Notes[0]
	f.view(newerIssues[0], failedExecution(2))
	f.service.IssueChanged(newerIssues[0])
	newerNote := awaitNotes(t, f.service, newer.ID, 1).Notes[0]
	if olderNote.Key == newerNote.Key || !strings.HasPrefix(olderNote.Text, older.Key) || !strings.HasPrefix(newerNote.Text, newer.Key) {
		t.Fatalf("notes = %+v, %+v", olderNote, newerNote)
	}
	// One Owner message carries both, and names one plan.
	f.prompt(conversation, newer.Key, false, "", olderNote.Key, newerNote.Key)
	for _, plan := range []api.Document{older, newer} {
		got, err := f.service.FollowUp(ctx, plan.ID)
		if err != nil || len(got.Notes) != 0 || got.Today != 0 {
			t.Fatalf("%s after the Owner's message: %+v, %v", plan.Key, got, err)
		}
	}
}

func TestTheLeadOfAFollowUpComesFromTheHomeNotFromALink(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	lead := f.lead()
	plan, issues := f.linkedPlan(0, "Retry", 1)
	f.view(issues[0], failedExecution(1))
	if got, err := f.service.FollowUp(ctx, plan.ID); err != nil || got.ConversationID != 0 || got.AgentID != 0 || got.Due {
		t.Fatalf("a plan without a home: %+v, %v", got, err)
	}
	// No CONVERSATION link names this conversation.
	conversation := f.conversation(lead)
	f.sqlHome(plan.ID, conversation)
	if _, err := f.service.SetFollowUps(ctx, plan.ID, models.FollowUpsOn); err != nil {
		t.Fatal(err)
	}
	f.service.IssueChanged(issues[0])
	if got := awaitNotes(t, f.service, plan.ID, 1); got.AgentID != lead || got.ConversationID != conversation || !got.Due {
		t.Fatalf("a home without a link: %+v", got)
	}
}

func TestOnlyTheOwnerGivesAPlanAHome(t *testing.T) {
	f := newFixture(t)
	lead := f.lead()
	first := f.conversation(lead)
	plan, _ := f.linkedPlan(first, "Retry", 0)
	current, err := f.service.Get(ownerContext, plan.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	agent := models.WithActor(context.Background(), models.ActorRuntime)
	if _, err := f.service.SetHome(agent, api.SetHome{DocumentID: plan.ID, Version: current.Version, AgentID: lead}); !errors.Is(err, erp.Forbidden) {
		t.Fatalf("an agent's move: %v", err)
	}
	if _, err := f.service.SetHome(ownerContext, api.SetHome{DocumentID: plan.ID, Version: current.Version - 1, AgentID: lead}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("a stale version: %v", err)
	}
	if _, err := f.service.SetHome(ownerContext, api.SetHome{DocumentID: plan.ID, Version: current.Version, AgentID: f.dev}); !errors.Is(err, erp.InvalidArgument) || !strings.Contains(err.Error(), "not an active Lead") {
		t.Fatalf("a Developer's conversation: %v", err)
	}
	after, err := f.service.Get(ownerContext, plan.ID, 0)
	if err != nil || after.Version != current.Version || *after.ConversationID != first {
		t.Fatalf("a refused move changed the plan: %+v, %v", after.Document, err)
	}
	options, err := f.service.HomeOptions(ownerContext, plan.ID)
	if err != nil || len(options.Leads) != 1 || options.Leads[0].ID != lead {
		t.Fatalf("options = %+v, %v", options, err)
	}
}

func TestEventsTheLeadNeedsNoNoteFor(t *testing.T) {
	plan := models.Document{UID: "p", Key: "AEP-PLAN-1"}
	issue := func(status models.IssueStatus) workapi.Issue {
		return workapi.Issue{Issue: models.Issue{ID: 4, Key: "AEP-4", Status: status}}
	}
	for name, e := range map[string]executionapi.Execution{
		"never started":         {},
		"running":               {Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseRunning}, Active: true},
		"in review, no verdict": {Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseInReview}},
		"stopped by a person":   {Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseStopped, Metadata: models.ExecutionMetadata{Cause: models.ExecutionCauseOwnerStop}}},
	} {
		if event, ok := eventOf(plan, (issue(models.IssueStatusInProgress)), e); ok {
			t.Errorf("%s: event %+v", name, event)
		}
	}
	if event, ok := eventOf(plan, (issue(models.IssueStatusDone)), executionapi.Execution{}); !ok || event.kind != "accepted" {
		t.Errorf("done issue: %+v, %v", event, ok)
	}
	escalated := executionapi.Execution{Execution: models.Execution{ID: 1, Phase: models.ExecutionPhaseStopped, Metadata: models.ExecutionMetadata{Cause: models.ExecutionCauseEscalation}}}
	if event, ok := eventOf(plan, (issue(models.IssueStatusInProgress)), escalated); !ok || !strings.Contains(event.text, "Director's decision") {
		t.Errorf("escalation: %+v, %v", event, ok)
	}
}
