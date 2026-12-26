-- Objectives (ADR-027): Project -> Objective -> Issue. An objective owns the
-- identity, orchestration, follow-ups, primary conversation and approvals of
-- an initiative; a plan is one of its documents. Its stage is derived from
-- its events and issues and never stored.
-- Example: {"id":1,"uid":"6f9a0c1e-0000-4000-8000-000000000001","key":"AEP-OBJ-1",
-- "project_id":1,"title":"Session continuity","description":"Why it matters",
-- "scope":"In: resume. Out: export.","orchestration":"RUNNING","follow_ups":"ON",
-- "conversation_id":6,"author":"lead","version":3}
CREATE TABLE objectives (
  id              INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid             TEXT NOT NULL, -- Stable identity, a lower-case UUID. An imported objective keeps its plan's, from which start and note keys derive.
  key             TEXT NOT NULL, -- Human-facing key, project key, OBJ and a number; example 'AEP-OBJ-1'.
  project_id      INTEGER NOT NULL, -- Owning project; example 1.
  title           TEXT NOT NULL, -- Short name of the outcome; example 'Session continuity'.
  description     TEXT NOT NULL DEFAULT '', -- Why and what, Markdown; empty means none.
  scope           TEXT NOT NULL DEFAULT '', -- What is in and out, Markdown; a change after approval needs a new approval.
  orchestration   TEXT NOT NULL DEFAULT 'IDLE', -- Whether Antra starts the ready issues: IDLE, RUNNING, PAUSED or STOPPED.
  follow_ups      TEXT NOT NULL DEFAULT 'OFF', -- Whether Antra gives the Lead follow-up turns: OFF, ON or HELD.
  conversation_id INTEGER, -- Primary conversation with the Lead; NULL while it has none; example 6.
  author          TEXT NOT NULL, -- Who created it, the Owner or an agent username; example 'lead'.
  version         INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at      DATETIME NOT NULL, -- UTC creation time; example '2026-12-27T08:00:00Z'.
  updated_at      DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-27T08:05:00Z'.
  CONSTRAINT uq_objectives_uid UNIQUE (uid),
  CONSTRAINT uq_objectives_key UNIQUE (key),
  CONSTRAINT uq_objectives_id_project_id UNIQUE (id, project_id), -- Target of the same-project foreign key of documents.
  CONSTRAINT fk_objectives_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_objectives_conversation_id FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE SET NULL,
  CONSTRAINT chk_objectives_title CHECK (title <> ''),
  CONSTRAINT chk_objectives_orchestration CHECK (orchestration IN ('IDLE', 'RUNNING', 'PAUSED', 'STOPPED')),
  CONSTRAINT chk_objectives_follow_ups CHECK (follow_ups IN ('OFF', 'ON', 'HELD')),
  CONSTRAINT chk_objectives_version CHECK (version > 0)
);

-- Lists a project's objectives, newest change first; example project_id = 1 ORDER BY updated_at DESC.
CREATE INDEX idx_objectives_project_id_updated_at ON objectives(project_id, updated_at);
-- Finds the objectives of a conversation before it is removed; example conversation_id = 6.
CREATE INDEX idx_objectives_conversation_id ON objectives(conversation_id) WHERE conversation_id IS NOT NULL;

