package duckdb

import (
	"context"
	"database/sql"
	"fmt"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
)

func insertKnowledgeAccess(ctx context.Context, transaction *sql.Tx, traceID int64, access observability.KnowledgeAccess) error {
	var (
		turnID      int64
		componentID int64
	)
	err := transaction.QueryRowContext(ctx, `
		SELECT t.id FROM agent_turns t
		JOIN trace_agents a ON a.id = t.trace_agent_id
		WHERE a.trace_id = ? AND t.uid = ?`,
		traceID, access.AgentTurnUID).Scan(&turnID)
	if err != nil {
		return fmt.Errorf("resolve knowledge access turn: %w", err)
	}
	err = transaction.QueryRowContext(ctx, `
		SELECT id FROM context_components WHERE trace_id = ? AND uid = ?`,
		traceID, access.ContextComponentUID).Scan(&componentID)
	if err != nil {
		return fmt.Errorf("resolve knowledge context component: %w", err)
	}
	const insertSQL = `INSERT INTO knowledge_accesses (
		uid, payload_sha256, agent_turn_id, context_component_id, occurred_at
	) VALUES (?, ?, ?, ?, ?) ON CONFLICT(uid) DO NOTHING`
	const selectSQL = `SELECT id, payload_sha256 FROM knowledge_accesses WHERE uid = ?`
	_, err = insertImmutable(ctx, transaction, access.UID, access, insertSQL, selectSQL,
		turnID, componentID, utc(access.OccurredAt))
	return err
}
