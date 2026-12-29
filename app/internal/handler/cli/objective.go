package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"text/tabwriter"
	"time"

	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// Objectives reads and changes objectives through the objective service, the
// same one the desktop uses. Approval, follow-ups and the primary conversation
// are the Owner's, so the CLI has no way to reach them.
type Objectives interface {
	List(ctx context.Context, query objectiveapi.Query) ([]objectiveapi.Summary, error)
	Resolve(ctx context.Context, ref string) (int64, error)
	Get(ctx context.Context, id int64) (objectiveapi.Objective, error)
	Create(ctx context.Context, create objectiveapi.Create) (objectiveapi.Objective, error)
	Update(ctx context.Context, update objectiveapi.Update) (objectiveapi.Objective, error)
	Attach(ctx context.Context, attach objectiveapi.Attach) error
	Group(ctx context.Context, group objectiveapi.Group) error
	PlanIssue(ctx context.Context, plan objectiveapi.PlanIssue) error
	Orchestrate(ctx context.Context, id int64, state models.Orchestration, by objectiveapi.By) (objectiveapi.Objective, error)
	MayStart(ctx context.Context, issueID int64) error
	MayStartAfterReview(ctx context.Context, issueID int64) ([]string, error)
	FollowUp(ctx context.Context, id int64) (objectiveapi.FollowUp, error)
	// Accept is the Owner's: only an approved request reaches it.
	Accept(ctx context.Context, accept objectiveapi.Accept, by objectiveapi.By) (objectiveapi.Objective, error)
}

// ObjectiveView is the CLI representation of an objective. Its issues are in
// objective status.
type ObjectiveView struct {
	ID            int64                 `json:"id"`
	UID           string                `json:"uid"`
	Key           string                `json:"key"`
	Project       string                `json:"project"`
	Title         string                `json:"title"`
	Description   string                `json:"description,omitempty"`
	Scope         string                `json:"scope,omitempty"`
	Stage         string                `json:"stage"`
	Orchestration string                `json:"orchestration"`
	Plan          string                `json:"plan,omitempty"`
	Progress      objectiveapi.Progress `json:"progress"`
	// ChangePending says a material change waits for the Owner's approval.
	ChangePending bool                    `json:"change_pending"`
	ApprovedAt    *time.Time              `json:"approved_at,omitempty"`
	AcceptedAt    *time.Time              `json:"accepted_at,omitempty"`
	Documents     []ObjectiveDocumentView `json:"documents,omitempty"`
	// Blockers says why the Owner cannot accept the objective yet.
	Blockers  []string  `json:"blockers,omitempty"`
	Author    string    `json:"author"`
	Version   int64     `json:"version"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ObjectiveDocumentView is a document of an objective.
type ObjectiveDocumentView struct {
	Key              string `json:"key"`
	Type             string `json:"type"`
	Title            string `json:"title"`
	Revision         int64  `json:"revision"`
	ApprovedRevision int64  `json:"approved_revision"`
	Verdict          string `json:"verdict,omitempty"`
}

// ObjectiveListResult is the response of objective list.
type ObjectiveListResult struct {
	Objectives []ObjectiveView `json:"objectives"`
}

// ObjectiveResult is the response of every command that reads or changes one
// objective.
type ObjectiveResult struct {
	Objective ObjectiveView `json:"objective"`
}

// ObjectiveCreate is a new objective.
type ObjectiveCreate struct {
	Project     string `json:"project,omitempty"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Scope       string `json:"scope,omitempty"`
}

// ObjectiveUpdate changes an objective's own text; an absent field stays.
// Version is the one the text was edited from; zero means the latest.
type ObjectiveUpdate struct {
	Version     int64   `json:"version,omitempty"`
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Scope       *string `json:"scope,omitempty"`
	Reason      string  `json:"reason,omitempty"`
}

