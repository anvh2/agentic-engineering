// Package workflow executes Working issues through the native collaboration
// runtime: the assignee implements, an independent reviewer judges, and only
// the Director accepts. Execution checkpoints, native turns, messages, tasks, reviews and usage
// stay in the collaboration store.
package workflow

import (
	"context"
	"os"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

type participant struct {
	profile teammodel.Profile // configured Team profile captured for this execution
	// model is the preflight-resolved model override; empty delegates to the
	// harness default.
	model string
	duty  runtimemodel.Duty
	id    string // collaboration participant id
	// searchPath is where the participant's harness finds tools, as this run's
	// preflight resolved it. It is not stored: every run resolves it again.
	searchPath string
}

// execution is one issue's state. Service.mu guards every field except the
// checkouts and the participants' ids, which the single worker writes during
// preparation before prepared is set.
type execution struct {
	uid        string
	version    int64
	persistErr error
	// unsaved is set by everything that changes durable state while a turn runs
	// and does not save it at once: native events, recordLocked and
	// changedLocked. The heartbeat saves such a change; every other step saves
	// its own, and the end of a turn always saves.
	unsaved bool
	// restartRounds asks the next run to restart the round budget after it
	// holds its workspace. Guarded by Service.mu; not persisted.
	restartRounds bool
	commentsSeen  map[string]bool
	receipts      map[string]commentReceipt // result of each Director request, by request ID
	leases        []*os.File
	view          workflowapi.Execution
	request       workflowapi.StartRequest
	assignee      participant
	reviewer      participant
	// checkouts are the issue's worktrees, one per repository. Both participants
	// work in them, one turn at a time.
	checkouts []workspace.Checkout

	prepared         bool
	submitted        bool              // the assignee handed off the captured snapshot
	verdict          collmodel.Verdict // reviewer's verdict on that snapshot
	trees            []string          // captured tree per repository
	pending          map[runtimemodel.Duty][]pendingMessage
	queued           []queuedComment // Director comments written before the objective existed
	projectSnapshot  *projectmodel.Project
	contextSnapshots map[runtimemodel.Duty]runtimeapi.ExecutionContextPreview
	snapshotsUnsaved bool                           // contextSnapshots changed since the last checkpoint; guarded by Service.mu
	requestID        string                         // the Director action that began this attempt
	requests         map[string]bool                // every accepted action; true for a fresh start
	history          []string                       // objectives abandoned by fresh starts
	budgetDecisions  map[string]bool                // attempt/decision pairs already recorded
	lastBudget       *configuration.DesktopSettings // the last budget settings this execution read successfully
	lastReviewed     []string                       // snapshot commits the reviewer last reviewed in this execution
	rejection        *rejection                     // the reviewer's latest request for changes in this attempt
	summarized       string                         // the outcome whose execution summary is recorded
	priorRuns        int                            // runs recorded before the current worktrees

	// Tracing state, owned by the single worker of this attempt.
	trace   *tracing.Attempt
	runSpan *tracing.Span
	span    *tracing.Span // parent for the step in progress
	turnSeq int

	running bool
	run     int // identifies the current worker
	cancel  context.CancelFunc
}

// rejection is the runtime's judgement of the reviewer's latest request for
// changes in the current attempt: which content it rejected. A second rejection
// of the same content is escalated. It is persisted with the checkpoint; the review and
// message text stay in the store and are read from there.
type rejection struct {
	Trees   []string `json:"trees"`   // the content rejected, per repository
	Message int64    `json:"message"` // last collaboration message once recorded
	Runs    int      `json:"runs"`    // runs recorded once the review finished

	// Set only when the rejection was escalated.
	Escalated string `json:"escalated,omitempty"` // EscalationDisputed or EscalationStalled
	Since     int64  `json:"since,omitempty"`     // the assignee's answer follows this message
	Evidence  int    `json:"evidence,omitempty"`  // passing test commands the assignee ran since the previous rejection
}

// promptPart is one measured piece of a turn's phase prompt. Only its size and
// digest are kept: the text itself is never persisted by the application.
type promptPart struct {
	key, reason string
	bytes       int64
	sha256      string
}

// turnContext is what the application itself put in front of the native agent.
type turnContext struct {
	parts       []promptPart
	fingerprint string
}
