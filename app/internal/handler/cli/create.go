package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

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
	usage:   "antra issue create --title <title> [--description <text>] [--project <id|key>] [--priority <priority>] [--repository <name|id>]... [--base-branch <branch>] [--json]",
	setup: func(fs *flag.FlagSet) action {
		title := fs.String("title", "", "issue title (required)")
		description := fs.String("description", "", "issue description")
		project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
		priority := fs.String("priority", "", "priority: "+joinEnum(issuePriorities)+" (default NO_PRIORITY)")
		var repositories names
		fs.Var(&repositories, "repository", "a linked repository the issue works in, by name or id; repeat for more (default: every linked repository)")
		baseBranch := fs.String("base-branch", "", "branch the isolated worktrees start from (default: each repository's current branch)")
		return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(*title) == "" {
				return nil, nil, failure(CodeUsage, "--title is required")
			}
			if strings.TrimSpace(*priority) != "" {
				if _, failed := parsePriority(*priority); failed != nil {
					return nil, nil, failed
				}
			}
			result, err := client.CreateIssue(ctx, CreateRequest{Title: *title, Description: *description, Project: *project, Priority: *priority,
				Repositories: repositories, BaseBranch: *baseBranch})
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
	work, failed := s.work()
	if failed != nil {
		return nil, failed
	}
	saved, err := work.Save(ctx, models.Issue{
		ProjectID:       project,
		Title:           req.Title,
		Description:     req.Description,
		Priority:        priority,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
		Scope:           scope,
	})
	if err != nil {
		return nil, serviceError(err)
	}
	s.notify(saved.ID)
	return issueResult(ctx, records, saved)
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