-- The history of an objective, written once. The latest APPROVED event is the
-- authority for execution: its metadata holds the exact snapshot approved.
-- Example: {"id":2,"objective_id":1,"kind":"APPROVED","actor":"HUMAN","author":"Owner",
-- "metadata":{"title":"Session continuity","scope":"In: resume.","documents":[
-- {"document_id":2,"key":"AEP-PLAN-1","type":"PLAN","title":"Plan","revision":3,"content_sha256":"9f86d081"}]}}
CREATE TABLE objective_events (
  id           INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key and order; example 1.
  objective_id INTEGER NOT NULL, -- The objective; example 1.
  kind         TEXT NOT NULL, -- What happened; example 'APPROVED'.
  actor        TEXT NOT NULL, -- HUMAN for the Owner, RUNTIME for an agent or Antra.
  author       TEXT NOT NULL, -- The Owner, an agent username or 'antra'; example 'Owner'.
  -- Typed ObjectiveEventMetadata, only the keys the kind needs. reason and
  -- conversation_id: why, and where an agent's command came from. title,
  -- description, scope, orchestration, follow_ups: the new values, or what was
  -- approved. documents: approved revisions. issues and report: what was
  -- accepted. member: the document or issue that joined or left. import: the
  -- plan it came from; example {"import":{"plan_id":2,"plan_key":"AEP-PLAN-1"}}.
  metadata     TEXT NOT NULL DEFAULT '{}',
  created_at   DATETIME NOT NULL, -- UTC time; example '2026-12-27T08:05:00Z'.
  CONSTRAINT fk_objective_events_objective_id FOREIGN KEY (objective_id) REFERENCES objectives(id) ON DELETE RESTRICT,
  CONSTRAINT chk_objective_events_kind CHECK (kind IN ('CREATED', 'IMPORTED', 'UPDATED', 'APPROVED', 'ACCEPTED', 'MEMBER_ADDED', 'MEMBER_REMOVED')),
  CONSTRAINT chk_objective_events_actor CHECK (actor IN ('HUMAN', 'RUNTIME')),
  CONSTRAINT chk_objective_events_metadata CHECK (json_valid(metadata) AND json_type(metadata) = 'object')
);

-- Reads one objective's history and its approval in force; example objective_id = 1 AND kind = 'APPROVED' ORDER BY id DESC.
CREATE INDEX idx_objective_events_objective_id_kind ON objective_events(objective_id, kind, id);

CREATE TRIGGER trg_objective_events_immutable
BEFORE UPDATE ON objective_events
BEGIN
  SELECT RAISE(ABORT, 'objective events are immutable');
END;

CREATE TRIGGER trg_objective_events_kept
BEFORE DELETE ON objective_events
BEGIN
  SELECT RAISE(ABORT, 'objective events are never deleted');
END;

-- Every existing plan becomes the plan of one objective, which takes over its
-- UUID, title, author, orchestration, follow-ups and conversation. Description
-- and scope stay empty: they are not guessed from the plan's Markdown.
INSERT INTO objectives(uid, key, project_id, title, orchestration, follow_ups, conversation_id, author, version, created_at, updated_at)
  SELECT d.uid, p.key || '-OBJ-' || row_number() OVER (PARTITION BY d.project_id ORDER BY d.id), d.project_id, d.title,
    d.orchestration, d.follow_ups, d.conversation_id, d.author, 1, d.created_at, d.updated_at
  FROM documents d JOIN projects p ON p.id = d.project_id
  WHERE d.type = 'PLAN' ORDER BY d.id;

-- The mapping, kept for audit: which plan the objective came from, the state
-- it took over, the other objectives that share its conversation, and the
-- plan's issues that are in another project now and so stay standalone.
INSERT INTO objective_events(objective_id, kind, actor, author, metadata, created_at)
  SELECT o.id, 'IMPORTED', 'RUNTIME', 'antra', json_object('import', json_object(
      'plan_id', d.id, 'plan_key', d.key, 'plan_uid', d.uid, 'orchestration', d.orchestration, 'follow_ups', d.follow_ups,
      'conversation_id', d.conversation_id,
      'shares_conversation_with', json((SELECT coalesce(json_group_array(other.key), '[]') FROM objectives other
        WHERE other.conversation_id = o.conversation_id AND other.id <> o.id)),
      'excluded_issues', json((SELECT coalesce(json_group_array(i.key), '[]') FROM document_links l JOIN issues i ON i.id = l.target_id
        WHERE l.kind = 'ISSUE' AND l.document_id = d.id AND i.project_id <> d.project_id)))),
    strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
  FROM objectives o JOIN documents d ON d.uid = o.uid ORDER BY o.id;

-- The Owner's approval of the plan's revision, with its own date and name. A
-- plan that was never approved gets none.
INSERT INTO objective_events(objective_id, kind, actor, author, metadata, created_at)
  SELECT o.id, 'APPROVED', 'HUMAN', r.approved_by, json_object('title', r.title,
      'documents', json_array(json_object('document_id', d.id, 'key', d.key, 'type', d.type, 'title', r.title, 'revision', r.number, 'content_sha256', r.content_sha256))),
    r.approved_at
  FROM objectives o JOIN documents d ON d.uid = o.uid
  JOIN document_revisions r ON r.document_id = d.id AND r.number = d.approved_revision
  WHERE r.approved_at IS NOT NULL ORDER BY o.id;

