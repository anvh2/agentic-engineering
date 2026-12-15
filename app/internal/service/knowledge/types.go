package knowledge

import knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"

const knowledgeBootstrapLimit = 24 * 1024

type selectedKnowledge struct {
	entry knowledgeapi.KnowledgeEntry
	body  []byte
	hash  string
}
