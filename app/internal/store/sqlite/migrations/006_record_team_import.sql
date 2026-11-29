-- Records completion of one-time imports from legacy desktop state.
-- Example: {"source":"WORKING_TEAM","imported_at":"2026-11-29T08:00:00Z"}.
CREATE TABLE desktop_imports (
  source TEXT PRIMARY KEY NOT NULL, -- Stable migration source; example 'WORKING_TEAM'.
  imported_at TEXT NOT NULL -- UTC RFC3339 completion time; example '2026-11-29T08:00:00Z'.
);
