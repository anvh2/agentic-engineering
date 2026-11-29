package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

// DesktopStore encapsulates physical persistence of desktop records.
type DesktopStore struct {
	db *sql.DB
}

func NewDesktopStore(db *sql.DB) *DesktopStore {
	return &DesktopStore{db: db}
}

// ReplaceAgents atomically replaces the canonical registry.
func (s *DesktopStore) ReplaceAgents(ctx context.Context, profiles map[string]json.RawMessage) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM desktop_agents"); err != nil {
		return err
	}
	for id, profile := range profiles {
		if _, err := tx.ExecContext(ctx, "INSERT INTO desktop_agents(id, profile) VALUES (?, ?)", id, string(profile)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *DesktopStore) Agents(ctx context.Context) ([]json.RawMessage, error) {
	return s.records(ctx, "SELECT profile FROM desktop_agents ORDER BY id")
}

func (s *DesktopStore) Issues(ctx context.Context) ([]json.RawMessage, error) {
	return s.records(ctx, "SELECT record FROM desktop_issues ORDER BY id")
}

func (s *DesktopStore) SaveIssue(ctx context.Context, id string, record json.RawMessage) error {
	if id == "" || !json.Valid(record) {
		return fmt.Errorf("invalid issue record")
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO desktop_issues(id, record) VALUES (?, ?) ON CONFLICT(id) DO UPDATE SET record = excluded.record", id, string(record))
	return err
}

// SaveAgentSnapshot never overwrites an existing run configuration.
func (s *DesktopStore) SaveAgentSnapshot(ctx context.Context, runID, agentID string, profile json.RawMessage) error {
	if runID == "" || agentID == "" || !json.Valid(profile) {
		return fmt.Errorf("invalid agent snapshot")
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO desktop_agent_snapshots(run_id, agent_id, profile) VALUES (?, ?, ?)", runID, agentID, string(profile))
	return err
}

func (s *DesktopStore) records(ctx context.Context, query string) ([]json.RawMessage, error) {
	rows, err := s.db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var record string
		if err := rows.Scan(&record); err != nil {
			return nil, err
		}
		out = append(out, json.RawMessage(record))
	}
	return out, rows.Err()
}
