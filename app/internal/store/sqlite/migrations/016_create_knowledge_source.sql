-- The selected global knowledge source is independent of Team membership.
CREATE TABLE knowledge_source (
  id INTEGER PRIMARY KEY CHECK(id = 1), -- Singleton selection.
  root TEXT NOT NULL, -- Absolute local source directory.
  repository TEXT NOT NULL DEFAULT '', -- Original repository URL, when applicable.
  ref TEXT NOT NULL DEFAULT '', -- Selected Git ref.
  manifest TEXT NOT NULL DEFAULT '' -- Manifest path.
);
