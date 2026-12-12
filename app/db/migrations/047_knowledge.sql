-- Knowledge module: documents, drafts and the selected knowledge source share
-- one table. The singleton source becomes the SOURCE row whose content is the
-- JSON object {"root","repository","ref","manifest"}.
CREATE TABLE knowledge (
  kind    TEXT NOT NULL, -- DOCUMENT is published knowledge, DRAFT awaits human approval, SOURCE is the selected pack; example 'DRAFT'.
  name    TEXT NOT NULL, -- Name unique within the kind; the SOURCE row is named 'selected'; example 'go-testing'.
  content TEXT NOT NULL, -- Markdown text; for SOURCE a JSON object {"root":"/packs/engineering","repository":"https://github.com/example/pack","ref":"main","manifest":"manifest.json"} (checkout path, origin, branch or tag, manifest file).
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
