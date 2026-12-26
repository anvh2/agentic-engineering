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

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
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
	// Home is the plan's home conversation, where its notes and follow-ups
	// arrive; absent when it has none.
	Home *PlanHomeView `json:"home,omitempty"`
	// FollowUps is OFF, ON or HELD. FollowUpsToday counts the automatic Lead
	// turns of the last day against FollowUpCap.
	FollowUps      string `json:"follow_ups"`
	FollowUpsToday int    `json:"follow_ups_today"`
	FollowUpCap    int    `json:"follow_up_cap"`
	// Undelivered are the plan-event notes the Lead has not been given.
	Undelivered []documentapi.Note `json:"undelivered_notes,omitempty"`
}

// PlanHomeView is a plan's home conversation.
type PlanHomeView struct {
	ConversationID int64  `json:"conversation_id"`
	Title          string `json:"title"`
	Agent          string `json:"agent"`
	Archived       bool   `json:"archived,omitempty"`
}

// shownNotes is how many undelivered notes the plain output lists, the latest.
const shownNotes = 5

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
	documents, document, failed := s.loadDocument(ctx, c, 0)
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
	followUp, err := documents.FollowUp(ctx, document.ID)
	if err != nil {
		return nil, documentError(err)
	}
	view.FollowUps, view.FollowUpsToday, view.FollowUpCap = string(followUp.State), followUp.Today, followUp.Cap
	view.Undelivered = followUp.Notes
	if followUp.Home.ID != 0 {
		view.Home = &PlanHomeView{ConversationID: followUp.Home.ID, Title: followUp.Home.Title, Agent: followUp.Home.AgentName, Archived: followUp.Home.Archived}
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
	printPlanFollowUps(w, plan)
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

func printPlanFollowUps(w io.Writer, plan PlanStatusView) {
	home := "no conversation: the Owner gives it one in Documents"
	if plan.Home != nil {
		home = fmt.Sprintf("conversation %d %q with %s", plan.Home.ConversationID, plan.Home.Title, dash(plan.Home.Agent))
		if plan.Home.Archived {
			home += " (archived)"
		}
	}
	fmt.Fprintf(w, "  %s\n  follow-ups %s · %d of %d automatic turns today · %d notes not delivered\n",
		home, strings.ToLower(plan.FollowUps), plan.FollowUpsToday, plan.FollowUpCap, len(plan.Undelivered))
	for _, note := range plan.Undelivered[max(0, len(plan.Undelivered)-shownNotes):] {
		fmt.Fprintf(w, "    - %s\n", note.Text)
	}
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
