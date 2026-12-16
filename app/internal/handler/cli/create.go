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
}

var createCommand = command{
	name:    "create",
	summary: "Create an issue in the To Do column",
	usage:   "antra issue create --title <title> [--description <text>] [--project <id|key>] [--priority <priority>] [--json]",
	setup: func(fs *flag.FlagSet) action {
		title := fs.String("title", "", "issue title (required)")
		description := fs.String("description", "", "issue description")
		project := fs.String("project", "", "project id or key; defaults to the project of the agent's grant")
		priority := fs.String("priority", "", "priority: "+joinEnum(issuePriorities)+" (default NO_PRIORITY)")
		return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(*title) == "" {
				return nil, nil, failure(CodeUsage, "--title is required")
			}
			result, err := client.CreateIssue(ctx, CreateRequest{Title: *title, Description: *description, Project: *project, Priority: *priority})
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
