-- Lead follow-ups (ADR-024): whether Antra gives a plan's Lead a turn when
-- something it must act on happens to the plan's issues. Off until the Owner
-- turns it on; HELD is off after a provider limit, until the Owner acts.
ALTER TABLE documents ADD COLUMN follow_ups TEXT NOT NULL DEFAULT 'OFF'
  CHECK (follow_ups IN ('OFF', 'ON', 'HELD'));
