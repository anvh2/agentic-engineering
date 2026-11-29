package working

type Repository struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

type Project struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Description       string            `json:"description"`
	Repositories      []Repository      `json:"repositories"`
	DefaultRepository string            `json:"defaultRepository"`
	Knowledge         map[string]string `json:"knowledge"`
}