// ObjectiveControl pauses, stops or resumes an objective's orchestration.
type ObjectiveControl struct {
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// LinkRequest plans an existing issue with the issues it waits for.
type LinkRequest struct {
	DependsOn []string `json:"depends_on,omitempty"`
}

var objectiveCommands = []command{
	{
		name:    "list",
		summary: "List a project's objectives with their stage and progress",
		usage:   "antra objective list [--project <id|key>] [--json]",
		setup: func(fs *flag.FlagSet) action {
			project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				result, err := client.ListObjectives(ctx, *project)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectives(w, result.Objectives) }, nil
			}
		},
	},
	{
		name:    "get",
		summary: "Show an objective: description, scope, stage, documents and what blocks its acceptance",
		usage:   "antra objective get <id|key> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetObjective(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjective(w, result.Objective) }, nil
			}
		},
	},
	objectiveStatusCommand,
	{
		name:    "create",
		summary: "Create an objective; the Owner approves it once it has a plan (Lead only)",
		usage:   "antra objective create --title <title> [--description <text>] [--scope <text>] [--project <id|key>] [--json]",
		setup: func(fs *flag.FlagSet) action {
			var req ObjectiveCreate
			fs.StringVar(&req.Title, "title", "", "objective title (required)")
			fs.StringVar(&req.Description, "description", "", "why and what, Markdown")
			fs.StringVar(&req.Scope, "scope", "", "what is in and out, Markdown; the Owner approves it")
			fs.StringVar(&req.Project, "project", "", "project id or key; defaults to the project of the agent's grant")
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				if strings.TrimSpace(req.Title) == "" {
					return nil, nil, failure(CodeUsage, "--title is required")
				}
				result, err := client.CreateObjective(ctx, req)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectiveLine(w, "Created", result.Objective) }, nil
			}
		},
	},
	{
		name:    "update",
		summary: "Change an objective's title, description or scope; a new scope needs the Owner's approval again (Lead only)",
		usage:   "antra objective update <id|key> [--title <title>] [--description <text>] [--scope <text>] [--reason <text>] [--version <n>] [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			title := fs.String("title", "", "new title")
			description := fs.String("description", "", "new description")
			scope := fs.String("scope", "", "new scope")
			reason := fs.String("reason", "", "why it changes")
			version := fs.Int64("version", 0, "version you edited; refused when it changed since (default: the latest)")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				req := ObjectiveUpdate{Version: *version, Reason: *reason}
				fs.Visit(func(given *flag.Flag) {
					switch given.Name {
					case "title":
						req.Title = title
					case "description":
						req.Description = description
					case "scope":
						req.Scope = scope
					}
				})
				if req.Title == nil && req.Description == nil && req.Scope == nil {
					return nil, nil, failure(CodeUsage, "nothing to change: give --title, --description or --scope")
				}
				result, err := client.UpdateObjective(ctx, args[0], req)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectiveLine(w, "Updated", result.Objective) }, nil
			}
		},
	},
	{
		name:    "link",
		summary: "Make an existing issue part of an approved objective, with the issues it waits for (Lead only)",
		usage:   "antra objective link <objective> <issue> [--depends-on <issue>[,<issue>]] [--json]",
		args:    2,
		setup: func(fs *flag.FlagSet) action {
			var dependsOn names
			fs.Var(&dependsOn, "depends-on", "issues that must be done, or reviewed and integrated, before this one starts; repeat or comma separate")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.LinkObjectiveIssue(ctx, args[0], args[1], dependsOn)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectiveLine(w, "Linked "+args[1]+" to", result.Objective) }, nil
			}
		},
	},
	{
		name:    "attach",
		summary: "Put a standalone document under an objective (Lead only)",
		usage:   "antra objective attach <objective> <document> [--json]",
		args:    2,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.AttachDocument(ctx, args[0], args[1])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectiveLine(w, "Attached "+args[1]+" to", result.Objective) }, nil
			}
		},
	},
	controlCommand("pause", "Paused", "Start none of the objective's issues for now; running ones go on (Lead only)", models.OrchestrationPaused),
	controlCommand("stop", "Stopped", "Stop the objective's running issues and start none; work and sessions stay (Lead only)", models.OrchestrationStopped),
	controlCommand("resume", "Resumed", "Go on with an objective an agent paused or stopped; the Owner resumes what the Owner halted (Lead only)", models.OrchestrationRunning),
}

func controlCommand(name, verb, summary string, state models.Orchestration) command {
	return command{
		name:    name,
		summary: summary,
		usage:   "antra objective " + name + " <id|key> [--reason <text>] [--json]",
		args:    1,
		setup: func(fs *flag.FlagSet) action {
			reason := fs.String("reason", "", "why, kept in the objective's history")
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.ControlObjective(ctx, args[0], ObjectiveControl{State: string(state), Reason: *reason})
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printObjectiveLine(w, verb, result.Objective) }, nil
			}
		},
	}
}

func objectivePath(ref string) string {
	return "/v1/objectives/" + url.PathEscape(strings.TrimSpace(ref))
}

// ListObjectives lists a project's objectives.
func (c *Client) ListObjectives(ctx context.Context, project string) (ObjectiveListResult, error) {
	query := url.Values{}
	if project != "" {
		query.Set("project", project)
	}
	var result ObjectiveListResult
	err := c.do(ctx, http.MethodGet, "/v1/objectives", query, nil, &result)
	return result, err
}

