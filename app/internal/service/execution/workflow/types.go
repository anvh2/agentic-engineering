package workflow

import (
	"context"
	"os"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

type participant struct {
	profile    teamapi.Profile
	model      string
	duty       runtimemodel.Duty
	id         string
	searchPath string
}

type execution struct {
	uid           string
	version       int64
	persistErr    error
	unsaved       bool
	restartRounds bool
	commentsSeen  map[string]bool
	receipts      map[string]commentReceipt
	leases        []*os.File
	view          workflowapi.Execution
	request       workflowapi.StartRequest
	assignee      participant
	reviewer      participant
	checkouts     []workspace.Checkout

	prepared         bool
	submitted        bool
	verdict          collmodel.Verdict
	trees            []string
	pending          map[runtimemodel.Duty][]pendingMessage
	queued           []queuedComment
	projectSnapshot  *projectapi.Project
	contextSnapshots map[runtimemodel.Duty]runtimeapi.ExecutionContextPreview
	snapshotsUnsaved bool
	requestID        string
	requests         map[string]bool
	history          []string
	budgetDecisions  map[string]bool
	lastBudget       *configuration.DesktopSettings
	lastReviewed     []string
	rejection        *rejection
	summarized       string
	priorRuns        int

	trace   *tracing.Attempt
	runSpan *tracing.Span
	span    *tracing.Span
	turnSeq int

	running bool
	run     int
	cancel  context.CancelFunc
}

type rejection struct {
	Trees   []string `json:"trees"`
	Message int64    `json:"message"`
	Runs    int      `json:"runs"`

	Escalated string `json:"escalated,omitempty"`
	Since     int64  `json:"since,omitempty"`
	Evidence  int    `json:"evidence,omitempty"`
}

type promptPart struct {
	key, reason string
	bytes       int64
	sha256      string
}

type turnContext struct {
	parts       []promptPart
	fingerprint string
}
