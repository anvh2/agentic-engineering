-- Global documents and local drafts are independent of imported source files.
CREATE TABLE global_knowledge (
  kind TEXT NOT NULL, -- Document namespace; example 'DOCUMENT' or 'DRAFT'.
  name TEXT NOT NULL, -- Document title or source-qualified draft key.
  content TEXT NOT NULL, -- User-authored document text.
  CONSTRAINT pk_global_knowledge PRIMARY KEY(kind, name),
  CONSTRAINT chk_global_knowledge_kind CHECK(kind IN ('DOCUMENT', 'DRAFT'))
);
