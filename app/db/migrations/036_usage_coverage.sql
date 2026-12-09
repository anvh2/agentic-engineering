-- A usage row now says whether it covers the whole turn. PARTIAL rows are a lower bound: the turn was interrupted
-- before its terminal report, or the report used more than the turn's proven requests and the rest could not be
-- attributed (#125). A turn with a PARTIAL row is not fully measured. Rows written before this column are COMPLETE,
-- as they were read until now.
ALTER TABLE usage_records ADD COLUMN coverage TEXT NOT NULL DEFAULT 'COMPLETE' -- 'COMPLETE' or 'PARTIAL'; example 'COMPLETE'.
  CONSTRAINT chk_usage_records_coverage CHECK (coverage IN ('COMPLETE', 'PARTIAL'));
