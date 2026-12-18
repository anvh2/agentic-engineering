package work

type SyncRequest struct {
	Action     string `json:"action"`
	Provider   string `json:"provider"`
	Reference  string `json:"reference"`
	ProjectID  int64  `json:"projectId"`
	IssueID    int64  `json:"issueId"`
	Version    int64  `json:"version"`
	Revision   string `json:"revision"`
	Transition string `json:"transition"`
	Backlog    bool   `json:"backlog"`
}

type RemoteIssue struct {
	Identity    string       `json:"identity"`
	Reference   string       `json:"reference"`
	Revision    string       `json:"revision"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Status      string       `json:"status"`
	Category    string       `json:"category"`
	Priority    string       `json:"priority"`
	RichText    bool         `json:"richText"`
	Transitions []Transition `json:"transitions"`
	IssueID     int64        `json:"issueId"`
}

type Transition struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Target   string `json:"target"`
	Category string `json:"category"`
}
