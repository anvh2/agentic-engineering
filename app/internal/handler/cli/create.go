package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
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
	// Plan ties the issue to a plan's approved revision (Lead only), and
	// DependsOn names the plan's issues that must be done first.
	Plan      string   `json:"plan,omitempty"`
	DependsOn []string `json:"depends_on,omitempty"`
}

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
	usage:   "antra issue create --title <title> [--description <text>] [--project <id|key>] [--priority <priority>] [--repository <name|id>]... [--base-branch <branch>] [--plan <key> [--depends-on <issue>[,<issue>]]] [--json]",
	setup: func(fs *flag.FlagSet) action {
		title := fs.String("title", "", "issue title (required)")
		description := fs.String("description", "", "issue description")
		project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
		priority := fs.String("priority", "", "priority: "+joinEnum(issuePriorities)+" (default NO_PRIORITY)")
		var repositories names
		fs.Var(&repositories, "repository", "a linked repository the issue works in, by name or id; repeat for more (default: every linked repository)")
		baseBranch := fs.String("base-branch", "", "branch the isolated worktrees start from (default: each repository's current branch)")
		plan := fs.String("plan", "", "approved plan the issue implements, such as AEP-PLAN-1 (Lead only); Antra starts it once assigned and its dependencies are done")
		var dependsOn names
		fs.Var(&dependsOn, "depends-on", "issues of the plan that must be done before this one starts; repeat or comma separate")
		return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(*title) == "" {
				return nil, nil, failure(CodeUsage, "--title is required")
			}
			if strings.TrimSpace(*priority) != "" {
				if _, failed := parsePriority(*priority); failed != nil {
					return nil, nil, failed
				}
			}
			if len(dependsOn) > 0 && strings.TrimSpace(*plan) == "" {
				return nil, nil, failure(CodeUsage, "--depends-on needs --plan")
			}
			result, err := client.CreateIssue(ctx, CreateRequest{Title: *title, Description: *description, Project: *project, Priority: *priority,
				Repositories: repositories, BaseBranch: *baseBranch, Plan: *plan, DependsOn: dependsOn})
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
	link, failed := s.planLink(ctx, c, records, project, req)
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
	if link.documents != nil {
		link.IssueID = saved.ID
		if err := link.documents.LinkIssue(ctx, link.IssueLink); err != nil {
			failed := documentError(err)
			failed.Message = fmt.Sprintf("created %s but could not tie it to %s: %s; run antra documents link", saved.Key, link.key, failed.Message)
			return nil, failed
		}
	}
	s.notify(saved.ID)
	return issueResult(ctx, records, saved)
}

// planLink is the plan an issue is created from. The zero value ties the
// issue to no plan.
type planLink struct {
	documentapi.IssueLink
	documents Documents
	key       string
	revision  int64
}

// description adds the plan reference the issue's agents read, since an
// execution reaches Antra through MCP and not the CLI.
func (l planLink) description(text string) string {
	if l.documents == nil {
		return text
	}
	return strings.TrimRight(text, "\n") + fmt.Sprintf("\n\nPlan: %s, approved revision %d.", l.key, l.revision)
}

// planLink checks, before the issue exists, that a Lead names an approved
// plan of the issue's project and dependencies of that project.
func (s *Server) planLink(ctx context.Context, c *call, records Records, project int64, req CreateRequest) (planLink, *Error) {
	if strings.TrimSpace(req.Plan) == "" {
		return planLink{}, nil
	}
	if _, failed := requireLead(ctx, records, c.scope, "create issues from a plan"); failed != nil {
		return planLink{}, failed
	}
	documents, failed := s.documents()
	if failed != nil {
		return planLink{}, failed
	}
	id, err := documents.Resolve(ctx, req.Plan)
	if err != nil {
		return planLink{}, failure(CodeNotFound, fmt.Sprintf("plan %s was not found", req.Plan))
	}
	plan, err := documents.Get(ctx, id, 0)
	if err != nil {
		return planLink{}, documentError(err)
	}
	if plan.ProjectID != project {
		return planLink{}, failure(CodeNotFound, fmt.Sprintf("plan %s was not found in the issue's project", req.Plan))
	}
	if plan.ApprovedRevision == 0 {
		return planLink{}, failure(CodeConflict, fmt.Sprintf("%s has no approved revision; the Owner approves the plan before its issues are created", plan.Key))
	}
	if plan.Revision > plan.ApprovedRevision {
		return planLink{}, failure(CodeConflict, fmt.Sprintf("revision %d of %s awaits the Owner's approval; create its issues after it is approved, existing issues go on", plan.Revision, plan.Key))
	}
	link := planLink{IssueLink: documentapi.IssueLink{DocumentID: plan.ID}, documents: documents, key: plan.Key, revision: plan.ApprovedRevision}
	if len(req.DependsOn) > 0 {
		issues, err := records.Issues(ctx)
		if err != nil {
			return planLink{}, serviceError(err)
		}
		for _, ref := range req.DependsOn {
			dependency, failed := findIssue(issues, ref, c.scope)
			if failed != nil {
				return planLink{}, failed
			}
			link.DependsOn = append(link.DependsOn, dependency.ID)
		}
	}
	return link, nil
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
