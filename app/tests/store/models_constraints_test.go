package store_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestTheTargetSchemaRejectsWhatTheBaselineForbids(t *testing.T) {
	raw, orm := openSchema(t)
	g := seed(t, orm)
	ts := "'2026-12-13 09:30:15'"

	secondIssue := fmt.Sprintf(`INSERT INTO issues(key, project_id, title, created_at, updated_at) VALUES ('AEP-13', %d, 'Second', %s, %s)`, g.project.ID, ts, ts)
	if _, err := raw.Exec(secondIssue); err != nil {
		t.Fatal(err)
	}
	var otherIssue int64
	if err := raw.QueryRow(`SELECT id FROM issues WHERE key = 'AEP-13'`).Scan(&otherIssue); err != nil {
		t.Fatal(err)
	}
	otherExecution := fmt.Sprintf(`INSERT INTO executions(issue_id, phase, metadata, created_at, updated_at) VALUES (%d, 'RUNNING', '{}', %s, %s)`, otherIssue, ts, ts)
	if _, err := raw.Exec(otherExecution); err != nil {
		t.Fatal(err)
	}
	var otherExecutionID int64
	if err := raw.QueryRow(`SELECT id FROM executions WHERE issue_id = ?`, otherIssue).Scan(&otherExecutionID); err != nil {
		t.Fatal(err)
	}
	cancelled := fmt.Sprintf(`INSERT INTO executions(issue_id, phase, metadata, created_at, updated_at) VALUES (%d, 'CANCELLED', '{}', %s, %s)`, g.issue.ID, ts, ts)
	if _, err := raw.Exec(cancelled); err != nil {
		t.Fatal(err)
	}
	var cancelledExecutionID int64
	if err := raw.QueryRow(`SELECT id FROM executions WHERE issue_id = ? AND phase = 'CANCELLED'`, g.issue.ID).Scan(&cancelledExecutionID); err != nil {
		t.Fatal(err)
	}
	agentConversation := fmt.Sprintf(`INSERT INTO conversations(ref_id, type, created_at, updated_at) VALUES ('%d', 'AGENT', %s, %s)`, g.agent.ID, ts, ts)
	if _, err := raw.Exec(agentConversation); err != nil {
		t.Fatal(err)
	}
	var agentConversationID int64
	if err := raw.QueryRow(`SELECT id FROM conversations WHERE type = 'AGENT'`).Scan(&agentConversationID); err != nil {
		t.Fatal(err)
	}

	message := func(conversation int64, fields string, values string) string {
		return fmt.Sprintf(`INSERT INTO messages(conversation_id, sender_type, sender, created_at, updated_at, %s) VALUES (%d, 'HUMAN', 'human', %s, %s, %s)`,
			fields, conversation, ts, ts, values)
	}

	cases := []struct {
		name string
		stmt string
		want string
	}{
		{
			name: "a second active execution for the same issue",
			stmt: fmt.Sprintf(`INSERT INTO executions(issue_id, phase, metadata, created_at, updated_at) VALUES (%d, 'PREPARING', '{}', %s, %s)`, g.issue.ID, ts, ts),
			want: "UNIQUE",
		},
		{
			name: "an execution phase outside the ten approved values",
			stmt: fmt.Sprintf(`INSERT INTO executions(issue_id, phase, metadata, created_at, updated_at) VALUES (%d, 'IMPLEMENTING', '{}', %s, %s)`, otherIssue, ts, ts),
			want: "CHECK",
		},
		{
			name: "an issue without a project",
			stmt: fmt.Sprintf(`INSERT INTO issues(key, project_id, title, created_at, updated_at) VALUES ('X-1', NULL, 't', %s, %s)`, ts, ts),
			want: "NOT NULL",
		},
		{
			name: "a project without a key",
			stmt: fmt.Sprintf(`INSERT INTO projects(name, key, created_at, updated_at) VALUES ('P', '', %s, %s)`, ts, ts),
			want: "CHECK",
		},
		{
			name: "a project linked twice to the same repository",
			stmt: fmt.Sprintf(`INSERT INTO project_repositories(project_id, repository_id, created_at) VALUES (%d, %d, %s)`, g.project.ID, g.repository.ID, ts),
			want: "UNIQUE",
		},
		{
			name: "a role whose name differs only by case",
			stmt: fmt.Sprintf(`INSERT INTO roles(name, created_at, updated_at) VALUES ('developer', %s, %s)`, ts, ts),
			want: "UNIQUE",
		},
		{
			name: "a retired role status",
			stmt: fmt.Sprintf(`INSERT INTO roles(name, status, created_at, updated_at) VALUES ('Old', 'RETIRED', %s, %s)`, ts, ts),
			want: "CHECK",
		},
		{
			name: "a second settings row",
			stmt: fmt.Sprintf(`INSERT INTO settings(id, created_at, updated_at) VALUES (2, %s, %s)`, ts, ts),
			want: "CHECK",
		},
		{
			name: "the legacy USER sender type",
			stmt: fmt.Sprintf(`INSERT INTO messages(conversation_id, type, sender_type, sender, created_at, updated_at) VALUES (%d, 'TEXT', 'USER', 'human', %s, %s)`, g.conversation.ID, ts, ts),
			want: "CHECK",
		},
		{
			name: "a review without a verdict",
			stmt: message(g.conversation.ID, "type, key, checksum", "'REVIEW', 'k1', 'c'"),
			want: "CHECK",
		},
		{
			name: "a text message that carries a verdict",
			stmt: message(g.conversation.ID, "type, verdict", "'TEXT', 'APPROVED'"),
			want: "CHECK",
		},
		{
			name: "a handoff without an idempotency key",
			stmt: message(g.conversation.ID, "type", "'HANDOFF'"),
			want: "CHECK",
		},
		{
			name: "a message that names a turn but no attempt",
			stmt: message(g.conversation.ID, "type, turn_id", fmt.Sprintf("'TEXT', %d", g.turn.ID)),
			want: "CHECK",
		},
		{
			name: "a message whose attempt belongs to another execution",
			stmt: message(g.conversation.ID, "type, execution_id, attempt_id", fmt.Sprintf("'TEXT', %d, %d", cancelledExecutionID, g.attempt.ID)),
			want: "FOREIGN KEY",
		},
		{
			name: "a message whose turn belongs to another attempt",
			stmt: message(g.conversation.ID, "type, execution_id, attempt_id, turn_id", fmt.Sprintf("'TEXT', %d, %d, %d", g.execution.ID, g.attempt.ID, g.turn.ID+100)),
			want: "FOREIGN KEY",
		},
		{
			name: "an issue message for an execution of a different issue",
			stmt: message(g.conversation.ID, "type, execution_id", fmt.Sprintf("'TEXT', %d", otherExecutionID)),
			want: "does not match the conversation",
		},
		{
			name: "a review in an agent conversation",
			stmt: message(agentConversationID, "type, verdict, key, checksum", "'REVIEW', 'APPROVED', 'k2', 'c'"),
			want: "does not match the conversation",
		},
		{
			name: "an execution message in an agent conversation",
			stmt: message(agentConversationID, "type, execution_id", fmt.Sprintf("'TEXT', %d", g.execution.ID)),
			want: "does not match the conversation",
		},
		{
			name: "the same sender repeating an idempotency key in a conversation",
			stmt: fmt.Sprintf(`INSERT INTO messages(conversation_id, type, verdict, sender_type, sender, key, checksum, created_at, updated_at) VALUES (%d, 'REVIEW', 'APPROVED', 'AGENT', 'rita', 'review-1', 'x', %s, %s)`, g.conversation.ID, ts, ts),
			want: "UNIQUE",
		},
		{
			name: "an issue conversation that carries a project",
			stmt: fmt.Sprintf(`INSERT INTO conversations(ref_id, type, project_id, created_at, updated_at) VALUES ('%d', 'ISSUE', %d, %s, %s)`, otherIssue, g.project.ID, ts, ts),
			want: "CHECK",
		},
		{
			name: "a second conversation for the same issue",
			stmt: fmt.Sprintf(`INSERT INTO conversations(ref_id, type, created_at, updated_at) VALUES ('%d', 'ISSUE', %s, %s)`, g.issue.ID, ts, ts),
			want: "UNIQUE",
		},
		{
			name: "a conversation for an issue that does not exist",
			stmt: fmt.Sprintf(`INSERT INTO conversations(ref_id, type, created_at, updated_at) VALUES ('999', 'ISSUE', %s, %s)`, ts, ts),
			want: "does not exist",
		},
		{
			name: "a harness conversation for an unknown harness",
			stmt: fmt.Sprintf(`INSERT INTO conversations(ref_id, type, created_at, updated_at) VALUES ('GEMINI', 'HARNESS', %s, %s)`, ts, ts),
			want: "CHECK",
		},
		{
			name: "deleting an issue that still has a conversation",
			stmt: fmt.Sprintf(`DELETE FROM issues WHERE id = %d`, g.issue.ID),
			want: "still has a conversation",
		},
		{
			name: "usage that names both a turn and a message",
			stmt: fmt.Sprintf(`INSERT INTO usage(turn_id, message_id, harness, model, created_at) VALUES (%d, %d, 'CLAUDE', 'other', %s)`, g.turn.ID, g.message.ID, ts),
			want: "CHECK",
		},
		{
			name: "usage that names neither a turn nor a message",
			stmt: fmt.Sprintf(`INSERT INTO usage(harness, model, created_at) VALUES ('CLAUDE', 'sonnet', %s)`, ts),
			want: "CHECK",
		},
		{
			name: "usage with an unknown cost that carries a number",
			stmt: fmt.Sprintf(`INSERT INTO usage(turn_id, harness, model, cost_micro_usd, cost_kind, created_at) VALUES (%d, 'CODEX', 'gpt', 0, 'UNKNOWN', %s)`, g.turn.ID, ts),
			want: "CHECK",
		},
		{
			name: "usage with an estimated cost left empty",
			stmt: fmt.Sprintf(`INSERT INTO usage(turn_id, harness, model, cost_kind, created_at) VALUES (%d, 'CODEX', 'gpt', 'ESTIMATED', %s)`, g.turn.ID, ts),
			want: "CHECK",
		},
		{
			name: "the legacy usage cost kind",
			stmt: fmt.Sprintf(`INSERT INTO usage(turn_id, harness, model, cost_kind, created_at) VALUES (%d, 'CODEX', 'gpt', 'HARNESS_REPORTED', %s)`, g.turn.ID, ts),
			want: "CHECK",
		},
		{
			name: "a second usage row for the same turn, harness and model",
			stmt: fmt.Sprintf(`INSERT INTO usage(turn_id, harness, model, cost_micro_usd, cost_kind, created_at) VALUES (%d, 'CLAUDE', 'sonnet', 1, 'ESTIMATED', %s)`, g.turn.ID, ts),
			want: "UNIQUE",
		},
		{
			name: "a second delivery for the same attempt",
			stmt: fmt.Sprintf(`INSERT INTO deliveries(attempt_id, policy, status, plan_revision, subject, created_at, updated_at) VALUES (%d, 'KEEP_ISOLATED', 'PLANNED', 'r', 's', %s, %s)`, g.attempt.ID, ts, ts),
			want: "UNIQUE",
		},
		{
			name: "remote authorization outside zero and one",
			stmt: fmt.Sprintf(`UPDATE deliveries SET remote_authorized = 2 WHERE id = %d`, g.delivery.ID),
			want: "CHECK",
		},
		{
			name: "a delivery repository status from the removed pipeline",
			stmt: fmt.Sprintf(`UPDATE delivery_repositories SET status = 'PUSHING' WHERE id = %d`, g.deliveryRepo.ID),
			want: "CHECK",
		},
		{
			name: "the legacy DIRECTOR actor on a delivery event",
			stmt: fmt.Sprintf(`INSERT INTO delivery_events(delivery_id, kind, actor, summary, created_at) VALUES (%d, 'FAILED', 'DIRECTOR', 's', %s)`, g.delivery.ID, ts),
			want: "CHECK",
		},
		{
			name: "a second running turn in one session",
			stmt: fmt.Sprintf(`INSERT INTO execution_turns(session_id, attempt_id, trigger, status, prompt, created_at, updated_at) VALUES (%d, %d, 'WAKE', 'RUNNING', 'p', %s, %s)`, g.session.ID, g.attempt.ID, ts, ts),
			want: "UNIQUE",
		},
		{
			name: "an attempt status outside the seven approved values",
			stmt: fmt.Sprintf(`UPDATE execution_attempts SET status = 'RUNNING' WHERE id = %d`, g.attempt.ID),
			want: "CHECK",
		},
		{
			name: "a second participant with the same duty in an execution",
			stmt: fmt.Sprintf(`INSERT INTO execution_participants(execution_id, agent_id, username, harness, duty, workdir, created_at, updated_at) VALUES (%d, %d, 'rita', 'CODEX', 'ASSIGNEE', '/w', %s, %s)`, g.execution.ID, g.reviewer.ID, ts, ts),
			want: "UNIQUE",
		},
	}

	if _, err := raw.Exec(fmt.Sprintf(`INSERT INTO execution_turns(session_id, attempt_id, trigger, status, prompt, created_at, updated_at) VALUES (%d, %d, 'WAKE', 'RUNNING', 'p', %s, %s)`, g.session.ID, g.attempt.ID, ts, ts)); err != nil {
		t.Fatalf("the first running turn must be accepted: %v", err)
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := raw.Exec(tc.stmt)
			if err == nil {
				t.Fatalf("the schema accepted it:\n%s", tc.stmt)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("rejected for a different reason: want %q in %v", tc.want, err)
			}
		})
	}
}

func TestStartFreshReplacesTheActiveExecutionOnlyAfterTheOldOneIsTerminal(t *testing.T) {
	raw, orm := openSchema(t)
	g := seed(t, orm)
	ts := "'2026-12-13 09:30:15'"
	fresh := fmt.Sprintf(`INSERT INTO executions(issue_id, phase, metadata, created_at, updated_at) VALUES (%d, 'PREPARING', '{}', %s, %s)`, g.issue.ID, ts, ts)

	tx, err := raw.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`UPDATE execution_attempts SET status = 'CANCELLED' WHERE execution_id = ?`, g.execution.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`UPDATE executions SET phase = 'CANCELLED' WHERE id = ?`, g.execution.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(fresh); err != nil {
		t.Fatalf("the new execution must be accepted once the old one is cancelled: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var executions, active int
	if err := raw.QueryRow(`SELECT count(*), sum(phase NOT IN ('ACCEPTED', 'CANCELLED')) FROM executions WHERE issue_id = ?`, g.issue.ID).Scan(&executions, &active); err != nil {
		t.Fatal(err)
	}
	if executions != 2 || active != 1 {
		t.Fatalf("executions = %d, active = %d; want 2 executions with 1 active", executions, active)
	}
}
