-- Which native harness profile unattended turns start with. Additive and
-- defaulted: every existing database keeps today's behaviour (NATIVE, the
-- harness's own tools, skills and connectors) until the Director opts in.
ALTER TABLE desktop_settings ADD COLUMN native_profile TEXT NOT NULL DEFAULT 'NATIVE'
  CONSTRAINT chk_desktop_settings_native_profile CHECK(native_profile IN ('NATIVE', 'LEAN')); -- NATIVE leaves the harness unchanged; LEAN starts Claude with only this app's MCP server and with skills disabled.
