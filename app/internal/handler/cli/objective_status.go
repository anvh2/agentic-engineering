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
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// shownNotes is how many undelivered notes the plain output lists, the latest.
const shownNotes = 5

// ObjectiveStatusView is the state of an objective's work in one read: what a
// Lead needs to go on after a turn boundary, without reading its documents or
// each issue's execution.
type ObjectiveStatusView struct {
	Key           string                 `json:"key"`
	Title         string                 `json:"title"`
	Stage         string                 `json:"stage"`
	Orchestration string                 `json:"orchestration"`
	Plan          string                 `json:"plan,omitempty"`
	ChangePending bool                   `json:"change_pending"`
	Progress      objectiveapi.Progress  `json:"progress"`
	Issues        []ObjectiveIssueStatus `json:"issues"`
	Blockers      []string               `json:"blockers,omitempty"`
	// Conversation is the primary conversation, where notes and follow-ups
	// arrive; absent when there is none.
	Conversation *PrimaryConversationView `json:"conversation,omitempty"`
	// FollowUps is OFF, ON or HELD. FollowUpsToday counts the automatic Lead
	// turns of the last day against FollowUpCap.
	FollowUps      string `json:"follow_ups"`
	FollowUpsToday int    `json:"follow_ups_today"`
	FollowUpCap    int    `json:"follow_up_cap"`
	// Undelivered are the notes the Lead has not been given.
	Undelivered []objectiveapi.Note `json:"undelivered_notes,omitempty"`
}

// PrimaryConversationView is an objective's primary conversation.
type PrimaryConversationView struct {
	ConversationID int64  `json:"conversation_id"`
	Title          string `json:"title"`
	Agent          string `json:"agent"`
	Archived       bool   `json:"archived,omitempty"`
}

// ObjectiveIssueStatus is one issue of an objective. Planned is false for an
// issue that is only grouped, which Antra never starts. Waiting lists the
// dependencies that are neither done nor integrated. Execution fields are
// empty for an issue that never started.
type ObjectiveIssueStatus struct {
	Key          string   `json:"key"`
	Title        string   `json:"title"`
	Status       string   `json:"status"`
	Planned      bool     `json:"planned"`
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
	Integrated   bool     `json:"integrated,omitempty"`
	Next         string   `json:"next,omitempty"`
}

// ObjectiveStatusResult is the response of objective status.
type ObjectiveStatusResult struct {
	Objective ObjectiveStatusView `json:"objective"`
}

// PlanStatusView is the status of a plan's objective in the fields documents
// status always had: the plan's own key, title and revisions, done and home.
type PlanStatusView struct {
	ObjectiveStatusView
	Key              string                   `json:"key"`
	Title            string                   `json:"title"`
	Objective        string                   `json:"objective"`
	Revision         int64                    `json:"revision"`
	ApprovedRevision int64                    `json:"approved_revision"`
	Done             int                      `json:"done"`
	Home             *PrimaryConversationView `json:"home,omitempty"`
}

// PlanStatusResult is the response of documents status.
type PlanStatusResult struct {
	Plan PlanStatusView `json:"plan"`
}

var objectiveStatusCommand = command{
	name:    "status",
	summary: "Show where the work stands: each issue's status, agents, unmet dependencies, execution and next step",
	usage:   "antra objective status <id|key> [--json]",
	args:    1,
	setup: func(*flag.FlagSet) action {
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			var result ObjectiveStatusResult
			if err := client.do(ctx, http.MethodGet, objectivePath(args[0])+"/status", nil, nil, &result); err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { printObjectiveStatus(w, result.Objective) }, nil
		}
	},
}

func (s *Server) getObjectiveStatus(ctx context.Context, c *call) (any, *Error) {
	status, failed := s.objectiveStatus(ctx, c, c.request.PathValue("ref"))
	if failed != nil {
		return nil, failed
	}
	return ObjectiveStatusResult{Objective: status}, nil
}

