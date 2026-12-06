-- A turn's usage now records the largest input context a single model request carried, next to the totals. Totals
-- sum every request of the turn, so they measure repeated processing, not how much context the model held; the peak
-- is that context. NULL for rows written before this column and when the stream did not show the turn's requests.
ALTER TABLE usage_records ADD COLUMN peak_context INTEGER -- Largest uncached input + cache read + cache write of one request; NULL when unknown, otherwise example 65410.
  CONSTRAINT chk_usage_records_peak_context CHECK (peak_context IS NULL OR peak_context >= 0);