-- Membership groups an issue under an objective. approval_id is separate: only
-- an issue planned under an approval may be started by Antra. Dependencies
-- move here from the plan's links, their only place from now on.
ALTER TABLE issues ADD COLUMN objective_id INTEGER REFERENCES objectives(id) ON DELETE RESTRICT; -- Objective the issue belongs to; NULL for a standalone issue; example 1.
ALTER TABLE issues ADD COLUMN approval_id INTEGER REFERENCES objective_events(id) ON DELETE RESTRICT; -- APPROVED event under which the issue was planned; NULL when it was only grouped; example 2.
ALTER TABLE issues ADD COLUMN depends_on TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(depends_on) AND json_type(depends_on) = 'array'); -- JSON array of issue ids that must be done or integrated first; example '[3]'.

-- Reads the issues of an objective; example objective_id = 1.
CREATE INDEX idx_issues_objective_id ON issues(objective_id) WHERE objective_id IS NOT NULL;

UPDATE issues SET
  depends_on = (SELECT l.depends_on FROM document_links l WHERE l.kind = 'ISSUE' AND l.target_id = issues.id),
  objective_id = (SELECT o.id FROM document_links l JOIN documents d ON d.id = l.document_id JOIN objectives o ON o.uid = d.uid
    WHERE l.kind = 'ISSUE' AND l.target_id = issues.id AND d.project_id = issues.project_id)
  WHERE id IN (SELECT target_id FROM document_links WHERE kind = 'ISSUE');
UPDATE issues SET approval_id = (SELECT e.id FROM objective_events e WHERE e.objective_id = issues.objective_id AND e.kind = 'APPROVED')
  WHERE objective_id IS NOT NULL;

-- A trigger and not a composite foreign key, which SQLite can only add by
-- rebuilding issues, the table most others refer to.
CREATE TRIGGER trg_issues_objective_insert
BEFORE INSERT ON issues
WHEN NEW.objective_id IS NOT NULL
BEGIN
  SELECT RAISE(ABORT, 'an issue belongs to an objective of its own project')
  WHERE NOT EXISTS (SELECT 1 FROM objectives WHERE id = NEW.objective_id AND project_id = NEW.project_id);
END;

CREATE TRIGGER trg_issues_objective_update
BEFORE UPDATE OF objective_id, project_id ON issues
WHEN NEW.objective_id IS NOT NULL
BEGIN
  SELECT RAISE(ABORT, 'an issue belongs to an objective of its own project')
  WHERE NOT EXISTS (SELECT 1 FROM objectives WHERE id = NEW.objective_id AND project_id = NEW.project_id);
END;