// GetObjective reads an objective.
func (c *Client) GetObjective(ctx context.Context, ref string) (ObjectiveResult, error) {
	var result ObjectiveResult
	err := c.do(ctx, http.MethodGet, objectivePath(ref), nil, nil, &result)
	return result, err
}

// CreateObjective creates an objective.
func (c *Client) CreateObjective(ctx context.Context, req ObjectiveCreate) (ObjectiveResult, error) {
	var result ObjectiveResult
	err := c.do(ctx, http.MethodPost, "/v1/objectives", nil, req, &result)
	return result, err
}

// UpdateObjective changes an objective's own text.
func (c *Client) UpdateObjective(ctx context.Context, ref string, req ObjectiveUpdate) (ObjectiveResult, error) {
	var result ObjectiveResult
	err := c.do(ctx, http.MethodPatch, objectivePath(ref), nil, req, &result)
	return result, err
}

// ControlObjective pauses, stops or resumes an objective.
func (c *Client) ControlObjective(ctx context.Context, ref string, req ObjectiveControl) (ObjectiveResult, error) {
	var result ObjectiveResult
	err := c.do(ctx, http.MethodPost, objectivePath(ref)+"/orchestration", nil, req, &result)
	return result, err
}

// LinkObjectiveIssue plans an issue under an objective.
func (c *Client) LinkObjectiveIssue(ctx context.Context, ref, issue string, dependsOn []string) (ObjectiveResult, error) {
	var result ObjectiveResult
	err := c.do(ctx, http.MethodPut, objectivePath(ref)+"/issues/"+url.PathEscape(strings.TrimSpace(issue)), nil, LinkRequest{DependsOn: dependsOn}, &result)
	return result, err
}

// AttachDocument puts a document under an objective.
func (c *Client) AttachDocument(ctx context.Context, ref, document string) (ObjectiveResult, error) {
	var result ObjectiveResult
	err := c.do(ctx, http.MethodPut, objectivePath(ref)+"/documents/"+url.PathEscape(strings.TrimSpace(document)), nil, struct{}{}, &result)
	return result, err
}

func (s *Server) objectives() (Objectives, *Error) {
	if s.sources.Objectives == nil {
		return nil, notReady()
	}
	objectives, err := s.sources.Objectives()
	if err != nil || objectives == nil {
		return nil, notReady()
	}
	return objectives, nil
}

// objective reads the objective ref names. One of a project the grant does
// not cover is reported missing, so a grant never learns what others hold.
func (s *Server) objective(ctx context.Context, c *call, ref string) (Objectives, objectiveapi.Objective, *Error) {
	objectives, failed := s.objectives()
	if failed != nil {
		return nil, objectiveapi.Objective{}, failed
	}
	missing := failure(CodeNotFound, fmt.Sprintf("objective %s was not found", ref))
	id, err := objectives.Resolve(ctx, ref)
	if err != nil {
		return nil, objectiveapi.Objective{}, missing
	}
	objective, err := objectives.Get(ctx, id)
	if err != nil {
		return nil, objectiveapi.Objective{}, reasonError(err, "objective")
	}
	if !c.scope.allows(objective.ProjectID) {
		return nil, objectiveapi.Objective{}, missing
	}
	return objectives, objective, nil
}

// leadBy checks that the caller is an active Lead and names it as the author
// of a change, with the conversation its command came from.
func (s *Server) leadBy(ctx context.Context, c *call, action, reason string) (Records, objectiveapi.By, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, objectiveapi.By{}, failed
	}
	lead, failed := requireLead(ctx, records, c.scope, action)
	if failed != nil {
		return nil, objectiveapi.By{}, failed
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > objectiveapi.MaxReasonBytes {
		return nil, objectiveapi.By{}, failure(CodeInvalid, fmt.Sprintf("the reason is longer than %d bytes", objectiveapi.MaxReasonBytes))
	}
	by := objectiveapi.By{
		Name:           lead.Username,
		Actor:          models.ActorRuntime,
		ConversationID: c.scope.ConversationID,
		Reason:         reason,
	}
	return records, by, nil
}

func (s *Server) listObjectives(ctx context.Context, c *call) (any, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	project, failed := s.resolveProject(ctx, records, c.request.URL.Query().Get("project"), c.scope)
	if failed != nil {
		return nil, failed
	}
	objectives, failed := s.objectives()
	if failed != nil {
		return nil, failed
	}
	found, err := objectives.List(ctx, objectiveapi.Query{ProjectID: project})
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	result := ObjectiveListResult{Objectives: make([]ObjectiveView, 0, len(found))}
	for _, summary := range found {
		result.Objectives = append(result.Objectives, objectiveSummaryView(summary))
	}
	return result, nil
}

