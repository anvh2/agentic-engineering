package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"slices"
	"testing"
	"time"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const conversationIssue = "00000000-0000-4000-8000-000000000001"

type conversationFixture struct {
	db  *Store
	ctx context.Context
	at  time.Time
}

// newConversationFixture opens a store with one issue, an execution and its
// first objective.
func newConversationFixture(t *testing.T) *conversationFixture {
	t.Helper()
	ctx := context.Background()
	db, err := OpenStore(ctx, filepath.Join(t.TempDir(), "conversation.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	issue := workapi.Issue{
		ID:              conversationIssue,
		IssueKey:        "TEST",
		Project:         "test",
		Title:           "Fixture",
		Status:          workmodel.Todo,
		Priority:        workmodel.NoPriority,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	if err := db.SaveWorkingProjects(ctx, []projectapi.Project{{ID: "test", Name: "Fixture"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	f := &conversationFixture{db: db, ctx: ctx, at: time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)}
	cp := store.ExecutionCheckpoint{
		UID:         conversationExecutionUID,
		IssueUID:    issue.ID,
		ObjectiveID: "obj_1",
		Attempt:     1,
		Phase:       "PREPARING",
		Data:        []byte("{}"),
	}
	if err := db.SaveExecution(ctx, cp); err != nil {
		t.Fatal(err)
	}
	f.objective(t, "obj_1")
	return f
}

// objective gives the execution a generation with one participant, which is
// how a message finds the conversation of the execution that owns it.
func (f *conversationFixture) objective(t *testing.T, id string) {
	t.Helper()
	participant := runtimeapi.ParticipantDetail{
		ID:           "par_" + id,
		ObjectiveID:  id,
		ExecutionUID: conversationExecutionUID,
		Username:     "dev",
		Agent:        "CODEX",
		Role:         "Developer",
		Workdir:      "/work",
	}
	err := f.db.InsertParticipant(f.ctx, participant, f.at)
	if err != nil {
		t.Fatal(err)
	}
}

const conversationExecutionUID = "00000000-0000-4000-8000-000000000002"

// linkObjective checkpoints a fresh start that moves the execution to a new
// objective and attempt.
func (f *conversationFixture) linkObjective(t *testing.T, id string, attempt int) {
	t.Helper()
	executions, err := f.db.LoadExecutions(f.ctx)
	if err != nil || len(executions) != 1 {
		t.Fatalf("executions: %v %v", executions, err)
	}
	cp := executions[0]
	cp.ObjectiveID, cp.Attempt = id, attempt
	if err := f.db.SaveExecution(f.ctx, cp); err != nil {
		t.Fatal(err)
	}
}

// write stores a Director message of the issue conversation, written during
// the given attempt, and returns its error.
func (f *conversationFixture) write(objective, key, body string, attempt int) (int64, error) {
	f.at = f.at.Add(time.Second)
	return f.db.InsertMessage(f.ctx, store.MessageInsert{
		Message: collaborationapi.Message{
			ID:          "msg_" + objective + key,
			ObjectiveID: objective,
			From:        "human",
			Body:        body,
			CreatedAt:   f.at,
		},
		Digest:  body,
		Key:     key,
		Binding: &store.MessageBinding{IssueUID: conversationIssue, Attempt: attempt},
	})
}

func (f *conversationFixture) mustWrite(t *testing.T, objective, key, body string, attempt int) int64 {
	t.Helper()
	seq, err := f.write(objective, key, body, attempt)
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

func bodies(messages []collaborationapi.ConversationMessage) []string {
	out := make([]string, len(messages))
	for i, m := range messages {
		out[i] = m.Body
	}
	return out
}

func TestConversationPagesBoundedAttributedAndIdempotentAcrossObjectives(t *testing.T) {
	f := newConversationFixture(t)
	for _, body := range []string{"one", "two", "three"} {
		f.mustWrite(t, "obj_1", body, body, 1)
	}
	// A fresh start moves the execution to a second objective and attempt.
	f.objective(t, "obj_2")
	f.linkObjective(t, "obj_2", 2)

	// The request "one" already created its message in the first objective, so
	// the issue-wide index rejects a second one in the new objective, and the
	// replay lookup finds the original.
	if _, err := f.write("obj_2", "one", "one", 2); err == nil {
		t.Fatal("a replayed Director request created a second message")
	}
	original, err := f.db.FindIssueMessageReplay(f.ctx, conversationIssue, "one")
	if err != nil || original.ObjectiveID != "obj_1" || original.Body != "one" {
		t.Fatalf("replay lookup = %+v %v", original, err)
	}
	if _, err := f.db.FindIssueMessageReplay(f.ctx, conversationIssue, "never-sent"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("unknown request: %v", err)
	}
	for _, body := range []string{"four", "five"} {
		f.mustWrite(t, "obj_2", body, body, 2)
	}
	all, more, err := f.db.ConversationMessages(f.ctx, collaborationapi.ConversationQuery{IssueUID: conversationIssue, Limit: 100})
	if err != nil || more {
		t.Fatalf("all messages: %+v %v", all, err)
	}
	want := []string{"one", "two", "three", "four", "five"}
	if got := bodies(all); !slices.Equal(got, want) {
		t.Fatalf("conversation = %v, want %v", got, want)
	}
	if all[0].Attempt != 1 || all[0].RequestID != "one" || all[4].Attempt != 2 {
		t.Fatalf("attribution: %+v", all)
	}

	// Pages are bounded, ordered and walk the history without overlap.
	var walked []string
	var before int64
	for pages := 0; ; pages++ {
		page, more, err := f.db.ConversationMessages(f.ctx, collaborationapi.ConversationQuery{IssueUID: conversationIssue, BeforeSeq: before, Limit: 2})
		if err != nil || len(page) > 2 || pages > 3 {
			t.Fatalf("page %d: %+v %v", pages, page, err)
		}
		walked = append(bodies(page), walked...)
		if !more {
			break
		}
		before = page[0].Seq
	}
	if !slices.Equal(walked, want) {
		t.Fatalf("paged conversation = %v, want %v", walked, want)
	}

	second, _, err := f.db.ConversationMessages(f.ctx, collaborationapi.ConversationQuery{IssueUID: conversationIssue, Attempt: 2, Limit: 100})
	if err != nil || !slices.Equal(bodies(second), []string{"four", "five"}) {
		t.Fatalf("attempt 2: %+v %v", second, err)
	}
	attempts, err := f.db.ConversationAttempts(f.ctx, conversationIssue)
	if err != nil || len(attempts) != 2 || attempts[0].Messages != 3 || attempts[1].Messages != 2 || attempts[1].Attempt != 2 {
		t.Fatalf("attempts: %+v %v", attempts, err)
	}
	other, more, err := f.db.ConversationMessages(f.ctx, collaborationapi.ConversationQuery{IssueUID: "00000000-0000-4000-8000-0000000000ff", Limit: 100})
	if err != nil || len(other) != 0 || more {
		t.Fatalf("unrelated conversation: %+v %v", other, err)
	}
}

func TestConversationPageCarriesDeliveryStatePerRecipient(t *testing.T) {
	f := newConversationFixture(t)
	first := f.mustWrite(t, "obj_1", "first", "first", 1)
	second := f.mustWrite(t, "obj_1", "second", "second", 1)
	f.mustWrite(t, "obj_1", "third", "no recipient", 1)
	save := func(d ...collmodel.MessageDelivery) {
		t.Helper()
		if err := f.db.SaveMessageDeliveries(f.ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	save(collmodel.MessageDelivery{
		MessageSeq: first,
		Recipient:  "dev",
		Status:     collmodel.MessageDeliveryQueued,
	},
		collmodel.MessageDelivery{
			MessageSeq: first,
			Recipient:  "rev",
			Status:     collmodel.MessageDeliveryQueued,
		},
		collmodel.MessageDelivery{
			MessageSeq: second,
			Recipient:  "dev",
			Status:     collmodel.MessageDeliveryQueued,
		})
	// A later state replaces the earlier one for that recipient only.
	save(collmodel.MessageDelivery{
		MessageSeq: first,
		Recipient:  "dev",
		Status:     collmodel.MessageDeliveryFailed,
		Error:      "provider unavailable",
	})
	save(collmodel.MessageDelivery{
		MessageSeq: first,
		Recipient:  "dev",
		Status:     collmodel.MessageDeliveryDelivered,
	})

	page, _, err := f.db.ConversationMessages(f.ctx, collaborationapi.ConversationQuery{IssueUID: conversationIssue, Limit: 10})
	if err != nil || len(page) != 3 {
		t.Fatalf("page: %+v %v", page, err)
	}
	got := page[0].Deliveries
	if len(got) != 2 || got[0].Recipient != "dev" || got[0].Status != collmodel.MessageDeliveryDelivered || got[0].Error != "" ||
		got[1].Recipient != "rev" || got[1].Status != collmodel.MessageDeliveryQueued {
		t.Fatalf("first message deliveries = %+v", got)
	}
	if got := page[1].Deliveries; len(got) != 1 || got[0].Status != collmodel.MessageDeliveryQueued {
		t.Fatalf("second message deliveries = %+v", got)
	}
	if got := page[2].Deliveries; len(got) != 0 {
		t.Fatalf("a message with no recipient has deliveries %+v", got)
	}
	if err := f.db.SaveMessageDeliveries(f.ctx, []collmodel.MessageDelivery{{MessageSeq: first + 1000, Recipient: "dev", Status: collmodel.MessageDeliveryQueued}}); err == nil {
		t.Fatal("a delivery for a message that does not exist was stored")
	}
	if err := f.db.SaveMessageDeliveries(f.ctx, []collmodel.MessageDelivery{{MessageSeq: first, Recipient: "dev", Status: "SENT"}}); err == nil {
		t.Fatal("an unknown delivery status was stored")
	}
}

func TestConversationKeepsUnknownAttemptUnattributed(t *testing.T) {
	f := newConversationFixture(t)
	f.mustWrite(t, "obj_1", "known", "known", 1)
	// Attempt 7 has no record, so the message belongs to the issue but not to an attempt.
	f.mustWrite(t, "obj_1", "unknown", "unknown", 7)
	attempts, err := f.db.ConversationAttempts(f.ctx, conversationIssue)
	if err != nil || len(attempts) != 2 || attempts[0].Attempt != 0 || attempts[0].Messages != 1 || attempts[1].Attempt != 1 {
		t.Fatalf("attempts: %+v %v", attempts, err)
	}
}

// TestConversationMessagesMigrationBackfillsOnlyReliableEvidence upgrades a
// database that predates conversation attribution.
func TestConversationMessagesMigrationBackfillsOnlyReliableEvidence(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "upgrade030.sqlite")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"PRAGMA foreign_keys = 1",
		`CREATE TABLE schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version > 30 {
			continue
		}
		if m.version != 5 {
			if _, err := db.ExecContext(ctx, m.sql); err != nil {
				t.Fatalf("apply migration %d: %v", m.version, err)
			}
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, '2026-11-28T00:00:00Z')", m.version, m.name); err != nil {
			t.Fatal(err)
		}
	}
	const at = "'2026-12-06T08:00:00Z'"
	seed := []string{
		`INSERT INTO projects(id, name, created_at) VALUES ('p1', 'Project', ` + at + `)`,
		`INSERT INTO issues(uid, issue_key, project_id, title, status, record, created_at, updated_at)
			VALUES ('issue-1', 'P-1', 'p1', 'Fixture', 'IN_PROGRESS', '{}', ` + at + `, ` + at + `)`,
		`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES ('obj_1', 'p1', 'one', 'ACTIVE', 0, ` + at + `, ` + at + `)`,
		`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES ('obj_2', 'p1', 'two', 'ACTIVE', 0, ` + at + `, ` + at + `)`,
		`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES ('obj_solo', 'p1', 'solo', 'ACTIVE', 0, ` + at + `, ` + at + `)`,
		`INSERT INTO executions(uid, issue_id, objective_id, phase, version, checkpoint, created_at, updated_at) VALUES ('exec-1', 1, 'obj_2', 'FAILED', 1, '{}', ` + at + `, ` + at + `)`,
		`INSERT INTO execution_attempts(execution_id, number, status, started_at, updated_at) VALUES (1, 1, 'FAILED', ` + at + `, ` + at + `)`,
		`INSERT INTO execution_attempts(execution_id, number, status, started_at, updated_at) VALUES (1, 2, 'FAILED', ` + at + `, ` + at + `)`,
		`INSERT INTO issue_conversations(issue_id, uid, created_at) VALUES (1, 'issue-1', ` + at + `)`,
		`INSERT INTO issue_conversation_objectives(issue_id, objective_id) VALUES (1, 'obj_1')`,
		`INSERT INTO issue_conversation_objectives(issue_id, objective_id) VALUES (1, 'obj_2')`,
		`INSERT INTO participants(id, objective_id, username, agent, role, workdir, created_at) VALUES ('par_1', 'obj_2', 'dev', 'CLAUDE', 'Developer', '/tmp', ` + at + `)`,
		`INSERT INTO sessions(id, participant_id, workdir, state, created_at) VALUES ('ses_1', 'par_1', '/tmp', 'ACTIVE', ` + at + `)`,
		`INSERT INTO turns(id, session_id, seq, trigger, prompt, state, started_at) VALUES ('trn_1', 'ses_1', 1, 'START', 'p', 'SUCCEEDED', ` + at + `)`,
		`INSERT INTO execution_runs(attempt_id, turn_id, launch) VALUES (2, 'trn_1', '{}')`,
	}
	messages := []struct{ id, objective, from, turn, key string }{
		{"m1", "obj_1", "human", "", "note-1"},       // Director note, written before the fresh start
		{"m2", "obj_2", "human", "", "note-1"},       // the same request replayed into the second objective
		{"m3", "obj_2", "human", "", "note-2"},       // Director note without attempt evidence
		{"m4", "obj_2", "dev", "trn_1", "reply-1"},   // agent message with run evidence for attempt 2
		{"m5", "obj_1", "dev", "", "reply-0"},        // agent message without any attempt evidence
		{"m6", "obj_solo", "human", "", "note-solo"}, // standalone coordination message
	}
	for _, m := range messages {
		turn := "NULL"
		if m.turn != "" {
			turn = "'" + m.turn + "'"
		}
		seed = append(seed, `INSERT INTO messages(id, objective_id, from_username, from_turn_id, to_username, body, body_sha256, idempotency_key, created_at)
			VALUES ('`+m.id+`', '`+m.objective+`', '`+m.from+`', `+turn+`, '', 'body', 'digest', '`+m.key+`', `+at+`)`)
	}
	for _, statement := range seed {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed %q: %v", statement, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	upgraded, err := openThrough(ctx, path, 45)
	if err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	defer func() {
		if err := upgraded.Close(); err != nil {
			t.Error(err)
		}
	}()
	rows, err := upgraded.QueryContext(ctx, `SELECT id, coalesce(issue_id, 0), coalesce(execution_attempt_id, 0) FROM messages ORDER BY seq`)
	if err != nil {
		t.Fatal(err)
	}
	type owned struct {
		id             string
		issue, attempt int
	}
	var got []owned
	for rows.Next() {
		var o owned
		if err := rows.Scan(&o.id, &o.issue, &o.attempt); err != nil {
			t.Fatal(err)
		}
		got = append(got, o)
	}
	if err := rows.Close(); err != nil {
		t.Fatal(err)
	}
	want := []owned{
		{"m1", 1, 0}, // owned, attempt unknown: never inferred from timestamps
		{"m2", 0, 0}, // a replayed copy stays coordination history
		{"m3", 1, 0},
		{"m4", 1, 2}, // the run that wrote it is reliable evidence
		{"m5", 1, 0},
		{"m6", 0, 0}, // outside every issue conversation
	}
	if !slices.Equal(got, want) {
		t.Fatalf("backfilled messages = %+v, want %+v", got, want)
	}
}
