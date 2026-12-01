-- Client request identity of the action that began an attempt, so a repeated
-- Start returns the original result instead of starting again (DB-05).
-- Attempts recorded before this migration have none.
ALTER TABLE execution_attempts ADD COLUMN request_id TEXT; -- UUID of the Director action; NULL for older attempts or callers without one, example '5b0c1f0e-6a6c-4a1e-9a55-6d1d6b4f2f10'.
-- One attempt per request; used by the insert in WHERE request_id = ? conflicts.
CREATE UNIQUE INDEX uq_execution_attempts_request_id ON execution_attempts(request_id) WHERE request_id IS NOT NULL;
