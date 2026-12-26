package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// leadRole is the team role allowed to start and stop executions from the
// CLI. Acceptance and delivery stay Director actions in the desktop.
const leadRole = models.LeadRole

// attributionNamespace derives the comment key of a start or stop from the
// request key, so a replayed request records its attribution once.
var attributionNamespace = uuid.MustParse("5b0f4f8e-9a63-4c34-8d0e-7f1c1a2b3c4d")

// StartRequest starts the issue's execution. Key is an idempotency key (a
// UUID); a repeated request with the same key replays the first result.
type StartRequest struct {
	Key      string `json:"key,omitempty"`
	Fresh    bool   `json:"fresh,omitempty"`
	Continue bool   `json:"continue,omitempty"`
	// AfterReview lets a plan issue start while dependencies that are not
	// done have passed their independent review and wait only for the
	// Director's acceptance (ADR-023).
	AfterReview bool `json:"after_review,omitempty"`
}

// ExecutionView is the compact CLI representation of an issue execution. It
// never carries prompts, messages or patches.
type ExecutionView struct {
	ID              int64                  `json:"id"`
	Issue           string                 `json:"issue"`
	Phase           string                 `json:"phase"`
	Active          bool                   `json:"active"`
	Cause           string                 `json:"cause,omitempty"`
	Attempt         int                    `json:"attempt"`
	AttemptsLeft    int                    `json:"attempts_left"`
	ReviewRounds    int                    `json:"review_rounds"`
	MaxReviewRounds int                    `json:"max_review_rounds"`
	Verdict         string                 `json:"verdict,omitempty"`
	ContinuedFrom   int64                  `json:"continued_from,omitempty"`
	PendingComments int                    `json:"pending_comments"`
	Assignee        string                 `json:"assignee,omitempty"`
	Reviewer        string                 `json:"reviewer,omitempty"`
	Tests           string                 `json:"tests,omitempty"`
	Repositories    []ExecutionRepoView    `json:"repositories"`
	Turns           []ExecutionTurnView    `json:"turns"`
	Usage           ExecutionUsageView     `json:"usage"`
	CreatedAt       time.Time              `json:"created_at"`
	UpdatedAt       time.Time              `json:"updated_at"`
	Unobserved      []string               `json:"unobserved,omitempty"`
	Commands        int                    `json:"commands"`
	Checks          []ExecutionCheckResult `json:"checks,omitempty"`
}

// ExecutionRepoView is one repository checkout of an execution.
type ExecutionRepoView struct {
	Name   string `json:"name"`
	Dir    string `json:"dir"`
	Branch string `json:"branch,omitempty"`
	Base   string `json:"base,omitempty"`
}

// ExecutionTurnView is one agent turn. NativeSession is the harness session
// the turn ran in, so a Lead can tell a resumed session from a new one.
type ExecutionTurnView struct {
	ID            int64  `json:"id"`
	Attempt       int    `json:"attempt"`
	Agent         string `json:"agent"`
	Duty          string `json:"duty"`
	Status        string `json:"status"`
	NativeSession string `json:"native_session,omitempty"`
}

// ExecutionUsageView totals the usage the harnesses reported. CostMicroUSD
// counts only reported costs; Codex reports none.
type ExecutionUsageView struct {
	Turns        int   `json:"turns"`
	Input        int64 `json:"input"`
	Output       int64 `json:"output"`
	CacheRead    int64 `json:"cache_read"`
	CostMicroUSD int64 `json:"cost_micro_usd"`
}

// ExecutionCheckResult is one verification command the runtime observed.
type ExecutionCheckResult struct {
	Command string `json:"command"`
	Result  string `json:"result"`
	Stale   bool   `json:"stale,omitempty"`
}

// ExecutionResult is the response of issue start, stop and execution.
type ExecutionResult struct {
	Execution ExecutionView `json:"execution"`
}

