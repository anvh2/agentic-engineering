-- The original action constraint cannot express reuse, observed reads or
-- skipped candidates. Keep it for old readers and store the precise state in
-- a new nullable column. Existing rows retain their original meaning.
ALTER TABLE context_components ADD COLUMN action_v2 VARCHAR;