-- documents is rebuilt: objective_id is new, and orchestration and follow_ups
-- leave with their objective. Keys, indexes and references are kept.
-- Example: {"id":2,"uid":"6f9a0c1e-0000-4000-8000-000000000001","key":"AEP-PLAN-1",
-- "project_id":1,"objective_id":1,"type":"PLAN","title":"Session continuity",
-- "revision":3,"approved_revision":3,"conversation_id":6,"plan_id":null,"author":"lead","version":5}
CREATE TABLE documents_rebuilt (
  id                INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  uid               TEXT NOT NULL, -- Stable identity across machines, a lower-case UUID.
  key               TEXT NOT NULL, -- Human-facing key, project key, type prefix and a number; example 'AEP-PLAN-1'.
  project_id        INTEGER NOT NULL, -- Owning project; example 1.
  objective_id      INTEGER, -- Objective the document belongs to, always set for a PLAN; NULL for a standalone document; example 1.
  type              TEXT NOT NULL, -- Classification only; example 'PLAN'.
  title             TEXT NOT NULL, -- Title of the latest revision; example 'Session continuity'.
  revision          INTEGER NOT NULL DEFAULT 1, -- Number of the latest revision; example 3.
  approved_revision INTEGER NOT NULL DEFAULT 0, -- Number of the latest approved revision; 0 when none is approved.
  conversation_id   INTEGER, -- Direct conversation the document came from; NULL when created elsewhere; example 6.
  plan_id           INTEGER, -- The plan a REPORT verifies; NULL for every other type; example 4.
  author            TEXT NOT NULL, -- Who created it, the Owner or an agent username; example 'lead'.
  version           INTEGER NOT NULL DEFAULT 1, -- Optimistic concurrency version; example 1.
  created_at        DATETIME NOT NULL, -- UTC creation time; example '2026-12-25T08:00:00Z'.
  updated_at        DATETIME NOT NULL, -- UTC time of the last change; example '2026-12-25T08:05:00Z'.
  CONSTRAINT uq_documents_uid UNIQUE (uid),
  CONSTRAINT uq_documents_key UNIQUE (key),
  CONSTRAINT fk_documents_project_id FOREIGN KEY (project_id) REFERENCES projects(id) ON DELETE RESTRICT,
  CONSTRAINT fk_documents_objective_id FOREIGN KEY (objective_id, project_id) REFERENCES objectives(id, project_id) ON DELETE RESTRICT,
  CONSTRAINT fk_documents_conversation_id FOREIGN KEY (conversation_id) REFERENCES conversations(id) ON DELETE SET NULL,
  CONSTRAINT fk_documents_plan_id FOREIGN KEY (plan_id) REFERENCES documents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_documents_type CHECK (type IN ('PLAN', 'DESIGN', 'DECISION', 'SPECIFICATION', 'GUIDELINE', 'RETROSPECTIVE', 'GENERAL', 'REPORT')),
  CONSTRAINT chk_documents_title CHECK (title <> ''),
  CONSTRAINT chk_documents_revision CHECK (revision > 0 AND approved_revision >= 0 AND approved_revision <= revision),
  CONSTRAINT chk_documents_objective_id CHECK (type NOT IN ('PLAN', 'REPORT') OR objective_id IS NOT NULL),
  CONSTRAINT chk_documents_plan_id CHECK ((type = 'REPORT') = (plan_id IS NOT NULL) AND (plan_id IS NULL OR plan_id <> id)),
  CONSTRAINT chk_documents_version CHECK (version > 0)
);

INSERT INTO documents_rebuilt(id, uid, key, project_id, objective_id, type, title, revision, approved_revision, conversation_id, plan_id, author, version, created_at, updated_at)
  SELECT d.id, d.uid, d.key, d.project_id, o.id, d.type, d.title, d.revision, d.approved_revision, d.conversation_id, d.plan_id, d.author, d.version, d.created_at, d.updated_at
  FROM documents d LEFT JOIN documents plan ON plan.id = CASE d.type WHEN 'PLAN' THEN d.id ELSE d.plan_id END
  LEFT JOIN objectives o ON o.uid = plan.uid;

-- document_links is rebuilt without depends_on. An ISSUE link is only the
-- trace of the plan revision an issue was created from.
-- Example: {"id":5,"document_id":2,"revision":3,"kind":"ISSUE","target_id":4}
CREATE TABLE document_links_rebuilt (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- Internal key; example 1.
  document_id INTEGER NOT NULL, -- The document; example 1.
  revision    INTEGER NOT NULL, -- Revision the link refers to: the approved plan revision of an issue, the revision shown in a conversation; example 3.
  kind        TEXT NOT NULL, -- ISSUE or CONVERSATION.
  target_id   INTEGER NOT NULL, -- The issue id or conversation id; example 4.
  created_at  DATETIME NOT NULL, -- UTC creation time; example '2026-12-25T08:10:00Z'.
  CONSTRAINT fk_document_links_document_id FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE RESTRICT,
  CONSTRAINT chk_document_links_kind CHECK (kind IN ('ISSUE', 'CONVERSATION')),
  CONSTRAINT chk_document_links_revision CHECK (revision > 0)
);
INSERT INTO document_links_rebuilt(id, document_id, revision, kind, target_id, created_at)
  SELECT id, document_id, revision, kind, target_id, created_at FROM document_links;

