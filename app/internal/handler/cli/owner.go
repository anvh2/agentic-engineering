package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	// ownerWait bounds a request that waits for the Owner. The card itself
	// expires earlier (acpclient.DefaultApprovalTimeout).
	ownerWait = 12 * time.Minute
	// ownerRunTimeout bounds the approved actions together.
	ownerRunTimeout = 2 * time.Minute
	maxOwnerActions = 50
	maxOwnerReason  = 1000
	verbClose       = "close"
	verbAccept      = "accept"
)

// Confirm shows the Owner a Decision card in the conversation of scope and
// waits for the answer.
type Confirm func(ctx context.Context, scope Scope, title, message string) (collaborationapi.Confirmation, error)

// OwnerRequest asks the Owner to authorize actions only the Owner may take.
// Close names issues to move to Done, Accept objectives to accept after that.
type OwnerRequest struct {
	Close  []string `json:"close,omitempty"`
	Accept []string `json:"accept,omitempty"`
	Reason string   `json:"reason"`
}

// OwnerResult is what became of each approved action. Approval is the id of
// the card the Owner approved; the records of the actions name it too.
type OwnerResult struct {
	Approval string        `json:"approval"`
	Actions  []OwnerAction `json:"actions"`
}

// OwnerAction is one approved action. Error is empty when it was done.
type OwnerAction struct {
	Action string `json:"action"`
	Ref    string `json:"ref"`
	Error  string `json:"error,omitempty"`
}

// ownerAction is an action as the card describes it. run holds the versions
// that were shown, so the services refuse it when something changed since.
type ownerAction struct {
	verb, ref, detail string
	run               func(ctx context.Context, note string) error
	// issueID is the issue the action closes, zero for another action.
	issueID int64
}

var ownerCommands = []command{requestCommand}

var requestCommand = command{
	name:    "request",
	summary: "Ask the Owner to approve closing issues and accepting objectives, all in one card, and do it once approved (Lead only)",
	usage:   "antra owner request [--close <issue,...>] [--accept <objective,...>] --reason <text> [--json]",
	timeout: ownerWait,
	setup: func(fs *flag.FlagSet) action {
		closes := fs.String("close", "", "issues to move to Done, separated by commas")
		accepts := fs.String("accept", "", "objectives to accept after the issues are closed, separated by commas")
		reason := fs.String("reason", "", "why, shown to the Owner and kept with each record (required)")
		return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
			req := OwnerRequest{Close: splitRefs(*closes), Accept: splitRefs(*accepts), Reason: *reason}
			if len(req.Close)+len(req.Accept) == 0 || strings.TrimSpace(req.Reason) == "" {
				return nil, nil, failure(CodeUsage, "name issues with --close or objectives with --accept, and give a --reason")
			}
			result, err := client.RequestOwner(ctx, req)
			if err != nil {
				return nil, nil, err
			}
			if slices.ContainsFunc(result.Actions, func(done OwnerAction) bool { return done.Error != "" }) {
				var text strings.Builder
				printOwnerResult(&text, result)
				return nil, nil, failure(CodeConflict, "not every approved action was done; a new request is needed for the rest\n"+text.String())
			}
			return result, func(w io.Writer) { printOwnerResult(w, result) }, nil
		}
	},
}

// RequestOwner asks the Owner and returns once the approved actions ran.
func (c *Client) RequestOwner(ctx context.Context, req OwnerRequest) (OwnerResult, error) {
	var result OwnerResult
	err := c.do(ctx, http.MethodPost, "/v1/owner/requests", nil, req, &result)
	return result, err
}

// requestOwner checks the actions, shows them to the Owner and, once approved,
// runs exactly those. The approval lives only in this call: nothing is stored
// that a later request could use.
func (s *Server) requestOwner(ctx context.Context, c *call) (any, *Error) {
	logger := s.log.WithName("Server.requestOwner").WithValues("agent_id", c.scope.AgentID, "conversation_id", c.scope.ConversationID)
	var req OwnerRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	if c.scope.ProjectID == 0 {
		return nil, forbidden()
	}
	records, by, failed := s.leadBy(ctx, c, "ask for the Owner's approval", cardText(req.Reason))
	if failed != nil {
		return nil, failed
	}
	if by.Reason == "" || len(by.Reason) > maxOwnerReason {
		return nil, failure(CodeInvalid, fmt.Sprintf("the reason must hold 1 to %d bytes", maxOwnerReason))
	}
	if count := len(req.Close) + len(req.Accept); count == 0 || count > maxOwnerActions {
		return nil, failure(CodeInvalid, fmt.Sprintf("a request holds 1 to %d actions", maxOwnerActions))
	}
	if s.sources.Confirm == nil {
		return nil, notReady()
	}
	// settled are the issues that are done once every action ran.
	settled := map[string]bool{}
	closes, failed := s.closeActions(ctx, c, records, req.Close, settled)
	if failed != nil {
		return nil, failed
	}
	accepts, failed := s.acceptActions(ctx, c, req.Accept, settled)
	if failed != nil {
		return nil, failed
	}
	released, failed := s.released(ctx, c, req.Accept, settled)
	if failed != nil {
		return nil, failed
	}
	title, message := describeRequest(by, closes, accepts, released)
	answer, err := s.sources.Confirm(ctx, c.scope, title, message)
	if err != nil {
		return nil, failure(CodeConflict, "the Owner could not be asked: "+err.Error())
	}
	logger.Info("the Owner's answer to a request", "approval", answer.ID, "approved", answer.Approved(), "outcome", answer.Outcome, "request", title)
	if !answer.Approved() {
		return nil, notApproved(answer)
	}
	// What the Owner approved is carried out even if the command is gone.
	run, cancel := context.WithTimeout(models.WithActor(context.WithoutCancel(ctx), models.ActorHuman), ownerRunTimeout)
	defer cancel()
	note := fmt.Sprintf("Approved by the Owner in conversation %d (approval %s), requested by %s: %s", c.scope.ConversationID, answer.ID, by.Name, by.Reason)
	done := perform(run, closes, note)
	// Only now, with all of them closed, may the orchestration look at them:
	// one by one, a closed issue could start another of the same request.
	for _, action := range closes {
		s.notify(action.issueID)
	}
	return OwnerResult{Approval: answer.ID, Actions: append(done, perform(run, accepts, note)...)}, nil
}

