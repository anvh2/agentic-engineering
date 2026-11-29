-- Ordered normalized streaming events for a persisted native run.
-- Example {"execution_run_id":1,"sequence":5,"kind":"item.completed","payload":[{"Kind":"command"}]}.
CREATE TABLE execution_events (
  id INTEGER PRIMARY KEY AUTOINCREMENT, -- Local insertion identity; example 1.
  execution_run_id INTEGER NOT NULL, -- Source run; example 1.
  sequence INTEGER NOT NULL, -- One-based native stream sequence; example 5.
  kind TEXT NOT NULL, -- Provider event type; example 'item.completed'.
  payload TEXT NOT NULL, -- Normalized observation list; example [{"Kind":"command","Command":"go test ./..."}]. An empty array means no display observation.
  occurred_at TEXT NOT NULL, -- UTC RFC3339 receipt time; example '2026-11-29T08:00:00Z'.
  CONSTRAINT uq_execution_events_execution_run_id_sequence UNIQUE(execution_run_id, sequence),
  CONSTRAINT fk_execution_events_execution_run_id FOREIGN KEY(execution_run_id) REFERENCES execution_runs(id) ON DELETE RESTRICT,
  CONSTRAINT chk_execution_events_sequence CHECK(sequence > 0),
  CONSTRAINT chk_execution_events_payload CHECK(json_valid(payload))
);