func (s *Server) objectiveStatus(ctx context.Context, c *call, ref string) (ObjectiveStatusView, *Error) {
	objectives, objective, failed := s.objective(ctx, c, ref)
	if failed != nil {
		return ObjectiveStatusView{}, failed
	}
	records, failed := s.records()
	if failed != nil {
		return ObjectiveStatusView{}, failed
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return ObjectiveStatusView{}, failed
	}
	followUp, err := objectives.FollowUp(ctx, objective.ID)
	if err != nil {
		return ObjectiveStatusView{}, reasonError(err, "objective")
	}
	view := ObjectiveStatusView{
		Key:            objective.Key,
		Title:          objective.Title,
		Stage:          string(objective.Stage),
		Orchestration:  string(objective.Orchestration),
		Plan:           objective.Plan,
		ChangePending:  objective.ChangePending,
		Progress:       objective.Progress,
		Issues:         make([]ObjectiveIssueStatus, 0, len(objective.Issues)),
		Blockers:       objective.Blockers,
		FollowUps:      string(followUp.State),
		FollowUpsToday: followUp.Today,
		FollowUpCap:    followUp.Cap,
		Undelivered:    followUp.Notes,
	}
	if primary := objective.Conversation; primary.ID != 0 {
		view.Conversation = &PrimaryConversationView{
			ConversationID: primary.ID,
			Title:          primary.Title,
			Agent:          primary.AgentName,
			Archived:       primary.Archived,
		}
	}
	// Without the workflow the objective still reads; attempts are left out.
	executions, _ := s.executions()
	reviewed := reviewedKeys(objective.Issues)
	for _, issue := range objective.Issues {
		row := issueStatus(issue, agents)
		if executions != nil && issue.ExecutionID != 0 {
			current, err := executions.Get(ctx, issue.ID)
			if err != nil {
				return ObjectiveStatusView{}, serviceError(err)
			}
			fillExecution(&row, current)
		}
		row.Next = nextStep(row, objective, reviewed)
		view.Issues = append(view.Issues, row)
	}
	return view, nil
}

func reviewedKeys(issues []objectiveapi.Issue) []string {
	var keys []string
	for _, issue := range issues {
		if issue.Reviewed {
			keys = append(keys, issue.Key)
		}
	}
	return keys
}

func issueStatus(issue objectiveapi.Issue, agents []teamapi.Agent) ObjectiveIssueStatus {
	return ObjectiveIssueStatus{
		Key:        issue.Key,
		Title:      issue.Title,
		Status:     string(issue.Status),
		Planned:    issue.Planned,
		Assignee:   username(issue.AssigneeID, agents),
		Reviewer:   username(issue.ReviewerID, agents),
		DependsOn:  issue.DependsOn,
		Waiting:    issue.Waiting,
		Execution:  issue.ExecutionID,
		Phase:      string(issue.Phase),
		Cause:      string(issue.Cause),
		Verdict:    string(issue.Verdict),
		Reviewed:   issue.Reviewed,
		Integrated: issue.Integrated,
	}
}

func username(id *int64, agents []teamapi.Agent) string {
	if ref := agentRef(id, agents); ref != nil {
		return ref.Username
	}
	return ""
}

func fillExecution(row *ObjectiveIssueStatus, current executionapi.Execution) {
	row.Active, row.Attempt, row.AttemptsLeft = current.Active, current.Attempt, current.AttemptsLeft
	row.ReviewRound = current.Metadata.ReviewRounds
}

