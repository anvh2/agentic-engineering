-- Issue conversations reuse the coordination messages table as their only message record. A message now optionally
-- records the issue conversation it belongs to and the execution attempt that was current when it was written.
-- Both stay NULL for standalone coordination messages and for history without reliable evidence.

ALTER TABLE messages ADD COLUMN issue_id INTEGER -- Issue conversation that owns the message; NULL outside issue conversations, otherwise example 1.
  CONSTRAINT fk_messages_issue_id REFERENCES issue_conversations(issue_id) ON DELETE RESTRICT;
ALTER TABLE messages ADD COLUMN execution_attempt_id INTEGER -- Execution attempt current when the message was written; NULL when unknown, otherwise example 4.
  CONSTRAINT fk_messages_execution_attempt_id REFERENCES execution_attempts(id) ON DELETE RESTRICT;

-- Index purpose: page an issue conversation newest first. Example predicate: WHERE issue_id = 1 AND seq < 120 ORDER BY seq DESC.
CREATE INDEX idx_messages_issue_id_seq ON messages(issue_id, seq) WHERE issue_id IS NOT NULL;
-- Index purpose: page one attempt of an issue conversation. Example predicate: WHERE issue_id = 1 AND execution_attempt_id = 4.
CREATE INDEX idx_messages_execution_attempt_id ON messages(execution_attempt_id) WHERE execution_attempt_id IS NOT NULL;
-- Index purpose: one Director message per client request across every objective of an issue conversation, so a
-- retry, a fresh start or an objective change cannot create the message again. Agents choose their own keys per
-- session, so they stay unique per objective only. Example predicate: WHERE issue_id = 1 AND from_username = 'human'
-- AND idempotency_key = '6f1c0f0e-0000-4000-8000-000000000001'.
CREATE UNIQUE INDEX uq_messages_issue_id_idempotency_key_human ON messages(issue_id, idempotency_key)
  WHERE issue_id IS NOT NULL AND from_username = 'human';

-- Backfill ownership from the recorded objective-to-conversation link. A Director request that a fresh start replayed
-- into a later objective keeps ownership only on its first message; the replayed copies stay as coordination history.
UPDATE messages SET issue_id = (SELECT co.issue_id FROM issue_conversation_objectives co WHERE co.objective_id = messages.objective_id)
WHERE objective_id IN (SELECT objective_id FROM issue_conversation_objectives)
  AND (from_username <> 'human' OR seq = (
    SELECT min(earlier.seq) FROM messages earlier
    JOIN issue_conversation_objectives earlier_co ON earlier_co.objective_id = earlier.objective_id
    WHERE earlier_co.issue_id = (SELECT co.issue_id FROM issue_conversation_objectives co WHERE co.objective_id = messages.objective_id)
      AND earlier.from_username = 'human' AND earlier.idempotency_key = messages.idempotency_key));

-- Backfill attempts only from durable evidence: the run that wrote an agent message. Director messages carry no such
-- evidence, so their attempt stays unknown instead of being inferred from timestamps.
UPDATE messages SET execution_attempt_id = (SELECT r.attempt_id FROM execution_runs r WHERE r.turn_id = messages.from_turn_id)
WHERE issue_id IS NOT NULL AND from_turn_id IS NOT NULL;
