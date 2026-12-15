-- Configuration module: application settings are one table of named JSON
-- documents, each read and written whole as the typed Go struct of its category.
-- A column per setting meant a migration, a row type and generated code for
-- every new option. The key set is closed in the application, not in SQL.
-- The selected project is kept by its public uid; a uid that no longer names a
-- project means every project, which is what the application already did.
CREATE TABLE settings (
  key   TEXT PRIMARY KEY NOT NULL, -- Settings category; example 'desktop', 'harness_paths' or 'selected_project'.
  value TEXT NOT NULL, -- JSON document of the category; example {"budgetCents":1000,"budgetEnforcement":"HARD"}.
  CONSTRAINT chk_settings_value CHECK (json_valid(value))
);

INSERT INTO settings(key, value)
  SELECT 'desktop', json_object('budgetCents', budget_cents, 'budgetEnforcement', budget_enforcement,
                                'nativeProfile', native_profile, 'knowledgeLoading', knowledge_loading)
  FROM desktop_settings;

INSERT INTO settings(key, value)
  SELECT 'selected_project', json_quote(p.uid)
  FROM desktop_settings d JOIN projects p ON p.id = d.selected_project_id;

INSERT INTO settings(key, value)
  SELECT 'harness_paths', json_group_object(harness, executable_path)
  FROM harness_settings HAVING count(*) > 0;

DROP TABLE desktop_settings;
DROP TABLE harness_settings;
