-- What the harness reported for one Director Chat reply. Chat replies are not
-- core turns, so their usage lived only in the UI and in no total (#199).
-- A reply stored before this migration, or one the harness reported no usage
-- for, has no row: unknown is never stored as zero (ADR-006).
-- Example {"message_id":7,"provider":"Claude","source":"ACP","input_tokens":1200,"output_tokens":80}.
CREATE TABLE chat_usage (
  message_id        INTEGER PRIMARY KEY, -- The AGENT reply this usage belongs to; one row per reply, example 7.
  provider          TEXT NOT NULL, -- Harness that answered; example 'Claude'.
  source            TEXT NOT NULL, -- Where the figures come from; 'ACP' for the prompt response, 'NATIVE_CLI' for the legacy process.
  input_tokens      INTEGER, -- Input tokens as the harness reported them (cache counts are separate fields only when it reports them); NULL when not reported, example 1200.
  cache_read        INTEGER, -- Cache read tokens; NULL when not reported, example 900.
  cache_write       INTEGER, -- Cache write tokens; NULL when not reported, example 0.
  output_tokens     INTEGER, -- Output tokens; NULL when not reported, example 80.
  cost_cumulative   REAL, -- The harness's cumulative session cost in USD at this reply; NULL when not reported, example 0.0123.
  cost_usd_estimate REAL, -- This reply's share of that cost, the difference to the previous reply of the same live session; NULL when it cannot be derived, example 0.0031.
  created_at        TEXT NOT NULL, -- UTC RFC3339 time; example '2026-12-12T09:00:00Z'.
  CONSTRAINT chk_chat_usage_provider CHECK (provider IN ('Claude', 'Codex')),
  CONSTRAINT chk_chat_usage_source CHECK (source IN ('ACP', 'NATIVE_CLI')),
  CONSTRAINT chk_chat_usage_counts CHECK (
    (input_tokens IS NULL OR input_tokens >= 0) AND (cache_read IS NULL OR cache_read >= 0) AND
    (cache_write IS NULL OR cache_write >= 0) AND (output_tokens IS NULL OR output_tokens >= 0)),
  CONSTRAINT chk_chat_usage_costs CHECK (
    (cost_cumulative IS NULL OR cost_cumulative >= 0) AND (cost_usd_estimate IS NULL OR cost_usd_estimate >= 0)),
  CONSTRAINT fk_chat_usage_message_id FOREIGN KEY (message_id) REFERENCES chat_messages(id) ON DELETE CASCADE
);
