-- migrate: foreign-keys-off
-- Execution runtime module. A run is exactly one turn (every turn has one run
-- and the reverse), so the run's attempt and launch metadata move onto the
-- turn. Execution events are keyed by the turn. Turn tokens are runtime
-- authentication held in memory: a token never outlives its process and its
-- validity comes from the turn, session and generation state, so no durable
-- copy is kept. Participants, sessions and turns take the execution prefix.
ALTER TABLE turns ADD COLUMN attempt_id INTEGER REFERENCES execution_attempts(id) ON DELETE RESTRICT;
ALTER TABLE turns ADD COLUMN launch TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(launch));

UPDATE turns SET
  attempt_id = (SELECT r.attempt_id FROM execution_runs r WHERE r.turn_id = turns.id),
  launch = coalesce((SELECT r.launch FROM execution_runs r WHERE r.turn_id = turns.id), '{}');

CREATE TABLE execution_events_by_turn (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  turn_id     TEXT NOT NULL REFERENCES turns(id) ON DELETE RESTRICT,
  sequence    INTEGER NOT NULL,
  kind        TEXT NOT NULL,
  payload     TEXT NOT NULL,
  occurred_at TEXT NOT NULL,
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

ALTER TABLE participants RENAME TO execution_participants;
ALTER TABLE sessions RENAME TO execution_sessions;
ALTER TABLE turns RENAME TO execution_turns;

DROP INDEX uq_sessions_participant_id_active;
CREATE UNIQUE INDEX uq_execution_sessions_participant_id_active ON execution_sessions(participant_id) WHERE state = 'ACTIVE';
DROP INDEX uq_turns_session_id_running;
CREATE UNIQUE INDEX uq_execution_turns_session_id_running ON execution_turns(session_id) WHERE state = 'RUNNING';
CREATE INDEX idx_execution_turns_attempt_id ON execution_turns(attempt_id) WHERE attempt_id IS NOT NULL;
