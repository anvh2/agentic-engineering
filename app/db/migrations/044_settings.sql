-- Configuration module: one settings table replaces desktop_settings,
-- desktop_preferences and harness_settings, and the one-time browser import
-- ledger (desktop_imports) is retired with the importer it guarded.
-- The key set is closed: a key outside it cannot be stored. Currency (always
-- USD) and persistent_sessions (unused since ADR-015) are not carried over.
CREATE TABLE settings (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  CONSTRAINT chk_settings_key CHECK (key IN (
    'budget_cents', 'budget_enforcement', 'native_profile', 'knowledge_loading', 'selected_project',
    'harness.Claude.executable_path', 'harness.Codex.executable_path')),
  CONSTRAINT chk_settings_budget_cents CHECK (key <> 'budget_cents' OR (value <> '' AND value NOT GLOB '*[^0-9]*')),
  CONSTRAINT chk_settings_budget_enforcement CHECK (key <> 'budget_enforcement' OR value IN ('WARN', 'HARD')),
  CONSTRAINT chk_settings_native_profile CHECK (key <> 'native_profile' OR value IN ('NATIVE', 'LEAN')),
  CONSTRAINT chk_settings_knowledge_loading CHECK (key <> 'knowledge_loading' OR value IN ('MANIFEST_FIRST', 'FULL_BOOTSTRAP'))
) WITHOUT ROWID;

INSERT INTO settings(key, value, updated_at)
SELECT 'budget_cents', CAST(budget_cents AS TEXT), strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM desktop_settings WHERE id = 1
UNION ALL
SELECT 'budget_enforcement', budget_enforcement, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM desktop_settings WHERE id = 1
UNION ALL
SELECT 'native_profile', native_profile, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM desktop_settings WHERE id = 1
UNION ALL
SELECT 'knowledge_loading', knowledge_loading, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM desktop_settings WHERE id = 1
UNION ALL
SELECT 'selected_project', value, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM desktop_preferences WHERE name = 'SELECTED_PROJECT'
UNION ALL
SELECT 'harness.' || harness || '.executable_path', executable_path, strftime('%Y-%m-%dT%H:%M:%SZ', 'now') FROM harness_settings;

DROP TABLE desktop_settings;
DROP TABLE desktop_preferences;
DROP TABLE harness_settings;
DROP TABLE desktop_imports;