var (
	startCommand = command{
		name:    "start",
		summary: "Start the issue's execution (Lead only); acceptance stays with the Director",
		usage:   "antra issue start <id|key> [--fresh | --continue] [--after-review] [--key <uuid>] [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			var req StartRequest
			fs.BoolVar(&req.Fresh, "fresh", false, "replace the stopped execution with new worktrees (the server refuses it for a Lead: Director only)")
			fs.BoolVar(&req.Continue, "continue", false, "continue in the worktrees of the stopped execution while it has attempts left")
			fs.StringVar(&req.Key, "key", "", "idempotency key (UUID) to make a retry safe; generated when empty")
			fs.BoolVar(&req.AfterReview, "after-review", false, "start a plan issue whose unfinished dependencies passed independent review and wait only for the Director's acceptance; integrate them first")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				if req.Fresh && req.Continue {
					return nil, nil, failure(CodeUsage, "--fresh and --continue cannot be combined")
				}
				if req.Key == "" {
					req.Key = uuid.NewString()
				}
				result, err := client.StartIssue(ctx, args[0], req)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printExecution(w, "Started", result.Execution) }, nil
			}
		},
	}
	stopCommand = command{
		name:    "stop",
		summary: "Stop the issue's running execution (Lead only)",
		usage:   "antra issue stop <id|key> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.StopIssue(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printExecution(w, "Stopped", result.Execution) }, nil
			}
		},
	}
	executionCommand = command{
		name:    "execution",
		summary: "Show the issue's current execution: phase, attempts, turns, worktrees and reported usage",
		usage:   "antra issue execution <id|key> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.IssueExecution(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printExecution(w, "", result.Execution) }, nil
			}
		},
	}
)

// StartIssue starts the issue's execution through the workflow service.
func (c *Client) StartIssue(ctx context.Context, ref string, req StartRequest) (ExecutionResult, error) {
	var result ExecutionResult
	err := c.do(ctx, http.MethodPost, issuePath(ref)+"/start", nil, req, &result)
	return result, err
}

// StopIssue stops the issue's running execution.
func (c *Client) StopIssue(ctx context.Context, ref string) (ExecutionResult, error) {
	var result ExecutionResult
	err := c.do(ctx, http.MethodPost, issuePath(ref)+"/stop", nil, struct{}{}, &result)
	return result, err
}

// IssueExecution reads the issue's current execution.
func (c *Client) IssueExecution(ctx context.Context, ref string) (ExecutionResult, error) {
	var result ExecutionResult
	err := c.do(ctx, http.MethodGet, issuePath(ref)+"/execution", nil, nil, &result)
	return result, err
}

func (s *Server) startIssue(ctx context.Context, c *call) (any, *Error) {
	var req StartRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	if req.Fresh && req.Continue {
		return nil, failure(CodeInvalid, "a start is either fresh or a continuation")
	}
	if req.Key == "" {
		req.Key = uuid.NewString()
	}
	if parsed, err := uuid.Parse(req.Key); err != nil || parsed.String() != req.Key {
		return nil, failure(CodeInvalid, "key must be a lower-case UUID")
	}
	issue, lead, executions, failed := s.leadControl(ctx, c, "start or stop an execution")
	if failed != nil {
		return nil, failed
	}
	if failed := leadMayStart(ctx, executions, issue.ID, req); failed != nil {
		return nil, failed
	}
	relied, failed := s.planAllowsStart(ctx, issue.ID, req.AfterReview, executions)
	if failed != nil {
		return nil, failed
	}
	started, err := executions.Start(ctx, executionapi.StartRequest{IssueID: issue.ID, Key: req.Key, Fresh: req.Fresh, Continue: req.Continue})
	if err != nil {
		return nil, serviceError(err)
	}
	note := fmt.Sprintf("Started by lead %s through the antra CLI (execution %d).", lead.Username, started.ID)
	if len(relied) > 0 {
		note += fmt.Sprintf(" Started after the independent review of %s, not yet accepted by the Director.", strings.Join(relied, ", "))
	}
	s.attribute(ctx, c, issue, "start:"+req.Key, note)
	s.notify(issue.ID)
	return ExecutionResult{Execution: executionView(started)}, nil
}

func (s *Server) stopIssue(ctx context.Context, c *call) (any, *Error) {
	issue, lead, executions, failed := s.leadControl(ctx, c, "start or stop an execution")
	if failed != nil {
		return nil, failed
	}
	current, err := executions.Get(ctx, issue.ID)
	if err != nil {
		return nil, serviceError(err)
	}
	if current.ID == 0 {
		return nil, failure(CodeNotFound, fmt.Sprintf("issue %s has no execution", issue.Key))
	}
	if !current.Active {
		return nil, failure(CodeConflict, fmt.Sprintf("issue %s has no running execution", issue.Key))
	}
	stopped, err := executions.Stop(ctx, issue.ID)
	if err != nil {
		return nil, serviceError(err)
	}
	key := fmt.Sprintf("stop:%d:%d", stopped.ID, stopped.Version)
	s.attribute(ctx, c, issue, key, fmt.Sprintf("Stopped by lead %s through the antra CLI (execution %d).", lead.Username, stopped.ID))
	s.notify(issue.ID)
	return ExecutionResult{Execution: executionView(stopped)}, nil
}

