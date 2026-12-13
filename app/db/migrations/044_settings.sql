-- Configuration module: the application settings stay one typed row. The
-- selected project becomes a column of it instead of a name and value table,
-- the unused currency (always USD) and persistent_sessions (unused since
-- ADR-015) columns go, and the one-time browser import ledger is retired with
-- the importer it guarded. harness_settings is unchanged.
-- The application settings; one row. Example {"id":1,"budget_cents":500,"budget_enforcement":"HARD",
-- "native_profile":"LEAN","knowledge_loading":"MANIFEST_FIRST","selected_project_id":"project-1"}.
CREATE TABLE desktop_settings_rebuilt (
  id                  INTEGER PRIMARY KEY, -- Singleton key; example 1.
  budget_cents        INTEGER NOT NULL DEFAULT 0, -- Estimated cost budget per issue in USD cents; 0 means no budget; example 1000.
  budget_enforcement  TEXT NOT NULL DEFAULT 'WARN', -- WARN records and shows when the budget is passed, HARD stops before the next turn; example 'HARD'.
  native_profile      TEXT NOT NULL DEFAULT 'NATIVE', -- NATIVE leaves the harness as configured, LEAN starts Claude with only this app's MCP server; example 'LEAN'.
  knowledge_loading   TEXT NOT NULL DEFAULT 'MANIFEST_FIRST', -- What a new native session is given up front, MANIFEST_FIRST or FULL_BOOTSTRAP; example 'MANIFEST_FIRST'.
  selected_project_id TEXT REFERENCES projects(id) ON DELETE SET NULL, -- Project the Director last selected; NULL means every project; example 'project-1'.
  CONSTRAINT chk_desktop_settings_singleton CHECK (id = 1),
  CONSTRAINT chk_desktop_settings_budget_cents CHECK (budget_cents >= 0),
  CONSTRAINT chk_desktop_settings_budget_enforcement CHECK (budget_enforcement IN ('WARN', 'HARD')),
  CONSTRAINT chk_desktop_settings_native_profile CHECK (native_profile IN ('NATIVE', 'LEAN')),
  CONSTRAINT chk_desktop_settings_knowledge_loading CHECK (knowledge_loading IN ('MANIFEST_FIRST', 'FULL_BOOTSTRAP'))
);

INSERT INTO desktop_settings_rebuilt(id, budget_cents, budget_enforcement, native_profile, knowledge_loading)
  SELECT id, budget_cents, budget_enforcement, native_profile, knowledge_loading FROM desktop_settings;
-- A selection may have been saved before any setting was.
INSERT INTO desktop_settings_rebuilt(id) SELECT 1 WHERE NOT EXISTS (SELECT 1 FROM desktop_settings_rebuilt);
-- 'all' and a project that no longer exists both mean every project.
UPDATE desktop_settings_rebuilt SET selected_project_id = (
  SELECT p.id FROM desktop_preferences d JOIN projects p ON p.id = d.value WHERE d.name = 'SELECTED_PROJECT');

DROP TABLE desktop_settings;
DROP TABLE desktop_preferences;
DROP TABLE desktop_imports;
ALTER TABLE desktop_settings_rebuilt RENAME TO desktop_settings;