func (s *Server) getObjective(ctx context.Context, c *call) (any, *Error) {
	_, objective, failed := s.objective(ctx, c, c.request.PathValue("ref"))
	if failed != nil {
		return nil, failed
	}
	return ObjectiveResult{Objective: objectiveView(objective)}, nil
}

func (s *Server) createObjective(ctx context.Context, c *call) (any, *Error) {
	var req ObjectiveCreate
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	records, by, failed := s.leadBy(ctx, c, "create an objective", "")
	if failed != nil {
		return nil, failed
	}
	project, failed := s.resolveProject(ctx, records, req.Project, c.scope)
	if failed != nil {
		return nil, failed
	}
	objectives, failed := s.objectives()
	if failed != nil {
		return nil, failed
	}
	create := objectiveapi.Create{
		ProjectID:   project,
		Title:       req.Title,
		Description: req.Description,
		Scope:       req.Scope,
		By:          by,
	}
	created, err := objectives.Create(ctx, create)
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	return ObjectiveResult{Objective: objectiveView(created)}, nil
}

func (s *Server) updateObjective(ctx context.Context, c *call) (any, *Error) {
	var req ObjectiveUpdate
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	objectives, current, failed := s.objective(ctx, c, c.request.PathValue("ref"))
	if failed != nil {
		return nil, failed
	}
	_, by, failed := s.leadBy(ctx, c, "change an objective", req.Reason)
	if failed != nil {
		return nil, failed
	}
	version := req.Version
	if version == 0 {
		version = current.Version
	}
	update := objectiveapi.Update{
		ObjectiveID: current.ID,
		Version:     version,
		Title:       req.Title,
		Description: req.Description,
		Scope:       req.Scope,
		By:          by,
	}
	updated, err := objectives.Update(ctx, update)
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	return ObjectiveResult{Objective: objectiveView(updated)}, nil
}

func (s *Server) controlObjective(ctx context.Context, c *call) (any, *Error) {
	var req ObjectiveControl
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	return s.orchestrate(ctx, c, c.request.PathValue("ref"), req)
}

func (s *Server) orchestrate(ctx context.Context, c *call, ref string, req ObjectiveControl) (any, *Error) {
	objectives, objective, failed := s.objective(ctx, c, ref)
	if failed != nil {
		return nil, failed
	}
	_, by, failed := s.leadBy(ctx, c, "pause, stop or resume an objective", req.Reason)
	if failed != nil {
		return nil, failed
	}
	changed, err := objectives.Orchestrate(ctx, objective.ID, models.Orchestration(req.State), by)
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	return ObjectiveResult{Objective: objectiveView(changed)}, nil
}

func (s *Server) linkObjectiveIssue(ctx context.Context, c *call) (any, *Error) {
	return s.linkIssue(ctx, c, c.request.PathValue("ref"))
}