-- Every document and link survives, every approved plan has its approval, and
-- every plan issue is a planned member with its own dependencies or a recorded
-- exclusion. Otherwise the migration stops and changes nothing.
CREATE TABLE migration_guard (
  lost INTEGER NOT NULL CHECK (lost = 0)
);
INSERT INTO migration_guard SELECT (SELECT count(*) FROM documents) - (SELECT count(*) FROM documents_rebuilt);
INSERT INTO migration_guard SELECT (SELECT count(*) FROM document_links) - (SELECT count(*) FROM document_links_rebuilt);
INSERT INTO migration_guard SELECT (SELECT count(*) FROM documents WHERE type = 'PLAN' AND approved_revision > 0)
  - (SELECT count(*) FROM objective_events WHERE kind = 'APPROVED');
INSERT INTO migration_guard SELECT (SELECT count(*) FROM document_links l JOIN issues i ON i.id = l.target_id WHERE l.kind = 'ISSUE')
  - (SELECT count(*) FROM issues WHERE objective_id IS NOT NULL AND approval_id IS NOT NULL)
  - (SELECT coalesce(sum(json_array_length(metadata, '$.import.excluded_issues')), 0) FROM objective_events WHERE kind = 'IMPORTED');
INSERT INTO migration_guard SELECT count(*) FROM document_links l JOIN issues i ON i.id = l.target_id WHERE l.kind = 'ISSUE' AND l.depends_on <> i.depends_on;
DROP TABLE migration_guard;

-- This trigger names documents, so it cannot exist while the table is replaced.
DROP TRIGGER trg_evidence_plan;
DROP TABLE document_links;
DROP TABLE documents;
ALTER TABLE documents_rebuilt RENAME TO documents;
ALTER TABLE document_links_rebuilt RENAME TO document_links;

-- Lists a project's documents, newest change first; example project_id = 1 ORDER BY updated_at DESC.
CREATE INDEX ix_documents_project_id ON documents(project_id, updated_at);
-- Finds the reports of a plan; example plan_id = 4.
CREATE INDEX ix_documents_plan_id ON documents(plan_id) WHERE plan_id IS NOT NULL;
-- Reads the documents of an objective; example objective_id = 1.
CREATE INDEX idx_documents_objective_id ON documents(objective_id) WHERE objective_id IS NOT NULL;
-- An objective has one plan, which is revised and not replaced; example objective_id = 1 AND type = 'PLAN'.
CREATE UNIQUE INDEX uq_documents_objective_id_plan ON documents(objective_id) WHERE type = 'PLAN';
-- An issue is created from at most one plan; example target_id = 4 AND kind = 'ISSUE'.
CREATE UNIQUE INDEX uq_document_links_issue ON document_links(target_id) WHERE kind = 'ISSUE';
-- A conversation records each revision it was shown once; example target_id = 6 AND kind = 'CONVERSATION'.
CREATE UNIQUE INDEX uq_document_links_conversation ON document_links(target_id, document_id, revision) WHERE kind = 'CONVERSATION';
-- Reads the links of a document by kind; example document_id = 2 AND kind = 'ISSUE'.
CREATE INDEX ix_document_links_document_id ON document_links(document_id, kind);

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

CREATE TRIGGER trg_evidence_plan
BEFORE INSERT ON evidence
BEGIN
  SELECT RAISE(ABORT, 'evidence belongs to a plan of its own project')
  WHERE NOT EXISTS (SELECT 1 FROM documents WHERE id = NEW.document_id AND type = 'PLAN' AND project_id = NEW.project_id);
  SELECT RAISE(ABORT, 'the evidence repository is not linked to the project')
  WHERE NEW.repository_id IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM project_repositories WHERE project_id = NEW.project_id AND repository_id = NEW.repository_id);
END;

-- Whether a revision changes what the Owner approved. A material one holds
-- back new planned issues until the objective is approved again.
ALTER TABLE document_revisions ADD COLUMN impact TEXT NOT NULL DEFAULT 'MATERIAL' CHECK (impact IN ('MATERIAL', 'MINOR')); -- What the author said about the change; not stated means MATERIAL.

DROP TRIGGER trg_document_revisions_immutable;
CREATE TRIGGER trg_document_revisions_immutable
BEFORE UPDATE OF uid, document_id, number, base, title, content, content_sha256, subject, impact, author, actor, note, created_at ON document_revisions
BEGIN
  SELECT RAISE(ABORT, 'document revisions are immutable');
END;
