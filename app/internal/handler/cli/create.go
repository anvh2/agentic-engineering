package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// CreateRequest is a new issue. Project is a project id or key; a project
// grant may leave it empty to mean its own project.
type CreateRequest struct {
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Project     string `json:"project,omitempty"`
	Priority    string `json:"priority,omitempty"`
	// Repositories names the linked repositories the issue works in, by name
	// or id; empty means every repository linked to the project.
	Repositories []string `json:"repositories,omitempty"`
	// BaseBranch is the branch isolated worktrees start from; empty means
	// each repository's current HEAD.
	BaseBranch string `json:"base_branch,omitempty"`
	// Objective puts the issue under an objective (Lead only); under an
	// approved one Antra starts it. Plan is the older form and names the
	// objective by its plan. DependsOn names the issues that must be done, or
	// reviewed and integrated, first.
	Objective string   `json:"objective,omitempty"`
	Plan      string   `json:"plan,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
	// Context lists what the issue's agents should start from.
	Context *models.ContextManifest `json:"context,omitempty"`
}

const contextUsage = `JSON file that lists the context the agents start from, or "-" for standard input: ` +
	`{"version":1,"entries":[{"kind":"document|outcome|code","ref":"KEY@r2, KEY@x83 or repository@commit:path","section":9,"reason":"why","required":true}]}`

// names collects a flag that may be given more than once.
type names []string

func (n *names) String() string { return strings.Join(*n, ",") }

func (n *names) Set(value string) error {
	for part := range strings.SplitSeq(value, ",") {
		if part = strings.TrimSpace(part); part != "" {
			*n = append(*n, part)
		}
	}
	return nil
}

var createCommand = command{
	name:    "create",
	summary: "Create an issue in the To Do column",
	usage:   "antra issue create --title <title> [--description <text>] [--project <id|key>] [--priority <priority>] [--repository <name|id>]... [--base-branch <branch>] [--objective <key> [--depends-on <issue>[,<issue>]]] [--context <file>] [--json]",
	setup: func(fs *flag.FlagSet) action {
		title := fs.String("title", "", "issue title (required)")
		description := fs.String("description", "", "issue description")
		project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
		priority := fs.String("priority", "", "priority: "+joinEnum(issuePriorities)+" (default NO_PRIORITY)")
		var repositories names
		fs.Var(&repositories, "repository", "a linked repository the issue works in, by name or id; repeat for more (default: every linked repository)")
		baseBranch := fs.String("base-branch", "", "branch the isolated worktrees start from (default: each repository's current branch)")
		objective := fs.String("objective", "", "objective the issue belongs to, such as AEP-OBJ-1 (Lead only); once that is approved, Antra starts the issue when it is assigned and its dependencies are done")
		plan := fs.String("plan", "", "older form of --objective: the key of the objective's plan")
		var dependsOn names
		fs.Var(&dependsOn, "depends-on", "issues that must be done, or reviewed and integrated, before this one starts; repeat or comma separate")
		listed := fs.String("context", "", contextUsage)
		return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(*title) == "" {
				return nil, nil, failure(CodeUsage, "--title is required")
			}
			if strings.TrimSpace(*priority) != "" {
				if _, failed := parsePriority(*priority); failed != nil {
					return nil, nil, failed
				}
			}
			if *objective != "" && *plan != "" {
				return nil, nil, failure(CodeUsage, "--objective and --plan cannot be combined")
			}
			if len(dependsOn) > 0 && *objective == "" && *plan == "" {
				return nil, nil, failure(CodeUsage, "--depends-on needs --objective")
			}
			manifest, failed := readManifest(*listed)
			if failed != nil {
				return nil, nil, failed
			}
			req := CreateRequest{
				Title:        *title,
				Description:  *description,
				Project:      *project,
				Priority:     *priority,
				Repositories: repositories,
				BaseBranch:   *baseBranch,
				Objective:    *objective,
				Plan:         *plan,
				DependsOn:    dependsOn,
				Context:      manifest,
			}
			result, err := client.CreateIssue(ctx, req)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { fmt.Fprintf(w, "Created %s: %s\n", result.Issue.Key, result.Issue.Title) }, nil
		}
	},
}

// CreateIssue creates an issue through the desktop's work service.
func (c *Client) CreateIssue(ctx context.Context, req CreateRequest) (IssueResult, error) {
	var result IssueResult
	err := c.do(ctx, http.MethodPost, "/v1/issues", nil, req, &result)
	return result, err
}

func (s *Server) createIssue(ctx context.Context, c *call) (any, *Error) {
	var req CreateRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	if strings.TrimSpace(req.Title) == "" {
		return nil, failure(CodeInvalid, "title is required")
	}
	priority := models.IssuePriorityNoPriority
	if req.Priority != "" {
		parsed, failed := parsePriority(req.Priority)
		if failed != nil {
			return nil, failed
		}
		priority = parsed
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	project, failed := s.resolveProject(ctx, records, req.Project, c.scope)
	if failed != nil {
		return nil, failed
	}
	scope, failed := resolveScope(ctx, records, project, req.Repositories, req.BaseBranch)
	if failed != nil {
		return nil, failed
	}
	scope.Context, failed = s.manifest(ctx, project, req.Context)
	if failed != nil {
		return nil, failed
	}
	link, failed := s.objectiveLink(ctx, c, records, project, req)
	if failed != nil {
		return nil, failed
	}
	work, failed := s.work()
	if failed != nil {
		return nil, failed
	}
	saved, err := work.Save(ctx, models.Issue{
		ProjectID:       project,
		Title:           req.Title,
		Description:     link.description(req.Description),
		Priority:        priority,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
		Scope:           scope,
	})
	if err != nil {
		return nil, serviceError(err)
	}
	if err := link.join(ctx, saved.ID); err != nil {
		failed := reasonError(err, "objective")
		failed.Message = fmt.Sprintf("created %s but could not put it under %s: %s; run antra objective link", saved.Key, link.objective.Key, failed.Message)
		return nil, failed
	}
	s.notify(saved.ID)
	return issueResult(ctx, records, saved)
}

// objectiveLink is the objective a new issue joins. The zero value leaves the
// issue standalone.
type objectiveLink struct {
	objectives Objectives
	objective  objectiveapi.Objective
	dependsOn  []int64
	by         objectiveapi.By
}

// planned reports whether the issue joins approved work, which Antra starts.
// Under a draft it is only grouped.
func (l objectiveLink) planned() bool { return l.objective.Approval != nil }

func (l objectiveLink) join(ctx context.Context, issueID int64) error {
	if l.objectives == nil {
		return nil
	}
	if !l.planned() {
		return l.objectives.Group(ctx, objectiveapi.Group{IssueID: issueID, ObjectiveID: l.objective.ID, By: l.by})
	}
	return l.objectives.PlanIssue(ctx, objectiveapi.PlanIssue{ObjectiveID: l.objective.ID, IssueID: issueID, DependsOn: l.dependsOn, By: l.by})
}

// description adds the objective and plan the issue's agents read, since an
// execution reaches Antra through MCP and not the CLI.
func (l objectiveLink) description(text string) string {
	if l.objectives == nil {
		return text
	}
	text = strings.TrimRight(text, "\n") + "\n\nObjective: " + l.objective.Key + "."
	if plan, found := l.objective.PlanDocument(); found && plan.ApprovedRevision != 0 {
		text += fmt.Sprintf(" Plan: %s, approved revision %d.", plan.Key, plan.ApprovedRevision)
	}
	return text
}

// objectiveLink checks, before the issue exists, that a Lead names an open
// objective of the issue's project and dependencies it can have.
func (s *Server) objectiveLink(ctx context.Context, c *call, records Records, project int64, req CreateRequest) (objectiveLink, *Error) {
	ref := strings.TrimSpace(req.Objective)
	if plan := strings.TrimSpace(req.Plan); ref == "" && plan != "" {
		_, document, failed := s.document(ctx, c, plan, 0)
		if failed != nil {
			return objectiveLink{}, failed
		}
		if document.Type != models.DocumentTypePlan {
			return objectiveLink{}, failure(CodeInvalid, document.Key+" is not a plan")
		}
		ref = document.ObjectiveKey
	}
	if ref == "" {
		return objectiveLink{}, nil
	}
	_, by, failed := s.leadBy(ctx, c, "create issues of an objective", "")
	if failed != nil {
		return objectiveLink{}, failed
	}
	objectives, objective, failed := s.objective(ctx, c, ref)
	if failed != nil {
		return objectiveLink{}, failed
	}
	if objective.ProjectID != project {
		return objectiveLink{}, failure(CodeNotFound, fmt.Sprintf("objective %s was not found in the issue's project", ref))
	}
	if objective.Stage == objectiveapi.StageAccepted {
		return objectiveLink{}, failure(CodeConflict, objective.Key+" is accepted; new work belongs to a new objective")
	}
	if objective.ChangePending {
		return objectiveLink{}, failure(CodeConflict, fmt.Sprintf("a material change of %s awaits the Owner's approval; create its issues after it, existing issues go on", objective.Key))
	}
	link := objectiveLink{objectives: objectives, objective: objective, by: by}
	if len(req.DependsOn) == 0 {
		return link, nil
	}
	if !link.planned() {
		return objectiveLink{}, failure(CodeConflict, fmt.Sprintf("%s is not approved, so its issues are only grouped; set dependencies with antra objective link after the approval", objective.Key))
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return objectiveLink{}, serviceError(err)
	}
	link.dependsOn, failed = findIssues(issues, req.DependsOn, c.scope)
	return link, failed
}

// resolveProject turns a project id or key into an id the grant covers. An
// all-projects grant must name the project explicitly.
func (s *Server) resolveProject(ctx context.Context, records Records, ref string, scope Scope) (int64, *Error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		if scope.ProjectID == 0 {
			return 0, failure(CodeInvalid, "--project is required for an agent that is not bound to one project")
		}
		return scope.ProjectID, nil
	}
	projects, err := records.Projects(ctx)
	if err != nil {
		return 0, serviceError(err)
	}
	id, numeric := strconv.ParseInt(ref, 10, 64)
	for _, project := range projects {
		if numeric == nil && project.ID == id || numeric != nil && strings.EqualFold(project.Key, ref) {
			if !scope.allows(project.ID) {
				return 0, forbidden()
			}
			return project.ID, nil
		}
	}
	return 0, failure(CodeNotFound, fmt.Sprintf("project %s was not found", ref))
}

// resolveScope turns repository names or ids into the ids of repositories the
// project links, so a typo fails here with the names that would work.
func resolveScope(ctx context.Context, records Records, projectID int64, refs []string, base string) (models.IssueScope, *Error) {
	scope := models.IssueScope{BaseBranch: strings.TrimSpace(base)}
	if len(refs) == 0 {
		return scope, nil
	}
	projects, err := records.Projects(ctx)
	if err != nil {
		return scope, serviceError(err)
	}
	var linked []models.Repository
	for _, project := range projects {
		if project.ID == projectID {
			linked = project.Repositories
		}
	}
	for _, ref := range refs {
		id, numeric := strconv.ParseInt(ref, 10, 64)
		found := false
		for _, repository := range linked {
			if numeric == nil && repository.ID == id || strings.EqualFold(repository.Name, ref) {
				scope.RepositoryIDs = append(scope.RepositoryIDs, repository.ID)
				found = true
				break
			}
		}
		if !found {
			known := make([]string, 0, len(linked))
			for _, repository := range linked {
				known = append(known, repository.Name)
			}
			return scope, failure(CodeNotFound, fmt.Sprintf("repository %s is not linked to the project; linked repositories: %s", ref, strings.Join(known, ", ")))
		}
	}
	return scope, nil
}
