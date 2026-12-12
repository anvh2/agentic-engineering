-- agent_run_snapshots copied, once per turn, fields that the turn's session,
-- participant and execution run already hold, and none of those rows is ever
-- updated or deleted. Its two readers only need which agent ran a turn, which
-- participants.agent_id records. The table is dropped.

-- A participant imported from the first desktop build (migration 005) has no
-- agent ID; its runs name the agent only in their snapshot. Keep that
-- attribution on the participant. The original profiles stay in
-- desktop_agent_snapshots, which migration 005 retains as evidence.
UPDATE participants
SET agent_id = (
  SELECT min(a.uid) FROM agent_run_snapshots r
  JOIN agents a ON a.id = r.agent_id
  JOIN turns t ON t.id = r.run_id
  JOIN sessions se ON se.id = t.session_id
  WHERE se.participant_id = participants.id)
WHERE agent_id = '' AND EXISTS (
  SELECT 1 FROM agent_run_snapshots r
  JOIN turns t ON t.id = r.run_id
  JOIN sessions se ON se.id = t.session_id
  WHERE se.participant_id = participants.id);

-- Refuse the upgrade if any run would then be attributed to another agent than
-- its snapshot names. The pre-migration backup and this table stay untouched.
CREATE TEMP TABLE migration_042_attribution (lost INTEGER NOT NULL CHECK (lost = 0));
INSERT INTO migration_042_attribution
SELECT count(*) FROM agent_run_snapshots r
JOIN agents a ON a.id = r.agent_id
JOIN turns t ON t.id = r.run_id
JOIN sessions se ON se.id = t.session_id
JOIN participants p ON p.id = se.participant_id
WHERE p.agent_id <> a.uid;
DROP TABLE migration_042_attribution;

DROP TABLE agent_run_snapshots;
