-- Director-selected native CLI executables. A missing row means automatic discovery.
-- Example {"harness":"Claude","executable_path":"/opt/homebrew/bin/claude"}.
CREATE TABLE harness_settings (
  harness TEXT PRIMARY KEY NOT NULL, -- Native harness name; example 'Codex'.
  executable_path TEXT NOT NULL, -- Absolute or '~/' path; empty string means automatic discovery, example '/opt/homebrew/bin/codex'.
  CONSTRAINT chk_harness_settings_harness CHECK(harness IN ('Claude', 'Codex'))
);
