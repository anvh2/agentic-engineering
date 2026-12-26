package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"text/tabwriter"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// PlanStatusView is the state of a plan's work in one read: what a Lead
// needs to pick a plan up again after a turn boundary, without reading the
// plan's Markdown or each issue's execution.
type PlanStatusView struct {
	Key              string            `json:"key"`
	Title            string            `json:"title"`
	Revision         int64             `json:"revision"`
	ApprovedRevision int64             `json:"approved_revision"`
	Orchestration    string            `json:"orchestration"`
	Issues           []PlanIssueStatus `json:"issues"`
	Done             int               `json:"done"`
}

// PlanIssueStatus is one issue of a plan. Waiting lists the dependencies
// that are not done; Reviewed ones passed independent review and wait only
// for the Director's acceptance. Execution fields are empty for an issue
// that never started.
type PlanIssueStatus struct {
	Key          string   `json:"key"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	Assignee     string   `json:"assignee,omitempty"`
	Reviewer     string   `json:"reviewer,omitempty"`
	DependsOn    []string `json:"depends_on,omitempty"`
	Waiting      []string `json:"waiting,omitempty"`
	Execution    int64    `json:"execution,omitempty"`
	Phase        string   `json:"phase,omitempty"`
	Active       bool     `json:"active,omitempty"`
	Cause        string   `json:"cause,omitempty"`
	Attempt      int      `json:"attempt,omitempty"`
	AttemptsLeft int      `json:"attempts_left,omitempty"`
	ReviewRound  int      `json:"review_round,omitempty"`
	Verdict      string   `json:"verdict,omitempty"`
	Reviewed     bool     `json:"reviewed,omitempty"`
	Next         string   `json:"next,omitempty"`
}

// PlanStatusResult is the response of documents status.
type PlanStatusResult struct {
	Plan PlanStatusView `json:"plan"`
}

var planStatusCommand = command{
	name:    "status",
	summary: "Show where a plan's work stands: each issue's status, agents, unmet dependencies, execution and next step",
	usage:   "antra documents status <id|key> [--json]",
	args:    1,
	setup: func(*flag.FlagSet) action {
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			result, err := client.PlanStatus(ctx, args[0])
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { printPlanStatus(w, result.Plan) }, nil
		}
	},
}

// PlanStatus reads the state of a plan's work.
func (c *Client) PlanStatus(ctx context.Context, ref string) (PlanStatusResult, error) {
	var result PlanStatusResult
	err := c.do(ctx, http.MethodGet, documentPath(ref)+"/status", nil, nil, &result)
	return result, err
}

func (s *Server) planStatus(ctx context.Context, c *call) (any, *Error) {
	_, document, failed := s.loadDocument(ctx, c, 0)
	if failed != nil {
		return nil, failed
	}
	if document.Type != models.DocumentTypePlan {
		return nil, failure(CodeInvalid, document.Key+" is not a plan")
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return nil, failed
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	// Without the workflow the plan still reads; executions show as unknown.
	executions, _ := s.executions()
	view := PlanStatusView{
		Key: document.Key, Title: document.Title, Revision: document.Revision,
		ApprovedRevision: document.ApprovedRevision, Orchestration: string(document.Orchestration),
		Issues: make([]PlanIssueStatus, 0, len(document.Issues)),
	}
	status := make(map[string]models.IssueStatus, len(document.Issues))
	for _, linked := range document.Issues {
		status[linked.Key] = linked.Status
	}
	reviewed := map[string]bool{}
	for _, linked := range document.Issues {
		row := PlanIssueStatus{Key: linked.Key, Title: linked.Title, Status: string(linked.Status), DependsOn: linked.DependsOn}
		if i := slices.IndexFunc(issues, func(issue workapi.Issue) bool { return issue.ID == linked.ID }); i >= 0 {
			row.Assignee, row.Reviewer = username(issues[i].AssigneeID, agents), username(issues[i].ReviewerID, agents)
		}
		if executions != nil {
			current, err := executions.Get(ctx, linked.ID)
			if err != nil {
				return nil, serviceError(err)
			}
			fillExecution(&row, current)
		}
		reviewed[row.Key] = row.Reviewed
		if linked.Status == models.IssueStatusDone {
			view.Done++
		}
		view.Issues = append(view.Issues, row)
	}
	for i := range view.Issues {
		row := &view.Issues[i]
		for _, dependency := range row.DependsOn {
			if status[dependency] != models.IssueStatusDone {
				row.Waiting = append(row.Waiting, dependency)
			}
		}
		row.Next = nextStep(*row, document.Orchestration, reviewed)
	}
	return PlanStatusResult{Plan: view}, nil
}

func username(id *int64, agents []teamapi.Agent) string {
	if ref := agentRef(id, agents); ref != nil {
		return ref.Username
	}
	return ""
}

func fillExecution(row *PlanIssueStatus, current executionapi.Execution) {
	if current.ID == 0 {
		return
	}
	row.Execution, row.Phase, row.Active = current.ID, string(current.Phase), current.Active
	row.Cause, row.Attempt, row.AttemptsLeft = string(current.Metadata.Cause), current.Attempt, current.AttemptsLeft
	row.ReviewRound, row.Verdict = current.Metadata.ReviewRounds, string(current.Metadata.Verdict)
	row.Reviewed = !current.Active && current.Phase == models.ExecutionPhaseInReview && current.Metadata.Verdict == models.ReviewVerdictApproved
}

// nextStep names the one action an issue waits for, and whose it is. It is
// advice derived from the state, never stored.
func nextStep(row PlanIssueStatus, orchestration models.Orchestration, reviewed map[string]bool) string {
	switch {
	case row.Status == string(models.IssueStatusDone):
		return ""
	case row.Reviewed:
		return "Director: accept; Lead: integrate the reviewed change"
	case row.Active:
		return ""
	case row.Phase == string(models.ExecutionPhaseFailed) && row.AttemptsLeft == 0:
		return "Director: attempts used up"
	case row.Phase == string(models.ExecutionPhaseFailed), row.Phase == string(models.ExecutionPhaseStopped), row.Phase == string(models.ExecutionPhaseInterrupted):
		return "Lead: read the conversation, then continue (issue start --continue) or reassign"
	case row.Phase == string(models.ExecutionPhaseInReview):
		return "Waiting for the Director's decision"
	case row.Execution != 0:
		return ""
	case row.Assignee == "" || row.Reviewer == "" || row.Assignee == row.Reviewer:
		return "Lead: assign a developer and a different reviewer"
	case orchestration == models.OrchestrationPaused || orchestration == models.OrchestrationStopped:
		return "Owner: resume the plan"
	case len(row.Waiting) == 0:
		return "Antra starts it"
	}
	for _, dependency := range row.Waiting {
		if !reviewed[dependency] {
			return "Waits for " + strings.Join(row.Waiting, ", ")
		}
	}
	return "Lead: integrate " + strings.Join(row.Waiting, ", ") + ", then issue start --after-review"
}

func printPlanStatus(w io.Writer, plan PlanStatusView) {
	approved := "not approved"
	switch {
	case plan.ApprovedRevision == plan.Revision && plan.ApprovedRevision != 0:
		approved = fmt.Sprintf("revision %d approved", plan.Revision)
	case plan.ApprovedRevision != 0:
		approved = fmt.Sprintf("revision %d approved, revision %d awaits approval", plan.ApprovedRevision, plan.Revision)
	}
	fmt.Fprintf(w, "%s  %s\n  %s · orchestration %s · %d of %d issues done\n", plan.Key, plan.Title, approved, strings.ToLower(plan.Orchestration), plan.Done, len(plan.Issues))
	if len(plan.Issues) == 0 {
		fmt.Fprintln(w, "  No issues yet.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tSTATUS\tAGENTS\tEXECUTION\tWAITS FOR\tNEXT")
	for _, row := range plan.Issues {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", row.Key, row.Status, dash(row.Assignee)+" -> "+dash(row.Reviewer), executionLabel(row), dash(strings.Join(row.Waiting, ",")), dash(row.Next))
	}
	_ = tw.Flush()
}

func executionLabel(row PlanIssueStatus) string {
	if row.Execution == 0 {
		return "-"
	}
	label := row.Phase
	if row.Active {
		label += " (running)"
	} else if row.Cause != "" {
		label += " (" + strings.ToLower(row.Cause) + ")"
	}
	label += fmt.Sprintf(" a%d", row.Attempt)
	if row.ReviewRound > 0 {
		label += fmt.Sprintf(" r%d", row.ReviewRound)
		if row.Verdict != "" {
			label += " " + strings.ToLower(row.Verdict)
		}
	}
	return label
}
