-- Delivery evidence (AEP-PLAN-3): verification evidence of a plan's integrated
-- revision, kept as append-only records bound to one repository and commit, and
-- the REPORT document type that names a plan, a verdict and the verified
-- commits. A report refers to its plan through documents.plan_id, so the links
-- table keeps its kinds.

-- documents is rebuilt: the type check gains REPORT and plan_id is new. Keys,
-- indexes and every reference from other tables are kept.
CREATE TABLE documents_rebuilt (
  id                INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid               TEXT NOT NULL, -- Stable identity across machines, a lower-case UUID.
  key               TEXT NOT NULL, -- Human-facing key, project key, type prefix and a number; example 'AEP-PLAN-1'.
  project_id        INTEGER NOT NULL, -- Owning project; example 1.
  type              TEXT NOT NULL, -- Classification only; example 'PLAN'.
  title             TEXT NOT NULL, -- Title of the latest revision; example 'Session continuity'.
  revision          INTEGER NOT NULL DEFAULT 1, -- Number of the latest revision; example 3.
  approved_revision INTEGER NOT NULL DEFAULT 0, -- Number of the latest approved revision; 0 when none is approved.
  orchestration     TEXT NOT NULL DEFAULT 'IDLE', -- Whether Antra starts the plan's ready issues: IDLE, RUNNING, PAUSED or STOPPED.
  follow_ups        TEXT NOT NULL DEFAULT 'OFF', -- Whether Antra gives the plan's Lead follow-up turns: OFF, ON or HELD.
  conversation_id   INTEGER, -- Direct conversation the document came from; NULL when created elsewhere.
  plan_id           INTEGER, -- The plan a REPORT verifies; NULL for every other type; example 4.
  author            TEXT NOT NULL, -- Who created it, the Owner or an agent username; example 'lead'.
  version           INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at        DATETIME NOT NULL, -- UTC creation time; example '2026-12-25T08:00:00Z'.
  updated_at        DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-25T08:05:00Z'.
  CONSTRAINT uq_documents_uid UNIQUE (uid),
  CONSTRAINT uq_documents_key UNIQUE (key),
  CONSTRAINT fk_documents_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_documents_conversation_id FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE SET NULL,
  CONSTRAINT fk_documents_plan_id FOREIGN KEY (plan_id) REFERENCES documents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_documents_type CHECK (type IN ('PLAN', 'DESIGN', 'DECISION', 'SPECIFICATION', 'GUIDELINE', 'RETROSPECTIVE', 'GENERAL', 'REPORT')),
  CONSTRAINT chk_documents_title CHECK (title <> ''),
  CONSTRAINT chk_documents_revision CHECK (revision > 0 AND approved_revision >= 0 AND approved_revision <= revision),
  CONSTRAINT chk_documents_orchestration CHECK (orchestration IN ('IDLE', 'RUNNING', 'PAUSED', 'STOPPED')),
  CONSTRAINT chk_documents_follow_ups CHECK (follow_ups IN ('OFF', 'ON', 'HELD')),
  CONSTRAINT chk_documents_plan_id CHECK ((type = 'REPORT') = (plan_id IS NOT NULL) AND (plan_id IS NULL OR plan_id <> id)),
  CONSTRAINT chk_documents_version CHECK (version > 0)
);

INSERT INTO documents_rebuilt(id, uid, key, project_id, type, title, revision, approved_revision, orchestration, follow_ups, conversation_id, plan_id, author, version, created_at, updated_at)
  SELECT id, uid, key, project_id, type, title, revision, approved_revision, orchestration, follow_ups, conversation_id, NULL, author, version, created_at, updated_at
  FROM documents;

-- Every document, revision and link survives the rebuild or the migration stops.
CREATE TABLE migration_guard (
  lost_documents INTEGER NOT NULL CHECK (lost_documents = 0)
);
INSERT INTO migration_guard SELECT (SELECT count(*) FROM documents) - (SELECT count(*) FROM documents_rebuilt);
DROP TABLE migration_guard;

DROP TABLE documents;
ALTER TABLE documents_rebuilt RENAME TO documents;
CREATE INDEX ix_documents_project_id ON documents(project_id, updated_at);
CREATE INDEX ix_documents_plan_id ON documents(plan_id) WHERE plan_id IS NOT NULL;

-- A report verifies a plan of its own project; plan_id never changes.
CREATE TRIGGER trg_documents_report_plan
BEFORE INSERT ON documents
WHEN NEW.plan_id IS NOT NULL
BEGIN
  SELECT RAISE(ABORT, 'a report belongs to a plan of its own project')
  WHERE NOT EXISTS (SELECT 1 FROM documents WHERE id = NEW.plan_id AND type = 'PLAN' AND project_id = NEW.project_id);
END;

CREATE TRIGGER trg_documents_report_plan_kept
BEFORE UPDATE OF plan_id ON documents
WHEN NEW.plan_id IS NOT OLD.plan_id
BEGIN
  SELECT RAISE(ABORT, 'the plan of a report does not change');
END;

-- A report revision records its verdict and the commits it verified. The
-- immutability trigger covers the new column.
ALTER TABLE document_revisions ADD COLUMN subject TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(subject) AND json_type(subject) = 'object'); -- REPORT revisions: JSON {verdict, commits: [{repository_id, repository, sha}]}; '{}' for every other type; example '{"verdict":"READY","commits":[{"repository_id":1,"repository":"api","sha":"0123456789abcdef0123456789abcdef01234567"}]}'.

