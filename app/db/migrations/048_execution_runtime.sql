-- Execution runtime module. A run is exactly one turn (every turn has one run
-- and the reverse), so the run's attempt and launch metadata move onto the
-- turn. Execution events are keyed by the turn. Turn tokens are runtime
-- authentication held in memory: a token never outlives its process and its
-- validity comes from the turn, session and generation state, so no durable
-- copy is kept. Participants, sessions and turns take the execution prefix.
-- Attempt the turn ran in; NULL only for turns recorded before attempts existed; example 3.
ALTER TABLE turns ADD COLUMN attempt_id INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT;
-- How the turn was launched: harness, model, effort, assigned knowledge groups and launch fingerprint;
-- example {"model":"","effort":"high","assignedGroups":["go"],"launchProfile":"NATIVE"}.
ALTER TABLE turns ADD COLUMN launch TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(launch));

UPDATE turns SET
  attempt_id = (SELECT r.attempt_id FROM execution_runs r WHERE r.turn_id = turns.id),
  launch = coalesce((SELECT r.launch FROM execution_runs r WHERE r.turn_id = turns.id), '{}');

-- What a turn's native stream reported, in order (renamed to execution_events below).
-- Example {"turn_id":"trn_1","sequence":5,"kind":"item.completed"}.
CREATE TABLE execution_events_by_turn (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- Insertion identity; example 1.
  turn_id     TEXT NOT NULL REFERENCES turns(id) ON DELETE RESTRICT, -- Turn that reported the event; example 'trn_1'.
  sequence    INTEGER NOT NULL, -- One-based position in the turn's stream; example 5.
  kind        TEXT NOT NULL, -- Provider event type; example 'item.completed'.
  payload     TEXT NOT NULL, -- Normalized observations, an array of objects with Kind and its fields; example [{"Kind":"command","Command":"go test ./..."}].
  occurred_at TEXT NOT NULL, -- UTC RFC3339 receipt time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT uq_execution_events_turn_id_sequence UNIQUE (turn_id, sequence),
  CONSTRAINT chk_execution_events_sequence CHECK (sequence > 0),
  CONSTRAINT chk_execution_events_payload CHECK (json_valid(payload))
);

INSERT INTO execution_events_by_turn(id, turn_id, sequence, kind, payload, occurred_at)
SELECT ev.id, r.turn_id, ev.sequence, ev.kind, ev.payload, ev.occurred_at
FROM execution_events ev JOIN execution_runs r ON r.id = ev.execution_run_id ORDER BY ev.id;

DROP TABLE execution_events;
DROP TABLE execution_runs;
ALTER TABLE execution_events_by_turn RENAME TO execution_events;
DROP TABLE turn_tokens;

-- execution_participants: one agent's place in one execution generation.
-- execution_sessions: one native harness session of a participant.
-- execution_turns: one native process run of a session.
ALTER TABLE participants RENAME TO execution_participants;
ALTER TABLE sessions RENAME TO execution_sessions;
ALTER TABLE turns RENAME TO execution_turns;

DROP INDEX uq_sessions_participant_id_active;
-- At most one active session per participant; serves WHERE participant_id = ? AND state = 'ACTIVE'.
CREATE UNIQUE INDEX uq_execution_sessions_participant_id_active ON execution_sessions(participant_id) WHERE state = 'ACTIVE';
DROP INDEX uq_turns_session_id_running;
-- At most one running turn per session; serves WHERE session_id = ? AND state = 'RUNNING'.
CREATE UNIQUE INDEX uq_execution_turns_session_id_running ON execution_turns(session_id) WHERE state = 'RUNNING';
-- Turns of one attempt; serves WHERE attempt_id = ?.
CREATE INDEX idx_execution_turns_attempt_id ON execution_turns(attempt_id) WHERE attempt_id IS NOT NULL;