func (s *Server) issueExecution(ctx context.Context, c *call) (any, *Error) {
	_, issue, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return nil, failed
	}
	executions, failed := s.executions()
	if failed != nil {
		return nil, failed
	}
	current, err := executions.Get(ctx, issue.ID)
	if err != nil {
		return nil, serviceError(err)
	}
	if current.ID == 0 {
		return nil, failure(CodeNotFound, fmt.Sprintf("issue %s has no execution", issue.Key))
	}
	return ExecutionResult{Execution: executionView(current)}, nil
}

// leadControl loads the issue of the request and refuses every caller whose
// agent is not an active Lead. The check runs before any workflow call.
func (s *Server) leadControl(ctx context.Context, c *call, action string) (workapi.Issue, teamapi.Agent, Executions, *Error) {
	records, issue, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return workapi.Issue{}, teamapi.Agent{}, nil, failed
	}
	if c.scope.ProjectID == 0 {
		return workapi.Issue{}, teamapi.Agent{}, nil, forbidden()
	}
	lead, failed := requireLead(ctx, records, c.scope, action)
	if failed != nil {
		return workapi.Issue{}, teamapi.Agent{}, nil, failed
	}
	executions, failed := s.executions()
	if failed != nil {
		return workapi.Issue{}, teamapi.Agent{}, nil, failed
	}
	return issue, lead, executions, nil
}

// leadMayStart keeps Lead-driven work inside the attempt limit. Every new
// execution (fresh or continued) opens a new attempt window, which is the
// Director's call: a fresh start discards the change, and continuing work
// whose attempts are used up would let a Lead retry without bound. Stops and
// interruptions do not use attempts (ADR-019), so a Lead may continue those.
func leadMayStart(ctx context.Context, executions Executions, issueID int64, req StartRequest) *Error {
	if req.Fresh {
		return failure(CodeForbidden, "a fresh start discards the work in the worktrees; only the Director starts fresh")
	}
	if !req.Continue {
		return nil
	}
	current, err := executions.Get(ctx, issueID)
	if err != nil {
		return serviceError(err)
	}
	if current.ID != 0 && current.AttemptsLeft == 0 {
		return failure(CodeForbidden, "this work used all its attempts; the Director decides whether to continue it")
	}
	return nil
}

// requireLead returns the caller's agent, or refuses every caller whose
// agent is not an active Lead. The name comes from the team records: a
// runtime grant carries the agent id only.
func requireLead(ctx context.Context, records Records, scope Scope, action string) (teamapi.Agent, *Error) {
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return teamapi.Agent{}, failed
	}
	for _, agent := range agents {
		if agent.ID == scope.AgentID && agent.Status == models.AgentStatusActive && strings.EqualFold(agent.Role.Name, leadRole) {
			return agent, nil
		}
	}
	return teamapi.Agent{}, failure(CodeForbidden, "only an active Lead agent may "+action)
}

// attribute records who started or stopped the execution as an agent
// comment. The execution already changed, so a failure is logged and not
// returned: the caller must not retry a control that took effect.
func (s *Server) attribute(ctx context.Context, c *call, issue workapi.Issue, seed, body string) {
	comments, failed := s.comments()
	if failed != nil {
		s.log.Info("skipped CLI control attribution", "issue_id", issue.ID, "reason", "comments not ready")
		return
	}
	key := uuid.NewSHA1(attributionNamespace, []byte(seed)).String()
	if _, err := comments.Comment(ctx, issue.ID, key, body); err != nil {
		s.log.Error(err, "record CLI control attribution", "issue_id", issue.ID, "agent_id", c.scope.AgentID)
	}
}

