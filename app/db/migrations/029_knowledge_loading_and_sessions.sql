-- How much knowledge a new native session is given up front, and whether native
-- processes may outlive a turn. Both are additive and defaulted, so a build that
-- predates these columns simply never reads them and no data is rewritten.
ALTER TABLE desktop_settings ADD COLUMN knowledge_loading TEXT NOT NULL DEFAULT 'MANIFEST_FIRST'
  CONSTRAINT chk_desktop_settings_knowledge_loading CHECK(knowledge_loading IN ('MANIFEST_FIRST', 'FULL_BOOTSTRAP')); -- MANIFEST_FIRST injects Engineering DNA, the role and approved rules, and lists the rest from the manifest to be read on demand; FULL_BOOTSTRAP injects every bootstrap document that fits the 24 KB budget.
ALTER TABLE desktop_settings ADD COLUMN persistent_sessions TEXT NOT NULL DEFAULT 'OFF'
  CONSTRAINT chk_desktop_settings_persistent_sessions CHECK(persistent_sessions IN ('OFF', 'ON')); -- OFF runs one native process per turn (the existing path); ON keeps a Claude process per participant between turns and falls back to the per-turn path on any failure.
