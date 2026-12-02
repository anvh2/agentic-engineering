-- Forward-only naming alignment for the coordination tables (DB-14, DB-21).
-- No data changes: indexes are recreated with the same columns and predicates,
-- and two JSON columns lose their `_json` suffix. Public MCP contracts, enum
-- values and primary keys are not touched here.

-- Index purpose: at most one active session per participant (single flight for
-- sessions). Example predicate: WHERE participant_id = 'p1' AND state = 'active'.
DROP INDEX sessions_one_active;
CREATE UNIQUE INDEX uq_sessions_participant_id_active ON sessions(participant_id) WHERE state = 'active';

-- Index purpose: at most one running turn per session, enforced by the database.
-- Example predicate: WHERE session_id = 's1' AND state = 'running'.
DROP INDEX turns_one_running;
CREATE UNIQUE INDEX uq_turns_session_id_running ON turns(session_id) WHERE state = 'running';

-- Index purpose: ordered message reads for one objective. Example predicate:
-- WHERE objective_id = 'o1' AND seq > 10 ORDER BY seq.
DROP INDEX messages_by_objective;
CREATE INDEX idx_messages_objective_id_seq ON messages(objective_id, seq);

-- Index purpose: list the tasks of one objective. Example predicate: WHERE objective_id = 'o1'.
DROP INDEX tasks_by_objective;
CREATE INDEX idx_tasks_objective_id ON tasks(objective_id);

-- Index purpose: list the reviews of one objective. Example predicate: WHERE objective_id = 'o1'.
DROP INDEX reviews_by_objective;
CREATE INDEX idx_reviews_objective_id ON reviews(objective_id);

-- Column meaning: language identifiers of the agent on this objective, as a JSON array.
-- Example value: ["go","typescript"]; each element is a language identifier.
ALTER TABLE participants RENAME COLUMN languages_json TO languages;
-- Column meaning: assigned knowledge document IDs, as a JSON array.
-- Example value: ["standards.go.STANDARD.md"]; each element is a stable manifest entry ID.
ALTER TABLE participants RENAME COLUMN assigned_json TO assigned;
