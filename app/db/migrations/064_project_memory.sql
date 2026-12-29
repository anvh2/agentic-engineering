-- Project Memory (AEP-DESIGN-1, ADR-028): a section index over what a project
-- already holds, and the document a newer one replaces. The index is derived:
-- every row can be rebuilt from documents, executions and messages, and is
-- when its format changes (PRAGMA user_version holds the format).

-- The document this one replaces. It takes effect only when the Owner approves
-- this document, so an agent cannot retire a decision; example 4.
ALTER TABLE documents ADD COLUMN supersedes_id INTEGER
  CONSTRAINT fk_documents_supersedes_id REFERENCES documents(id) ON DELETE RESTRICT;

-- Tells whether a document is replaced; example supersedes_id = 4.
CREATE INDEX idx_documents_supersedes_id ON documents(supersedes_id) WHERE supersedes_id IS NOT NULL;

-- A document replaces another one of its own project; the choice never changes.
CREATE TRIGGER trg_documents_supersedes
BEFORE INSERT ON documents
WHEN NEW.supersedes_id IS NOT NULL
BEGIN
  SELECT RAISE(ABORT, 'a document replaces a document of its project')
  WHERE NOT EXISTS (SELECT 1 FROM documents WHERE id = NEW.supersedes_id AND project_id = NEW.project_id);
END;

CREATE TRIGGER trg_documents_supersedes_fixed
BEFORE UPDATE OF supersedes_id ON documents
WHEN OLD.supersedes_id IS NOT NEW.supersedes_id
BEGIN
  SELECT RAISE(ABORT, 'the document a document replaces is fixed');
END;

-- One section of the approved revision or a newer draft of a document, or of
-- the outcome of an accepted execution. Its text is in memory_text under the
-- same id, its project is that of the source. Rows are replaced in the transaction that changes their source.
-- Example: {"id":7,"document_id":2,"revision":3,"execution_id":null,"number":4,"bytes":812}
CREATE TABLE memory_sections (
  id           INTEGER PRIMARY KEY, -- Row of memory_text; example 7.
  document_id  INTEGER, -- The document; NULL for an outcome; example 2.
  revision     INTEGER NOT NULL DEFAULT 0, -- The document's revision; 0 for an outcome; example 3.
  execution_id INTEGER, -- The accepted execution of an outcome; NULL for a document; example 83.
  number       INTEGER NOT NULL, -- Position in the source, from 1; example 4.
  bytes        INTEGER NOT NULL, -- Size of the text, so a result can state it; example 812.
  CONSTRAINT uq_memory_sections_document UNIQUE (document_id, revision, number),
  CONSTRAINT uq_memory_sections_execution UNIQUE (execution_id, number),
  CONSTRAINT fk_memory_sections_document_id FOREIGN KEY (document_id) REFERENCES documents(id) ON DELETE CASCADE,
  CONSTRAINT fk_memory_sections_execution_id FOREIGN KEY (execution_id) REFERENCES executions(id) ON DELETE CASCADE,
  CONSTRAINT chk_memory_sections_source CHECK ((document_id IS NULL) <> (execution_id IS NULL)),
  CONSTRAINT chk_memory_sections_revision CHECK ((document_id IS NULL) = (revision = 0)),
  CONSTRAINT chk_memory_sections_number CHECK (number > 0 AND bytes >= 0)
);

-- The searched text: title of the source, heading path and body. FTS5 keeps
-- the only copy of a section's text the index needs. Words are stemmed and
-- compared without diacritics.
-- Example: {"rowid":7,"title":"Session continuity","heading":"Design > Resume","body":"A resumed session..."}
CREATE VIRTUAL TABLE memory_text USING fts5(title, heading, body, tokenize = 'porter unicode61 remove_diacritics 2');

CREATE TRIGGER trg_memory_sections_deleted
AFTER DELETE ON memory_sections
BEGIN
  DELETE FROM memory_text WHERE rowid = OLD.id;
END;
