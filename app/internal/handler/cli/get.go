package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

var getCommand = command{
	name:    "get",
	summary: "Show one issue with its comments",
	usage:   "antra issue get <id|key> [--json]",
	args:    1,
	setup: func(*flag.FlagSet) action {
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			result, err := client.GetIssue(ctx, args[0])
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) { printIssue(w, result.Issue) }, nil
		}
	},
}

// GetIssue reads one issue by numeric id or key.
func (c *Client) GetIssue(ctx context.Context, ref string) (IssueResult, error) {
	var result IssueResult
	err := c.do(ctx, http.MethodGet, issuePath(ref), nil, nil, &result)
	return result, err
}

func (s *Server) getIssue(ctx context.Context, c *call) (any, *Error) {
	records, issue, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return nil, failed
	}
	out, failed := view(ctx, records, issue, true)
	if failed != nil {
		return nil, failed
	}
	return IssueResult{Issue: out}, nil
}

func issuePath(ref string) string {
	return "/v1/issues/" + url.PathEscape(strings.TrimSpace(ref))
}

func printIssue(w io.Writer, issue IssueView) {
	fmt.Fprintf(w, "%s  %s\n", issue.Key, issue.Title)
	fmt.Fprintf(w, "  id:        %d\n", issue.ID)
	fmt.Fprintf(w, "  project:   %d\n", issue.ProjectID)
	fmt.Fprintf(w, "  status:    %s\n", issue.Status)
	fmt.Fprintf(w, "  priority:  %s\n", issue.Priority)
	fmt.Fprintf(w, "  assignee:  %s\n", agentLabel(issue.Assignee))
	fmt.Fprintf(w, "  reviewer:  %s\n", agentLabel(issue.Reviewer))
	fmt.Fprintf(w, "  version:   %d\n", issue.Version)
	if issue.Description != "" {
		fmt.Fprintf(w, "\n%s\n", issue.Description)
	}
	printManifest(w, issue.Scope.Context)
	if len(issue.Comments) > 0 {
		fmt.Fprintf(w, "\nComments:\n")
		for _, comment := range issue.Comments {
			fmt.Fprintf(w, "  [%s %s] %s\n", comment.CreatedAt.Format("2006-01-02 15:04"), actorLabel(comment.Actor), comment.Body)
		}
	}
}

func actorLabel(actor string) string {
	if actor == "HUMAN" {
		return "Director"
	}
	return "Agent/Runtime"
}