func executionView(e executionapi.Execution) ExecutionView {
	view := ExecutionView{
		ID: e.ID, Issue: e.IssueKey, Phase: string(e.Phase), Active: e.Active, Cause: string(e.Metadata.Cause),
		Attempt: e.Attempt, AttemptsLeft: e.AttemptsLeft, ReviewRounds: e.Metadata.ReviewRounds,
		MaxReviewRounds: e.MaxReviewRounds, Verdict: string(e.Metadata.Verdict), ContinuedFrom: e.Metadata.ContinuedFrom,
		PendingComments: e.PendingComments, Assignee: e.Assignee.Username, Reviewer: e.Reviewer.Username,
		Tests: string(e.Verification.Tests), Unobserved: e.Verification.Unobserved, Commands: len(e.Commands),
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
		Repositories: make([]ExecutionRepoView, 0, len(e.Repositories)),
		Turns:        make([]ExecutionTurnView, 0, len(e.Runs)),
		Usage: ExecutionUsageView{
			Turns: e.Metrics.Current.Turns, Input: e.Metrics.Current.Input, Output: e.Metrics.Current.Output,
			CacheRead: e.Metrics.Current.CacheRead,
		},
	}
	for _, repository := range e.Repositories {
		view.Repositories = append(view.Repositories, ExecutionRepoView{
			Name: repository.Name, Dir: repository.Checkout.Dir, Branch: repository.Checkout.Branch, Base: repository.Checkout.Base,
		})
	}
	for _, turn := range e.Runs {
		view.Turns = append(view.Turns, ExecutionTurnView{
			ID: turn.ID, Attempt: turn.AttemptNumber, Agent: turn.Participant.Username, Duty: string(turn.Participant.Duty),
			Status: string(turn.Status), NativeSession: turn.NativeSessionID,
		})
		for _, usage := range turn.Usage {
			if usage.CostMicroUSD != nil {
				view.Usage.CostMicroUSD += *usage.CostMicroUSD
			}
		}
	}
	for _, check := range e.Verification.Checks {
		view.Checks = append(view.Checks, ExecutionCheckResult{Command: check.Command, Result: string(check.Result), Stale: check.Stale})
	}
	return view
}

func printExecution(w io.Writer, verb string, e ExecutionView) {
	if verb != "" {
		fmt.Fprintf(w, "%s %s execution %d\n", verb, e.Issue, e.ID)
	}
	fmt.Fprintf(w, "%s  execution %d  %s", e.Issue, e.ID, e.Phase)
	if e.Cause != "" {
		fmt.Fprintf(w, " (%s)", e.Cause)
	}
	fmt.Fprintf(w, "\n  attempt:   %d (%d left)\n  review:    round %d of %d", e.Attempt, e.AttemptsLeft, e.ReviewRounds, e.MaxReviewRounds)
	if e.Verdict != "" {
		fmt.Fprintf(w, ", %s", e.Verdict)
	}
	fmt.Fprintf(w, "\n  agents:    %s -> %s\n", dash(e.Assignee), dash(e.Reviewer))
	if e.Tests != "" {
		fmt.Fprintf(w, "  tests:     %s (%d commands)\n", e.Tests, e.Commands)
	}
	fmt.Fprintf(w, "  usage:     %d turns, %d in, %d out, %d cache read, $%.2f reported\n",
		e.Usage.Turns, e.Usage.Input, e.Usage.Output, e.Usage.CacheRead, float64(e.Usage.CostMicroUSD)/1e6)
	for _, repository := range e.Repositories {
		fmt.Fprintf(w, "  worktree:  %s %s (%s from %s)\n", repository.Name, repository.Dir, dash(repository.Branch), dash(repository.Base))
	}
	for _, turn := range e.Turns {
		fmt.Fprintf(w, "  turn %d:   attempt %d %s %s %s session %s\n", turn.ID, turn.Attempt, turn.Duty, turn.Agent, turn.Status, dash(turn.NativeSession))
	}
}

func dash(value string) string {
	if value == "" {
		return "-"
	}
	return value
}

// planAllowsStart refuses a Lead start of a plan issue before the plan is
// approved, while it is paused or stopped, or before its dependencies are
// done. afterReview also lets through a dependency whose execution passed
// its independent review and waits only for the Director; the keys of those
// dependencies are returned. Without the documents service no issue belongs
// to a plan.
func (s *Server) planAllowsStart(ctx context.Context, issueID int64, afterReview bool, executions Executions) ([]string, *Error) {
	if s.sources.Documents == nil {
		if afterReview {
			return nil, failure(CodeConflict, "no plan is available; a start after review is for plan issues")
		}
		return nil, nil
	}
	documents, failed := s.documents()
	if failed != nil {
		return nil, failed
	}
	if !afterReview {
		if err := documents.MayStart(ctx, issueID); err != nil {
			return nil, documentError(err)
		}
		return nil, nil
	}
	relied, err := documents.MayStartAfterReview(ctx, issueID, reviewedBy(executions))
	if err != nil {
		return nil, documentError(err)
	}
	return relied, nil
}

// reviewedBy reports whether an issue's current execution is waiting for the
// Director with an approved independent review: the state in which the
// Director can accept it.
func reviewedBy(executions Executions) documentapi.Reviewed {
	return func(ctx context.Context, issueID int64) (bool, error) {
		current, err := executions.Get(ctx, issueID)
		if err != nil {
			return false, err
		}
		return current.ID != 0 && !current.Active && current.Phase == models.ExecutionPhaseInReview &&
			current.Metadata.Verdict == models.ReviewVerdictApproved, nil
	}
}
