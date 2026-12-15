package execfixture

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

type invariant struct {
	name  string
	query string
}

var idleInvariants = []invariant{
	{
		name:  "an issue has at most one open execution",
		query: `SELECT issue_id FROM executions WHERE phase NOT IN ('ACCEPTED', 'CANCELLED') GROUP BY issue_id HAVING COUNT(*) > 1`,
	},
	{
		name: "an idle execution has no running turn",
		query: `SELECT t.id FROM execution_turns t JOIN execution_attempts a ON a.id = t.attempt_id
			JOIN executions e ON e.id = a.execution_id
			WHERE t.status = 'RUNNING' AND e.phase NOT IN ('PREPARING', 'RUNNING', 'STOPPING', 'ACCEPTING')`,
	},
	{
		name: "a settled execution has no active session",
		query: `SELECT s.id FROM execution_sessions s JOIN execution_participants p ON p.id = s.participant_id
			JOIN executions e ON e.id = p.execution_id
			WHERE s.status = 'ACTIVE' AND e.phase IN ('ACCEPTED', 'CANCELLED')`,
	},
	{
		name: "an idle execution has no active session that never ran a turn",
		query: `SELECT s.id FROM execution_sessions s JOIN execution_participants p ON p.id = s.participant_id
			JOIN executions e ON e.id = p.execution_id
			WHERE s.status = 'ACTIVE' AND e.phase NOT IN ('PREPARING', 'RUNNING', 'STOPPING', 'ACCEPTING')
			AND NOT EXISTS (SELECT 1 FROM execution_turns t WHERE t.session_id = s.id)`,
	},
	{
		name:  "a turn that ended has an end time and a running turn has none",
		query: `SELECT id FROM execution_turns WHERE (status = 'RUNNING') <> (ended_at IS NULL)`,
	},
	{
		name: "a cancelled execution has no attempt in progress",
		query: `SELECT a.id FROM execution_attempts a JOIN executions e ON e.id = a.execution_id
			WHERE e.phase = 'CANCELLED' AND a.status IN ('IN_PROGRESS', 'IN_REVIEW')`,
	},
	{
		name: "an accepted execution has an accepted attempt and an acceptance time",
		query: `SELECT e.id FROM executions e WHERE e.phase = 'ACCEPTED'
			AND (e.accepted_at IS NULL OR NOT EXISTS (SELECT 1 FROM execution_attempts a WHERE a.execution_id = e.id AND a.status = 'ACCEPTED'))`,
	},
	{
		name: "attempt numbers of an issue are unique across its executions",
		query: `SELECT e.issue_id FROM execution_attempts a JOIN executions e ON e.id = a.execution_id
			GROUP BY e.issue_id, a.number HAVING COUNT(*) > 1`,
	},
	{
		name: "a message names an attempt and a turn of its own execution",
		query: `SELECT m.id FROM messages m
			LEFT JOIN execution_attempts a ON a.id = m.attempt_id
			LEFT JOIN execution_turns t ON t.id = m.turn_id
			WHERE (m.attempt_id IS NOT NULL AND a.execution_id IS NOT m.execution_id)
			   OR (m.turn_id IS NOT NULL AND t.attempt_id IS NOT m.attempt_id)`,
	},
	{
		name: "a message of an execution sits in the conversation of the execution's issue",
		query: `SELECT m.id FROM messages m JOIN executions e ON e.id = m.execution_id
			JOIN conversations c ON c.id = m.conversation_id
			WHERE c.type <> 'ISSUE' OR c.ref_id <> CAST(e.issue_id AS TEXT)`,
	},
	{
		name:  "a message key is used once per conversation and sender",
		query: `SELECT conversation_id FROM messages WHERE key IS NOT NULL GROUP BY conversation_id, sender, key HAVING COUNT(*) > 1`,
	},
	{
		name:  "a turn reports one usage row per harness and model",
		query: `SELECT turn_id FROM usage WHERE turn_id IS NOT NULL GROUP BY turn_id, harness, model HAVING COUNT(*) > 1`,
	},
	{
		name:  "an unknown cost is never stored as a number",
		query: `SELECT id FROM usage WHERE (cost_kind = 'UNKNOWN') <> (cost_micro_usd IS NULL)`,
	},
	{
		name:  "reported counters are never negative",
		query: `SELECT id FROM usage WHERE COALESCE(uncached_input, 0) < 0 OR COALESCE(cache_read, 0) < 0 OR COALESCE(cache_write, 0) < 0 OR COALESCE(output, 0) < 0 OR COALESCE(cost_micro_usd, 0) < 0`,
	},
	{
		name:  "the mailbox cursor of a participant never passes the newest message",
		query: `SELECT p.id FROM execution_participants p WHERE p.read_message_id > COALESCE((SELECT MAX(id) FROM messages), 0)`,
	},
	{
		name:  "a review carries a verdict and nothing else does",
		query: `SELECT id FROM messages WHERE (type = 'REVIEW') <> (verdict <> '')`,
	},
	{
		name: "a delivery that left the plan belongs to an accepted attempt",
		query: `SELECT d.id FROM deliveries d JOIN execution_attempts a ON a.id = d.attempt_id
			WHERE d.status <> 'PLANNED' AND a.status <> 'ACCEPTED'`,
	},
}

func (f *Fixture) CheckInvariants(t *testing.T) {
	t.Helper()
	for _, problem := range Violations(f.SQL(t)) {
		t.Errorf("database invariant violated: %s", problem)
	}
}

func Violations(db *sql.DB) []string {
	var out []string
	var integrity string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		out = append(out, fmt.Sprintf("integrity_check = %q (%v)", integrity, err))
	}
	rows, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		out = append(out, "foreign_key_check: "+err.Error())
	} else {
		var broken []string
		for rows.Next() {
			var table, parent string
			var rowid sql.NullInt64
			var fk int
			if err := rows.Scan(&table, &rowid, &parent, &fk); err == nil {
				broken = append(broken, fmt.Sprintf("%s#%d->%s", table, rowid.Int64, parent))
			}
		}
		rows.Close()
		if len(broken) > 0 {
			out = append(out, "foreign_key_check: "+strings.Join(broken, ", "))
		}
	}
	for _, check := range idleInvariants {
		rows, err := db.Query(check.query)
		if err != nil {
			out = append(out, fmt.Sprintf("%s: query failed: %v", check.name, err))
			continue
		}
		var offenders []string
		for rows.Next() {
			var id sql.NullInt64
			if err := rows.Scan(&id); err == nil {
				offenders = append(offenders, fmt.Sprint(id.Int64))
			}
		}
		rows.Close()
		if len(offenders) > 0 {
			out = append(out, fmt.Sprintf("%s: offending ids %s", check.name, strings.Join(offenders, ",")))
		}
	}
	return out
}
