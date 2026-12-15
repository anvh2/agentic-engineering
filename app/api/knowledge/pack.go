package knowledge

type KnowledgeGroup struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type KnowledgeEntry struct {
	Group        string   `json:"group,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	ID           string   `json:"id"`
	Title        string   `json:"title,omitempty"`
	Description  string   `json:"description,omitempty"`
	Path         string   `json:"path"`
	Kind         string   `json:"kind"`
	Load         string   `json:"load,omitempty"`
	Status       string   `json:"status,omitempty"`
	Roles        []string `json:"roles,omitempty"`
	Languages    []string `json:"languages,omitempty"`
	SHA256       string   `json:"sha256,omitempty"`
	Bytes        int64    `json:"bytes"`
	Tokens       int64    `json:"tokens"`
}

type KnowledgePack struct {
	Groups        []KnowledgeGroup `json:"groups,omitempty"`
	SchemaVersion int              `json:"schemaVersion"`
	ID            string           `json:"id"`
	Version       string           `json:"version"`
	Status        string           `json:"status"`
	Language      string           `json:"language"`
	Entries       []KnowledgeEntry `json:"entries"`
	Root          string           `json:"root"`
	Ref           string           `json:"ref"`
	Repository    string           `json:"repository,omitempty"`
	Manifest      string           `json:"manifest,omitempty"`
}
