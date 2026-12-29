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

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// ListRequest filters issues. Zero values do not filter.
type ListRequest struct {
	ProjectID int64
	Statuses  []string
}

// ListResult is the response of issue list.
type ListResult struct {
	Issues []IssueView `json:"issues"`
}

var listCommand = command{
	name:    "list",
	summary: "List issues, optionally filtered by project and status",
	usage:   "antra issue list [--project <id>] [--status <status>[,<status>]] [--json]",
	setup: func(fs *flag.FlagSet) action {
		project := fs.Int64("project", 0, "only issues of this project id")
		status := fs.String("status", "", "only issues in these statuses, comma separated: "+joinEnum(issueStatuses))
		return func(ctx context.Context, client *Client, _ []string) (any, func(io.Writer), error) {
			req := ListRequest{ProjectID: *project}
			for _, s := range strings.Split(*status, ",") {
				if s = strings.TrimSpace(s); s != "" {
					if _, failed := parseStatus(s); failed != nil {
						return nil, nil, failed
					}
					req.Statuses = append(req.Statuses, s)
				}
			}
			result, err := client.ListIssues(ctx, req)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { printIssues(w, result.Issues) }, nil
		}
	},
}

// ListIssues lists the issues the grant may read.
func (c *Client) ListIssues(ctx context.Context, req ListRequest) (ListResult, error) {
	query := url.Values{}
	if req.ProjectID != 0 {
		query.Set("project", strconv.FormatInt(req.ProjectID, 10))
	}
	for _, status := range req.Statuses {
		query.Add("status", status)
	}
	var result ListResult
	err := c.do(ctx, http.MethodGet, "/v1/issues", query, nil, &result)
	return result, err
}

func (s *Server) listIssues(ctx context.Context, c *call) (any, *Error) {
	query := c.request.URL.Query()
	var project int64
	if raw := query.Get("project"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return nil, failure(CodeInvalid, "project must be a positive project id")
		}
		project = id
	}
	if project != 0 && !c.scope.allows(project) {
		return nil, forbidden()
	}
	if project == 0 {
		project = c.scope.ProjectID
	}
	wanted := map[models.IssueStatus]bool{}
	for _, raw := range query["status"] {
		status, failed := parseStatus(raw)
		if failed != nil {
			return nil, failed
		}
		wanted[status] = true
	}
	records, failed := s.records()
	if failed != nil {
		return nil, failed
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, serviceError(err)
	}
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return nil, failed
	}
	result := ListResult{Issues: []IssueView{}}
	for _, issue := range issues {
		if project != 0 && issue.ProjectID != project || len(wanted) > 0 && !wanted[issue.Status] {
			continue
		}
		result.Issues = append(result.Issues, render(issue, agents, false))
	}
	return result, nil
}

func printIssues(w io.Writer, issues []IssueView) {
	if len(issues) == 0 {
		fmt.Fprintln(w, "No issues.")
		return
	}
	table := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	fmt.Fprintln(table, "KEY\tSTATUS\tPRIORITY\tASSIGNEE\tTITLE")
	for _, issue := range issues {
		fmt.Fprintf(table, "%s\t%s\t%s\t%s\t%s\n", issue.Key, issue.Status, issue.Priority, agentLabel(issue.Assignee), oneLine(issue.Title))
	}
	_ = table.Flush()
}

func agentLabel(agent *AgentRef) string {
	switch {
	case agent == nil:
		return "-"
	case agent.Username != "":
		return agent.Username
	default:
		return "#" + strconv.FormatInt(agent.ID, 10)
	}
}

func oneLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