// notApproved words every end of a card other than an approval.
func notApproved(answer collaborationapi.Confirmation) *Error {
	if answer.Outcome == collaborationapi.ConfirmationAnswered {
		return failure(CodeForbidden, "the Owner rejected the request; nothing was changed")
	}
	if answer.Outcome == collaborationapi.ConfirmationTimedOut {
		return failure(CodeTimeout, "the Owner did not answer in time; nothing was changed")
	}
	return failure(CodeCanceled, "the request ended without an answer of the Owner; nothing was changed")
}

// perform runs each action. One that fails does not hold up the others: every
// service still applies its own rules to each.
func perform(ctx context.Context, actions []ownerAction, note string) []OwnerAction {
	done := make([]OwnerAction, 0, len(actions))
	for _, action := range actions {
		result := OwnerAction{Action: action.verb, Ref: action.ref}
		if err := action.run(ctx, note); err != nil {
			result.Error = reasonError(err, action.ref).Message
		}
		done = append(done, result)
	}
	return done
}

func (s *Server) closeActions(ctx context.Context, c *call, records Records, refs []string, settled map[string]bool) ([]ownerAction, *Error) {
	if len(refs) == 0 {
		return nil, nil
	}
	work, failed := s.work()
	if failed != nil {
		return nil, failed
	}
	executions, failed := s.executions()
	if failed != nil {
		return nil, failed
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	var actions []ownerAction
	for _, ref := range refs {
		issue, failed := findIssue(issues, ref, c.scope)
		if failed != nil {
			return nil, failed
		}
		if settled[issue.Key] {
			return nil, failure(CodeInvalid, issue.Key+" is named twice")
		}
		if issue.Status == models.IssueStatusDone {
			return nil, failure(CodeConflict, issue.Key+" is already done")
		}
		execution, err := executions.Get(ctx, issue.ID)
		if err != nil {
			return nil, serviceError(err)
		}
		if execution.Active {
			return nil, failure(CodeConflict, issue.Key+" is running; stop it before asking to close it")
		}
		settled[issue.Key] = true
		actions = append(actions, ownerAction{
			verb:   verbClose,
			ref:    issue.Key,
			detail: fmt.Sprintf("%s %s (%s; %s)", issue.Key, cardText(issue.Title), plain(string(issue.Status)), workDone(execution)),
			run: func(ctx context.Context, note string) error {
				_, err := work.CompleteManually(ctx, issue.ID, issue.Version, note)
				return err
			},
			issueID: issue.ID,
		})
	}
	return actions, nil
}

func (s *Server) acceptActions(ctx context.Context, c *call, refs []string, settled map[string]bool) ([]ownerAction, *Error) {
	closing := map[string]bool{}
	for key := range settled {
		closing[objectiveapi.UnfinishedBlocker(key)] = true
	}
	named := map[int64]bool{}
	var actions []ownerAction
	for _, ref := range refs {
		objectives, objective, failed := s.objective(ctx, c, ref)
		if failed != nil {
			return nil, failed
		}
		if named[objective.ID] {
			return nil, failure(CodeInvalid, objective.Key+" is named twice")
		}
		named[objective.ID] = true
		if objective.Stage == objectiveapi.StageAccepted {
			return nil, failure(CodeConflict, objective.Key+" is already accepted")
		}
		blockers := slices.DeleteFunc(slices.Clone(objective.Blockers), func(blocker string) bool { return closing[blocker] })
		if len(blockers) > 0 {
			return nil, failure(CodeConflict, fmt.Sprintf("%s cannot be accepted yet: %s", objective.Key, strings.Join(blockers, "; ")))
		}
		report, _ := objective.Report()
		accept := objectiveapi.Accept{
			ObjectiveID: objective.ID,
			Report:      objectiveapi.DocumentRevision{DocumentID: report.ID, Revision: report.Revision},
		}
		detail := fmt.Sprintf("%s %s, on %s revision %d (verdict: %s)", objective.Key, cardText(objective.Title), report.Key, report.Revision, plain(string(report.Verdict)))
		var reviewed []string
		for _, issue := range objective.Issues {
			if !issue.Planned || issue.Status == models.IssueStatusDone || settled[issue.Key] {
				continue
			}
			settled[issue.Key] = true
			accept.Issues = append(accept.Issues, objectiveapi.ShownIssue{IssueID: issue.ID, ExecutionID: issue.ExecutionID, Review: issue.Review})
			label := issue.Key
			if !issue.Integrated {
				label += " (not found in the target branch)"
			}
			reviewed = append(reviewed, label)
		}
		if len(reviewed) > 0 {
			detail += "; with it the reviewed " + strings.Join(reviewed, ", ")
		}
		actions = append(actions, ownerAction{
			verb:   verbAccept,
			ref:    objective.Key,
			detail: detail,
			run: func(ctx context.Context, note string) error {
				accept.Note = note
				_, err := objectives.Accept(ctx, accept, objectiveapi.By{Name: documentapi.OwnerAuthor, Actor: models.ActorHuman, ConversationID: c.scope.ConversationID})
				return err
			},
		})
	}
	return actions, nil
}

// released names the planned issues of running objectives that wait only for
// issues of this request, so Antra may start paid work on them.
func (s *Server) released(ctx context.Context, c *call, accepted []string, settled map[string]bool) ([]string, *Error) {
	objectives, failed := s.objectives()
	if failed != nil {
		return nil, failed
	}
	summaries, err := objectives.List(ctx, objectiveapi.Query{ProjectID: c.scope.ProjectID})
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	var released []string
	for _, summary := range summaries {
		ends := slices.ContainsFunc(accepted, func(ref string) bool {
			return strings.EqualFold(ref, summary.Key) || ref == fmt.Sprint(summary.ID)
		})
		if summary.Orchestration != models.OrchestrationRunning || ends {
			continue
		}
		objective, err := objectives.Get(ctx, summary.ID)
		if err != nil {
			return nil, reasonError(err, "objective")
		}
		for _, issue := range objective.Issues {
			waits := slices.ContainsFunc(issue.Waiting, func(key string) bool { return !settled[key] })
			if issue.Planned && issue.Status == models.IssueStatusTodo && !settled[issue.Key] && len(issue.Waiting) > 0 && !waits {
				released = append(released, issue.Key)
			}
		}
	}
	return released, nil
}

// describeRequest writes the card, the consequences before the list, which can
// be long. Everything but titles and the reason is Antra's own words, and each
// of those stays on its line, so an agent cannot make the card say something
// else.
func describeRequest(by objectiveapi.By, closes, accepts []ownerAction, released []string) (title, message string) {
	text := []string{fmt.Sprintf("Requested by %s. Reason given: %s", by.Name, by.Reason), "", "What happens if you approve:"}
	var parts, lists []string
	list := func(heading string, actions []ownerAction) {
		lists = append(lists, "", heading)
		for _, action := range actions {
			lists = append(lists, "• "+action.detail)
		}
	}
	if len(closes) > 0 {
		parts = append(parts, "close "+counted(len(closes), "issue"))
		text = append(text, "• Closing records your decision only. It adds no review, and commits, merges or delivers nothing.")
		list("Move to Done:", closes)
	}
	if len(accepts) > 0 {
		parts = append(parts, "accept "+counted(len(accepts), "objective"))
		text = append(text, "• An accepted objective is finished: its orchestration ends and nothing more starts in it.")
		list("Accept as delivered:", accepts)
	}
	starts := "• No waiting issue starts because of this."
	if len(released) > 0 {
		starts = "• Antra may start work that waited for these issues, which costs tokens: " + strings.Join(released, ", ") + "."
	}
	text = append(text, starts, "• The approval covers only this list, as it is now, once.")
	text = append(text, lists...)
	title = strings.Join(parts, " and ")
	return strings.ToUpper(title[:1]) + title[1:], strings.Join(text, "\n")
}

// cardText is text an agent wrote as the card shows it: on one line, without
// characters that do not print or that change the direction of the text.
func cardText(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, oneLine(text))
}

func workDone(execution executionapi.Execution) string {
	if execution.ID == 0 {
		return "never run in Antra, no review"
	}
	if execution.Metadata.Verdict == models.ReviewVerdictApproved {
		return "execution " + plain(string(execution.Phase)) + ", review approved"
	}
	return "execution " + plain(string(execution.Phase)) + ", no approved review"
}

func plain(enum string) string { return strings.ToLower(strings.ReplaceAll(enum, "_", " ")) }

func counted(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func splitRefs(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' })
}

func printOwnerResult(w io.Writer, result OwnerResult) {
	fmt.Fprintf(w, "The Owner approved the request (approval %s).\n", result.Approval)
	for _, action := range result.Actions {
		state := "done"
		if action.Error != "" {
			state = "FAILED: " + action.Error
		}
		fmt.Fprintf(w, "  %s %s: %s\n", action.Action, action.Ref, state)
	}
}
