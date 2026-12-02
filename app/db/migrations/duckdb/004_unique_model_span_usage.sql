-- Enforce one usage observation per model span at the database boundary.
-- Example predicate: WHERE span_id = 10. Duplicate historical rows fail migration.
CREATE UNIQUE INDEX idx_usage_records_span_id ON usage_records(span_id);
