package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
)

// ProjectView is the CLI representation of a project.
type ProjectView struct {
	ID           int64            `json:"id"`
	Key          string           `json:"key"`
	Name         string           `json:"name"`
	Description  string           `json:"description"`
	Repositories []RepositoryView `json:"repositories"`
}

// RepositoryView is a repository linked to a project.
type RepositoryView struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	LocalPath string `json:"local_path"`
}

// ProjectListResult is the response of project list.
type ProjectListResult struct {
	Projects []ProjectView `json:"projects"`
}

// ProjectResult is the response of project get.
type ProjectResult struct {
	Project ProjectView `json:"project"`
}

var projectCommands = []command{
	{
		name:    "list",
		summary: "List the projects the agent's grant covers",
		usage:   "antra project list [--json]",
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
				result, err := client.ListProjects(ctx)
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printProjects(w, result.Projects) }, nil
			}
		},
	},
	{
		name:    "get",
		summary: "Show one project with its repositories",
		usage:   "antra project get <id|key> [--json]",
		args:    1,
		setup: func(*flag.FlagSet) action {
			return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
				result, err := client.GetProject(ctx, args[0])
				if err != nil {
					return nil, nil, err
				}
				return result, func(w io.Writer) { printProject(w, result.Project) }, nil
			}
		},
	},
}

// ListProjects lists the projects the grant covers.
func (c *Client) ListProjects(ctx context.Context) (ProjectListResult, error) {
	var result ProjectListResult
	err := c.do(ctx, http.MethodGet, "/v1/projects", nil, nil, &result)
	return result, err
}

// GetProject reads one project by numeric id or key.
func (c *Client) GetProject(ctx context.Context, ref string) (ProjectResult, error) {
	var result ProjectResult
	err := c.do(ctx, http.MethodGet, "/v1/projects/"+url.PathEscape(strings.TrimSpace(ref)), nil, nil, &result)
	return result, err
}

func (s *Server) listProjects(ctx context.Context, c *call) (any, *Error) {
	projects, failed := s.projects(ctx)
	if failed != nil {
		return nil, failed
	}
	result := ProjectListResult{Projects: []ProjectView{}}
	for _, project := range projects {
		if c.scope.allows(project.ID) {
			result.Projects = append(result.Projects, projectView(project))
		}
	}
	return result, nil
}

func (s *Server) getProject(ctx context.Context, c *call) (any, *Error) {
	projects, failed := s.projects(ctx)
	if failed != nil {
		return nil, failed
	}
	ref := strings.TrimSpace(c.request.PathValue("ref"))
	id, numeric := strconv.ParseInt(ref, 10, 64)
	for _, project := range projects {
		if numeric == nil && project.ID == id || numeric != nil && strings.EqualFold(project.Key, ref) {
			if !c.scope.allows(project.ID) {
				return nil, forbidden()
			}
			return ProjectResult{Project: projectView(project)}, nil
		}
	}
	return nil, failure(CodeNotFound, fmt.Sprintf("project %s was not found", ref))
}

func (s *Server) projects(ctx context.Context) ([]projectapi.Project, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	projects, err := records.Projects(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	return projects, nil
}

func projectView(project projectapi.Project) ProjectView {
	out := ProjectView{ID: project.ID, Key: project.Key, Name: project.Name, Description: project.Description, Repositories: []RepositoryView{}}
	for _, repository := range project.Repositories {
		out.Repositories = append(out.Repositories, RepositoryView{ID: repository.ID, Name: repository.Name, LocalPath: repository.LocalPath})
	}
	return out
}

func printProjects(w io.Writer, projects []ProjectView) {
	if len(projects) == 0 {
		fmt.Fprintln(w, "No projects.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "ID\tKEY\tNAME\tREPOSITORIES")
	for _, project := range projects {
		fmt.Fprintf(table, "%d\t%s\t%s\t%d\n", project.ID, project.Key, oneLine(project.Name), len(project.Repositories))
	}
	_ = table.Flush()
}

func printProject(w io.Writer, project ProjectView) {
	fmt.Fprintf(w, "%s  %s (id %d)\n", project.Key, project.Name, project.ID)
	if project.Description != "" {
		fmt.Fprintf(w, "\n%s\n", project.Description)
	}
	for _, repository := range project.Repositories {
		fmt.Fprintf(w, "  repository %s: %s\n", repository.Name, repository.LocalPath)
	}
}
