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

// StartRequest starts, retries, continues or replaces the execution of an
// issue. Without Fresh or Continue it starts a first execution, or retries the
// stopped one with its own agents and sessions.
type StartRequest struct {
	IssueID int64  `json:"issue_id"`
	Key     string `json:"key"`
	// Fresh replaces the execution with new worktrees.
	Fresh bool `json:"fresh"`
	// Continue starts a new execution in the worktrees of the stopped one,
	// with the agents and the text the issue has now.
	Continue bool `json:"continue"`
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

// CheckResult is what one observed run of a verification command showed.
type CheckResult string

const (
	CheckResultPassed CheckResult = "PASSED"
	CheckResultFailed CheckResult = "FAILED"
	// CheckResultUnknown is a run whose own exit code was not observed, for
	// example one behind a pipe or in the background.
	CheckResultUnknown CheckResult = "UNKNOWN"
	// CheckResultRefused is a command the harness did not let run.
	CheckResultRefused CheckResult = "REFUSED"
)

// TestState sums up the observed test runs of an execution.
type TestState string

const (
	TestStatePassed  TestState = "PASSED"
	TestStateFailed  TestState = "FAILED"
	TestStateStale   TestState = "STALE"
	TestStateMissing TestState = "MISSING"
	TestStateUnknown TestState = "UNKNOWN"
)

// Check is the last observed run of one test, build or lint command.
type Check struct {
	Command  string      `json:"command"`
	Result   CheckResult `json:"result"`
	ExitCode *int        `json:"exit_code,omitempty"`
	// Stale is set when files changed after the run.
	Stale  bool        `json:"stale,omitempty"`
	Test   bool        `json:"test"`
	Duty   models.Duty `json:"duty"`
	TurnID int64       `json:"turn_id"`
}

// Verification is the runtime's own evidence about the checks of an
// execution. It never holds a result that only an agent reported.
type Verification struct {
	Tests  TestState `json:"tests"`
	Checks []Check   `json:"checks"`
	// Unobserved are checks the handoff names that the runtime did not see.
	Unobserved []string `json:"unobserved,omitempty"`
	// Incomplete is set when a harness could not account for every command.
	Incomplete bool `json:"incomplete,omitempty"`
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
	IssueKey        string `json:"issue_key"`
	ProjectID       int64  `json:"project_id"`
	Title           string `json:"title"`
	Attempt         int    `json:"attempt"`
	Active          bool   `json:"active"`
	MaxReviewRounds int    `json:"max_review_rounds"`
	// AttemptsLeft counts the retries the retry limit still allows.
	AttemptsLeft    int               `json:"attempts_left"`
	PendingComments int               `json:"pending_comments"`
	Assignee        AgentRef          `json:"assignee"`
	Reviewer        AgentRef          `json:"reviewer"`
	Repositories    []RepositoryState `json:"repositories"`
	Runs            []Turn            `json:"runs"`
	Commands        []Command         `json:"commands"`
	Verification    Verification      `json:"verification"`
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

// IntegrationCheck is what Antra found when it compared an issue's reviewed
// change with a branch of one repository.
type IntegrationCheck struct {
	Repository string `json:"repository"`
	Branch     string `json:"branch"`
	Commit     string `json:"commit,omitempty"`
	Integrated bool   `json:"integrated"`
}
