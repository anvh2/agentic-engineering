package execution

import (
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	DetailImplementing = "IMPLEMENTING"
	DetailReviewing    = "REVIEWING"
	DetailRevising     = "REVISING"
	DetailResponding   = "RESPONDING"
)

type StartRequest struct {
	IssueID int64  `json:"issue_id"`
	Key     string `json:"key"`
	Fresh   bool   `json:"fresh"`
}

type AgentRef struct {
	ID       int64          `json:"id"`
	Name     string         `json:"name"`
	Username string         `json:"username"`
	Role     string         `json:"role"`
	Harness  models.Harness `json:"harness"`
	Model    string         `json:"model"`
	Duty     models.Duty    `json:"duty"`
}

type RepositoryState struct {
	Checkout    models.ExecutionRepository `json:"checkout"`
	Name        string                     `json:"name"`
	Path        string                     `json:"path"`
	Patch       string                     `json:"patch,omitempty"`
	AssigneeDir string                     `json:"assignee_dir"`
	Delivery    workspace.Delivery         `json:"delivery,omitempty"`
}

type Command struct {
	TurnID     int64       `json:"turn_id"`
	Duty       models.Duty `json:"duty"`
	AgentName  string      `json:"agent_name"`
	Command    string      `json:"command"`
	ExitCode   *int        `json:"exit_code"`
	Failed     bool        `json:"failed"`
	Succeeded  bool        `json:"succeeded"`
	Background bool        `json:"background"`
	Test       bool        `json:"test"`
	Output     string      `json:"output"`
	Source     string      `json:"source,omitempty"`
	BatchIndex int         `json:"batch_index,omitempty"`
	BatchSize  int         `json:"batch_size,omitempty"`
}

type Aggregate struct {
	Turns      int            `json:"turns"`
	Purposes   []PurposeCount `json:"purposes"`
	Finished   int            `json:"finished"`
	Reported   int            `json:"reported"`
	Input      int64          `json:"input"`
	CacheRead  int64          `json:"cache_read"`
	CacheWrite int64          `json:"cache_write"`
	Output     int64          `json:"output"`
}

type PurposeCount struct {
	Purpose string `json:"purpose"`
	Turns   int    `json:"turns"`
}

type Metrics struct {
	Current    Aggregate `json:"current"`
	Historical Aggregate `json:"historical"`
}

type Execution struct {
	models.Execution
	IssueKey        string            `json:"issue_key"`
	ProjectID       int64             `json:"project_id"`
	Title           string            `json:"title"`
	Attempt         int               `json:"attempt"`
	Active          bool              `json:"active"`
	MaxReviewRounds int               `json:"max_review_rounds"`
	PendingComments int               `json:"pending_comments"`
	Assignee        AgentRef          `json:"assignee"`
	Reviewer        AgentRef          `json:"reviewer"`
	Repositories    []RepositoryState `json:"repositories"`
	Runs            []Turn            `json:"runs"`
	Commands        []Command         `json:"commands"`
	Metrics         Metrics           `json:"metrics"`
}

type CommentResult struct {
	Disposition string   `json:"disposition"`
	Recipients  []string `json:"recipients"`
}

type DeliveryChoice struct {
	Policy           models.DeliveryPolicy `json:"policy"`
	PlanRevision     string                `json:"plan_revision"`
	RemoteAuthorized bool                  `json:"remote_authorized"`
}