// nextStep names the one action an issue waits for, and whose it is. It is
// advice derived from the state, never stored.
func nextStep(row ObjectiveIssueStatus, objective objectiveapi.Objective, reviewed []string) string {
	phase := models.ExecutionPhase(row.Phase)
	switch {
	case row.Status == string(models.IssueStatusDone):
		return ""
	case !row.Planned:
		return "Lead: objective link " + objective.Key + " " + row.Key + ", or leave it grouped only"
	case row.Reviewed && !row.Integrated:
		return "Lead: integrate the reviewed change, then issue integrate " + row.Key
	case row.Reviewed:
		return "Owner: accepts it with the objective"
	case row.Active:
		return ""
	case phase == models.ExecutionPhaseFailed && row.AttemptsLeft == 0:
		return "Owner: attempts used up"
	case phase == models.ExecutionPhaseFailed, phase == models.ExecutionPhaseStopped, phase == models.ExecutionPhaseInterrupted:
		return "Lead: read the conversation, then continue (issue start --continue) or reassign"
	case phase == models.ExecutionPhaseInReview:
		return "Owner: decide on the review"
	case row.Execution != 0:
		return ""
	case row.Assignee == "" || row.Reviewer == "" || row.Assignee == row.Reviewer:
		return "Lead: assign a developer and a different reviewer"
	case objective.Orchestration != models.OrchestrationRunning:
		return "Resume the objective"
	case len(row.Waiting) == 0:
		return "Antra starts it"
	}
	waiting := strings.Join(row.Waiting, ", ")
	if slices.ContainsFunc(row.Waiting, func(key string) bool { return !slices.Contains(reviewed, key) }) {
		return "Waits for " + waiting
	}
	return "Lead: integrate " + waiting
}

func printObjectiveStatus(w io.Writer, o ObjectiveStatusView) {
	fmt.Fprintf(w, "%s  %s\n  %s · orchestration %s · %d of %d issues done, %d reviewed, %d integrated\n",
		o.Key, o.Title, stageLabel(o.Stage), strings.ToLower(o.Orchestration), o.Progress.Done, o.Progress.Total, o.Progress.Reviewed, o.Progress.Integrated)
	if o.ChangePending {
		fmt.Fprintln(w, "  a material change awaits the Owner's approval")
	}
	conversation := "no conversation: the Owner gives it one in the objective's Overview"
	if o.Conversation != nil {
		conversation = fmt.Sprintf("conversation %d %q with %s", o.Conversation.ConversationID, o.Conversation.Title, dash(o.Conversation.Agent))
		if o.Conversation.Archived {
			conversation += " (archived)"
		}
	}
	fmt.Fprintf(w, "  %s\n  follow-ups %s · %d of %d automatic turns today · %d notes not delivered\n",
		conversation, strings.ToLower(o.FollowUps), o.FollowUpsToday, o.FollowUpCap, len(o.Undelivered))
	for _, note := range o.Undelivered[max(0, len(o.Undelivered)-shownNotes):] {
		fmt.Fprintf(w, "    - %s\n", note.Text)
	}
	if len(o.Issues) == 0 {
		fmt.Fprintln(w, "  No issues yet.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "KEY\tSTATUS\tAGENTS\tEXECUTION\tWAITS FOR\tNEXT")
	for _, row := range o.Issues {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", row.Key, row.Status, dash(row.Assignee)+" -> "+dash(row.Reviewer), executionLabel(row), dash(strings.Join(row.Waiting, ",")), dash(row.Next))
	}
	_ = tw.Flush()
}

func executionLabel(row ObjectiveIssueStatus) string {
	if row.Execution == 0 {
		return "-"
	}
	label := row.Phase
	if row.Active {
		label += " (running)"
	} else if row.Cause != "" {
		label += " (" + strings.ToLower(row.Cause) + ")"
	}
	if row.Attempt > 0 {
		label += fmt.Sprintf(" a%d", row.Attempt)
	}
	if row.ReviewRound > 0 {
		label += fmt.Sprintf(" r%d", row.ReviewRound)
	}
	if row.Verdict != "" {
		label += " " + strings.ToLower(row.Verdict)
	}
	if row.Integrated {
		label += " integrated"
	}
	return label
}