DROP TRIGGER trg_document_revisions_immutable;
CREATE TRIGGER trg_document_revisions_immutable
BEFORE UPDATE OF uid, document_id, number, base, title, content, content_sha256, subject, author, actor, note, created_at ON document_revisions
BEGIN
  SELECT RAISE(ABORT, 'document revisions are immutable');
END;

-- Evidence is written once and never changed or deleted: a later check is a
-- new record, and the composed view reads the latest per commit.
CREATE TABLE evidence (
  id           INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid          TEXT NOT NULL, -- Stable identity across machines, a lower-case UUID.
  project_id   INTEGER NOT NULL, -- Project of the plan; example 1.
  document_id  INTEGER NOT NULL, -- The plan the evidence verifies; example 4.
  number       INTEGER NOT NULL, -- Number within the plan, from 1; the key is 'EV-' and the number; example 3.
  kind         TEXT NOT NULL, -- CI, CHECK, SCREENSHOT or NOTE.
  provenance   TEXT NOT NULL, -- ANTRA when Antra read it (CI), AGENT when an agent reported it.
  recorded_by  TEXT NOT NULL, -- Username of the agent that recorded it, or 'antra'; example 'dev'.
  role         TEXT NOT NULL, -- Name of the recorder's role when it was recorded; example 'Developer'.
  repository_id INTEGER, -- Repository the evidence is about; NULL only for a NOTE.
  commit_sha   TEXT NOT NULL DEFAULT '', -- Full commit hash the evidence was gathered at; empty only without a repository.
  dirty        INTEGER NOT NULL DEFAULT 0, -- 1 when the working tree had uncommitted changes, so the commit does not describe what ran.
  summary      TEXT NOT NULL, -- The command, the caption, the note body or the CI summary.
  detail       TEXT NOT NULL DEFAULT '{}', -- JSON: exit code, duration, scenario, PR number and URL, CI check list; example '{"exit_code":0,"duration_ms":4200}'.
  output       TEXT NOT NULL DEFAULT '', -- Tail of the command output, at most 16 KB.
  image        BLOB, -- SCREENSHOT: PNG or JPEG bytes, at most 2 MB; NULL otherwise.
  image_mime   TEXT NOT NULL DEFAULT '', -- 'image/png' or 'image/jpeg' for a screenshot; empty otherwise.
  image_sha256 TEXT NOT NULL DEFAULT '', -- Hex SHA-256 of the image; empty without one.
  created_at   DATETIME NOT NULL, -- UTC creation time; example '2026-12-26T09:00:00Z'.
  CONSTRAINT uq_evidence_uid UNIQUE (uid),
  CONSTRAINT uq_evidence_number UNIQUE (document_id, number),
  CONSTRAINT fk_evidence_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_evidence_document_id FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE RESTRICT,
  CONSTRAINT fk_evidence_repository_id FOREIGN KEY (repository_id) REFERENCES repositories(id) ON DELETE RESTRICT,
  CONSTRAINT chk_evidence_number CHECK (number > 0),
  CONSTRAINT chk_evidence_kind CHECK (kind IN ('CI', 'CHECK', 'SCREENSHOT', 'NOTE')),
  CONSTRAINT chk_evidence_provenance CHECK (provenance IN ('ANTRA', 'AGENT')),
  CONSTRAINT chk_evidence_repository CHECK (repository_id IS NOT NULL OR kind = 'NOTE'),
  CONSTRAINT chk_evidence_commit CHECK ((repository_id IS NULL) = (commit_sha = '')),
  CONSTRAINT chk_evidence_dirty CHECK (dirty IN (0, 1)),
  CONSTRAINT chk_evidence_detail CHECK (json_valid(detail) AND json_type(detail) = 'object'),
  CONSTRAINT chk_evidence_output CHECK (length(CAST(output AS BLOB)) <= 16384),
  CONSTRAINT chk_evidence_image CHECK ((kind = 'SCREENSHOT') = (image IS NOT NULL) AND (image IS NULL OR (length(image) <= 2097152 AND image_mime IN ('image/png', 'image/jpeg') AND image_sha256 <> '')))
);

CREATE INDEX ix_evidence_document_id ON evidence(document_id, number);
CREATE INDEX ix_evidence_commit ON evidence(document_id, repository_id, commit_sha);

-- Evidence belongs to a plan, and its repository is one the plan's project links.
CREATE TRIGGER trg_evidence_plan
BEFORE INSERT ON evidence
BEGIN
  SELECT RAISE(ABORT, 'evidence belongs to a plan of its own project')
  WHERE NOT EXISTS (SELECT 1 FROM documents WHERE id = NEW.document_id AND type = 'PLAN' AND project_id = NEW.project_id);
  SELECT RAISE(ABORT, 'the evidence repository is not linked to the project')
  WHERE NEW.repository_id IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM project_repositories WHERE project_id = NEW.project_id AND repository_id = NEW.repository_id);
END;

CREATE TRIGGER trg_evidence_immutable
BEFORE UPDATE ON evidence
BEGIN
  SELECT RAISE(ABORT, 'evidence is immutable');
END;

CREATE TRIGGER trg_evidence_kept
BEFORE DELETE ON evidence
BEGIN
  SELECT RAISE(ABORT, 'evidence is never deleted');
END;
