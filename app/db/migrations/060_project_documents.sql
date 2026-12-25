-- Project documents (ADR-022): Markdown documents that belong to a project,
-- not to a repository or conversation. Content lives in append-only
-- revisions; the Owner approves a revision, and an approved revision never
-- changes. Identities are UUIDs so the records can be synced later.
CREATE TABLE documents (
  id                INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid               TEXT NOT NULL, -- Stable identity across machines, a lower-case UUID.
  key               TEXT NOT NULL, -- Human-facing key, project key, type prefix and a number; example 'AEP-PLAN-1'.
  project_id        INTEGER NOT NULL, -- Owning project; example 1.
  type              TEXT NOT NULL, -- Classification only; example 'PLAN'.
  title             TEXT NOT NULL, -- Title of the latest revision; example 'Session continuity'.
  revision          INTEGER NOT NULL DEFAULT 1, -- Number of the latest revision; example 3.
  approved_revision INTEGER NOT NULL DEFAULT 0, -- Number of the latest approved revision; 0 when none is approved.
  orchestration     TEXT NOT NULL DEFAULT 'IDLE', -- Whether Antra starts the plan's ready issues: IDLE, RUNNING, PAUSED or STOPPED.
  conversation_id   INTEGER, -- Direct conversation the document came from; NULL when created elsewhere.
  author            TEXT NOT NULL, -- Who created it, the Owner or an agent username; example 'lead'.
  version           INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at        DATETIME NOT NULL, -- UTC creation time; example '2026-12-25T08:00:00Z'.
  updated_at        DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-25T08:05:00Z'.
  CONSTRAINT uq_documents_uid UNIQUE (uid),
  CONSTRAINT uq_documents_key UNIQUE (key),
  CONSTRAINT fk_documents_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_documents_conversation_id FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE SET NULL,
  CONSTRAINT chk_documents_type CHECK (type IN ('PLAN', 'DESIGN', 'DECISION', 'SPECIFICATION', 'GUIDELINE', 'RETROSPECTIVE', 'GENERAL')),
  CONSTRAINT chk_documents_title CHECK (title <> ''),
  CONSTRAINT chk_documents_revision CHECK (revision > 0 AND approved_revision >= 0 AND approved_revision <= revision),
  CONSTRAINT chk_documents_orchestration CHECK (orchestration IN ('IDLE', 'RUNNING', 'PAUSED', 'STOPPED')),
  CONSTRAINT chk_documents_version CHECK (version > 0)
);

CREATE INDEX ix_documents_project_id ON documents(project_id, updated_at);

CREATE TABLE document_revisions (
  id             INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid            TEXT NOT NULL, -- Stable identity across machines, a lower-case UUID.
  document_id    INTEGER NOT NULL, -- The document; example 1.
  number         INTEGER NOT NULL, -- 1 for the first revision, then one more each edit; example 2.
  base           INTEGER NOT NULL DEFAULT 0, -- Revision this one was edited from, for conflict detection; 0 for the first.
  title          TEXT NOT NULL, -- Title at this revision; example 'Session continuity'.
  content        TEXT NOT NULL, -- Markdown body.
  content_sha256 TEXT NOT NULL, -- Hex SHA-256 of content, to compare copies without reading them.
  author         TEXT NOT NULL, -- The Owner or an agent username; example 'Owner'.
  actor          TEXT NOT NULL, -- HUMAN for the Owner, RUNTIME for an agent through the CLI.
  note           TEXT NOT NULL DEFAULT '', -- What changed, as the author put it; may be empty.
  approved_at    DATETIME, -- UTC time the Owner approved this revision; NULL while not approved.
  approved_by    TEXT NOT NULL DEFAULT '', -- Who approved it; empty while not approved.
  created_at     DATETIME NOT NULL, -- UTC creation time; example '2026-12-25T08:05:00Z'.
  CONSTRAINT uq_document_revisions_uid UNIQUE (uid),
  CONSTRAINT uq_document_revisions_number UNIQUE (document_id, number),
  CONSTRAINT fk_document_revisions_document_id FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_document_revisions_number CHECK (number > 0 AND base >= 0 AND base < number),
  CONSTRAINT chk_document_revisions_actor CHECK (actor IN ('HUMAN', 'RUNTIME'))
);

-- A revision is written once. Only its approval may be recorded, once.
CREATE TRIGGER trg_document_revisions_immutable
BEFORE UPDATE OF uid, document_id, number, base, title, content, content_sha256, author, actor, note, created_at ON document_revisions
BEGIN
  SELECT RAISE(ABORT, 'document revisions are immutable');
END;

CREATE TRIGGER trg_document_revisions_approved
BEFORE UPDATE OF approved_at, approved_by ON document_revisions
WHEN OLD.approved_at IS NOT NULL
BEGIN
  SELECT RAISE(ABORT, 'an approved document revision cannot change');
END;

CREATE TRIGGER trg_document_revisions_kept
BEFORE DELETE ON document_revisions
BEGIN
  SELECT RAISE(ABORT, 'document revisions are never deleted');
END;

CREATE TABLE document_links (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  document_id INTEGER NOT NULL, -- The document; example 1.
  revision    INTEGER NOT NULL, -- Revision the link refers to: the approved plan revision of an issue, the revision shown in a conversation.
  kind        TEXT NOT NULL, -- ISSUE or CONVERSATION.
  target_id   INTEGER NOT NULL, -- The issue id or conversation id; example 4.
  depends_on  TEXT NOT NULL DEFAULT '[]', -- ISSUE links: JSON array of issue ids that must be DONE first; example '[3]'.
  created_at  DATETIME NOT NULL, -- UTC creation time; example '2026-12-25T08:10:00Z'.
  CONSTRAINT fk_document_links_document_id FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_document_links_kind CHECK (kind IN ('ISSUE', 'CONVERSATION')),
  CONSTRAINT chk_document_links_revision CHECK (revision > 0),
  CONSTRAINT chk_document_links_depends_on CHECK (json_valid(depends_on) AND json_type(depends_on) = 'array')
);

-- An issue belongs to at most one plan; a conversation records each
-- revision it was shown once.
CREATE UNIQUE INDEX uq_document_links_issue ON document_links(target_id) WHERE kind = 'ISSUE';
CREATE UNIQUE INDEX uq_document_links_conversation ON document_links(target_id, document_id, revision) WHERE kind = 'CONVERSATION';
CREATE INDEX ix_document_links_document_id ON document_links(document_id, kind);
