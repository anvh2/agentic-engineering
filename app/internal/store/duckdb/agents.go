package duckdb

import (
	"context"
	"database/sql"
	"fmt"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func insertAgent(ctx context.Context, transaction *sql.Tx, traceID int64, agent observability.TraceAgent) error {
	const insertSQL = `INSERT INTO trace_agents (
		uid, payload_sha256, trace_id, agent_uid, role, harness, captured_at
	) VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM trace_agents WHERE uid = ?`
	_, err := insertImmutable(ctx, transaction, agent.UID, agent, insertSQL, selectSQL,
		traceID, agent.AgentUID, agent.Role, agent.Harness, utc(agent.CapturedAt))
	return err
}

func insertTurn(ctx context.Context, transaction *sql.Tx, traceID int64, turn observability.AgentTurn) error {
	var agentID int64
	err := transaction.QueryRowContext(ctx,
		`SELECT id FROM trace_agents WHERE trace_id = ? AND uid = ?`,
		traceID, turn.TraceAgentUID).Scan(&agentID)
	if err != nil {
		return fmt.Errorf("resolve trace agent: %w", err)
	}
	spanID, _, err := findSpan(ctx, transaction, traceID, turn.SpanUID)
	if err != nil {
		return err
	}
	const insertSQL = `INSERT INTO agent_turns (
		uid, payload_sha256, trace_agent_id, span_id, ordinal, phase, status, started_at, ended_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM agent_turns WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, turn.UID, turn, insertSQL, selectSQL,
		agentID, spanID, turn.Ordinal, turn.Phase, turn.Status, utc(turn.StartedAt), optionalUTC(turn.EndedAt))
	return err
}