func (s *Server) linkIssue(ctx context.Context, c *call, ref string) (any, *Error) {
	var req LinkRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	objectives, objective, failed := s.objective(ctx, c, ref)
	if failed != nil {
		return nil, failed
	}
	records, by, failed := s.leadBy(ctx, c, "plan issues of an objective", "")
	if failed != nil {
		return nil, failed
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	issue, failed := findIssue(issues, c.request.PathValue("issue"), c.scope)
	if failed != nil {
		return nil, failed
	}
	dependsOn, failed := findIssues(issues, req.DependsOn, c.scope)
	if failed != nil {
		return nil, failed
	}
	plan := objectiveapi.PlanIssue{
		ObjectiveID: objective.ID,
		IssueID:     issue.ID,
		DependsOn:   dependsOn,
		By:          by,
	}
	if err := objectives.PlanIssue(ctx, plan); err != nil {
		return nil, reasonError(err, "objective")
	}
	s.notify(issue.ID)
	updated, err := objectives.Get(ctx, objective.ID)
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	return ObjectiveResult{Objective: objectiveView(updated)}, nil
}

// findIssues resolves issue references into ids.
func findIssues(issues []workapi.Issue, refs []string, scope Scope) ([]int64, *Error) {
	var ids []int64
	for _, ref := range refs {
		issue, failed := findIssue(issues, ref, scope)
		if failed != nil {
			return nil, failed
		}
		ids = append(ids, issue.ID)
	}
	return ids, nil
}

func (s *Server) attachDocument(ctx context.Context, c *call) (any, *Error) {
	objectives, objective, failed := s.objective(ctx, c, c.request.PathValue("ref"))
	if failed != nil {
		return nil, failed
	}
	_, by, failed := s.leadBy(ctx, c, "attach documents to an objective", "")
	if failed != nil {
		return nil, failed
	}
	_, document, failed := s.document(ctx, c, c.request.PathValue("document"), 0)
	if failed != nil {
		return nil, failed
	}
	if err := objectives.Attach(ctx, objectiveapi.Attach{DocumentID: document.ID, ObjectiveID: objective.ID, By: by}); err != nil {
		return nil, reasonError(err, "objective")
	}
	updated, err := objectives.Get(ctx, objective.ID)
	if err != nil {
		return nil, reasonError(err, "objective")
	}
	return ObjectiveResult{Objective: objectiveView(updated)}, nil
}

func objectiveSummaryView(summary objectiveapi.Summary) ObjectiveView {
	return ObjectiveView{
		ID:            summary.ID,
		UID:           summary.UID,
		Key:           summary.Key,
		Project:       summary.ProjectKey,
		Title:         summary.Title,
		Stage:         string(summary.Stage),
		Orchestration: string(summary.Orchestration),
		Plan:          summary.Plan,
		Progress:      summary.Progress,
		ChangePending: summary.ChangePending,
		ApprovedAt:    summary.ApprovedAt,
		AcceptedAt:    summary.AcceptedAt,
		Author:        summary.Author,
		Version:       summary.Version,
		UpdatedAt:     summary.UpdatedAt,
	}
}

func objectiveView(objective objectiveapi.Objective) ObjectiveView {
	view := objectiveSummaryView(objective.Summary)
	view.Description, view.Scope, view.Blockers = objective.Description, objective.Scope, objective.Blockers
	for _, document := range objective.Documents {
		view.Documents = append(view.Documents, ObjectiveDocumentView{
			Key:              document.Key,
			Type:             strings.ToLower(string(document.Type)),
			Title:            document.Title,
			Revision:         document.Revision,
			ApprovedRevision: document.ApprovedRevision,
			Verdict:          string(document.Verdict),
		})
	}
	return view
}

func stageLabel(stage string) string { return strings.ToLower(strings.ReplaceAll(stage, "_", " ")) }

func printObjectives(w io.Writer, objectives []ObjectiveView) {
	if len(objectives) == 0 {
		fmt.Fprintln(w, "No objectives.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "KEY\tSTAGE\tORCHESTRATION\tDONE\tPLAN\tTITLE")
	for _, o := range objectives {
		fmt.Fprintf(table, "%s\t%s\t%s\t%d/%d\t%s\t%s\n", o.Key, stageLabel(o.Stage), strings.ToLower(o.Orchestration), o.Progress.Done, o.Progress.Total, dash(o.Plan), oneLine(o.Title))
	}
	_ = table.Flush()
}

func printObjective(w io.Writer, o ObjectiveView) {
	fmt.Fprintf(w, "%s  %s\n  %s · orchestration %s · %d of %d issues done\n", o.Key, o.Title, stageLabel(o.Stage), strings.ToLower(o.Orchestration), o.Progress.Done, o.Progress.Total)
	if o.ChangePending {
		fmt.Fprintln(w, "  A material change awaits the Owner's approval; new issues are planned after it.")
	}
	for _, section := range []struct{ name, text string }{{"Description", o.Description}, {"Scope", o.Scope}} {
		if section.text != "" {
			fmt.Fprintf(w, "\n%s:\n%s\n", section.name, strings.TrimRight(section.text, "\n"))
		}
	}
	if len(o.Documents) > 0 {
		fmt.Fprintln(w, "\nDocuments:")
	}
	for _, document := range o.Documents {
		state := "not approved"
		if document.Verdict != "" {
			state = document.Verdict
		} else if document.ApprovedRevision != 0 {
			state = fmt.Sprintf("revision %d approved", document.ApprovedRevision)
		}
		fmt.Fprintf(w, "  %s  %s · %s · revision %d · %s\n", document.Key, document.Title, document.Type, document.Revision, state)
	}
	if len(o.Blockers) > 0 {
		fmt.Fprintf(w, "\nBefore acceptance:\n  - %s\n", strings.Join(o.Blockers, "\n  - "))
	}
}

func printObjectiveLine(w io.Writer, verb string, o ObjectiveView) {
	fmt.Fprintf(w, "%s %s (%s, orchestration %s): %s\n", verb, o.Key, stageLabel(o.Stage), strings.ToLower(o.Orchestration), o.Title)
}
