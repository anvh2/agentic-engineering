-- Knowledge module: documents, drafts and the selected knowledge source share
-- one table. The singleton source becomes the SOURCE row whose content is the
-- JSON object {"root","repository","ref","manifest"}.
CREATE TABLE knowledge (
  kind    TEXT NOT NULL,
  name    TEXT NOT NULL,
  content TEXT NOT NULL,
  CONSTRAINT pk_knowledge PRIMARY KEY (kind, name),
  CONSTRAINT chk_knowledge_kind CHECK (kind IN ('DOCUMENT', 'DRAFT', 'SOURCE')),
  CONSTRAINT chk_knowledge_source CHECK (kind <> 'SOURCE' OR (name = 'selected' AND json_valid(content)))
);

INSERT INTO knowledge(kind, name, content) SELECT kind, name, content FROM global_knowledge;
INSERT INTO knowledge(kind, name, content)
SELECT 'SOURCE', 'selected', json_object('root', root, 'repository', repository, 'ref', ref, 'manifest', manifest)
FROM knowledge_source WHERE id = 1;

DROP TABLE global_knowledge;
DROP TABLE knowledge_source;
