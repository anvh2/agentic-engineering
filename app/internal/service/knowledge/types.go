package knowledge

import knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"

// knowledgeBootstrapLimit is the maximum combined document body size injected into instructions.
const knowledgeBootstrapLimit = 24 * 1024

type selectedKnowledge struct {
	entry knowledgeapi.KnowledgeEntry
	body  []byte
	hash  string
}
