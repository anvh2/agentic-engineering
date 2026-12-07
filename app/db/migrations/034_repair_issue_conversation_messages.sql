-- migrate: repair-issue-conversation-messages
-- Repairs databases that applied the first, unreleased version of migration 031. That version recorded Director
-- message attribution in a separate table, issue_conversation_messages, and did not add messages.issue_id or
-- messages.execution_attempt_id. Migration 031 was then rewritten in place, so those databases report version 33
-- without the columns every execution now writes.
--
-- The runner applies this migration in one transaction:
--   1. When messages.issue_id is missing, it first applies the current migration 031 (columns, indexes and the
--      evidence-based backfill), exactly as a database that never saw the first version received it.
--   2. When issue_conversation_messages exists, it runs the statements below, which carry that table's attribution
--      into messages, and drops the table only when every row was carried.
-- A database that only ever applied the current 031 has neither condition and is unchanged.

-- A Director message recorded by the first version keeps its conversation, unless the backfill already gave the
-- conversation an earlier message for the same request (the issue-wide unique index allows only one).
UPDATE messages
SET issue_id = (SELECT icm.issue_id FROM issue_conversation_messages icm WHERE icm.message_seq = messages.seq)
WHERE issue_id IS NULL
  AND seq IN (SELECT message_seq FROM issue_conversation_messages)
  AND NOT EXISTS (
    SELECT 1 FROM messages other
    WHERE other.issue_id = (SELECT icm.issue_id FROM issue_conversation_messages icm WHERE icm.message_seq = messages.seq)
      AND other.from_username = 'human' AND other.idempotency_key = messages.idempotency_key);

-- The first version recorded the attempt number current when the Director wrote the message. That is durable
-- evidence, so the attempt is resolved to the issue's execution attempt with that number.
UPDATE messages
SET execution_attempt_id = (
  SELECT ea.id FROM issue_conversation_messages icm
  JOIN executions e ON e.issue_id = icm.issue_id
  JOIN execution_attempts ea ON ea.execution_id = e.id AND ea.number = icm.attempt
  WHERE icm.message_seq = messages.seq)
WHERE execution_attempt_id IS NULL
  AND seq IN (SELECT message_seq FROM issue_conversation_messages);
