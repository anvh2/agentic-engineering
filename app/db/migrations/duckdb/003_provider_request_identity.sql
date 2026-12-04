-- Optional native provider request identity; NULL means unavailable.
-- Example: provider='CLAUDE', provider_request_id='req_example'.
ALTER TABLE usage_records ADD COLUMN provider_request_id VARCHAR;
-- Enforce one usage observation per known provider request.
-- Example lookup: WHERE provider = 'CLAUDE' AND provider_request_id = 'req_example'.
CREATE UNIQUE INDEX idx_usage_records_provider_request ON usage_records(provider, provider_request_id);
