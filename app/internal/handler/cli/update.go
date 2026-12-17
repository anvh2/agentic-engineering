package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// UpdateRequest changes the fields it names. Version, when set, must match
// the issue's current version, so a stale edit fails with a conflict.
type UpdateRequest struct {
	Title       *string `json:"title,omitempty"`
	Description *string `json:"description,omitempty"`
	Status      *string `json:"status,omitempty"`
	Priority    *string `json:"priority,omitempty"`
	Version     int64   `json:"version,omitempty"`
}

func (r UpdateRequest) empty() bool {
	return r.Title == nil && r.Description == nil && r.Status == nil && r.Priority == nil
}

var updateCommand = command{
	name:    "update",
	summary: "Change an issue's title, description, status or priority",
	usage:   "antra issue update <id|key> [--title <title>] [--description <text>] [--status <status>] [--priority <priority>] [--version <n>] [--json]",
	args:    1,
	setup: func(fs *flag.FlagSet) action {
		var req UpdateRequest
		fs.Func("title", "new title", func(v string) error { req.Title = &v; return nil })
		fs.Func("description", "new description", func(v string) error { req.Description = &v; return nil })
		fs.Func("status", "new status: "+joinEnum(issueStatuses)+"; the runtime owns IN_PROGRESS, IN_REVIEW and DONE transitions", func(v string) error { req.Status = &v; return nil })
		fs.Func("priority", "new priority: "+joinEnum(issuePriorities), func(v string) error { req.Priority = &v; return nil })
		fs.Int64Var(&req.Version, "version", 0, "fail with a conflict unless the issue is at this version")
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			if req.empty() {
				return nil, nil, failure(CodeUsage, "name at least one of --title, --description, --status or --priority")
			}
			result, err := client.UpdateIssue(ctx, args[0], req)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) {
				fmt.Fprintf(w, "Updated %s (version %d): %s, %s\n", result.Issue.Key, result.Issue.Version, result.Issue.Status, result.Issue.Priority)
			}, nil
		}
	},
}

// UpdateIssue edits an issue through the desktop's work service.
func (c *Client) UpdateIssue(ctx context.Context, ref string, req UpdateRequest) (IssueResult, error) {
	var result IssueResult
	err := c.do(ctx, http.MethodPatch, issuePath(ref), nil, req, &result)
	return result, err
}

func (s *Server) updateIssue(ctx context.Context, c *call) (any, *Error) {
	var req UpdateRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	if req.empty() {
		return nil, failure(CodeInvalid, "the update names no field")
	}
	if req.Title != nil && strings.TrimSpace(*req.Title) == "" {
		return nil, failure(CodeInvalid, "title cannot be empty")
	}
	records, current, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return nil, failed
	}
	// Closing and reopening an issue are Director actions: an agent may not
	// move a Done issue back onto the board.
	if req.Status != nil && current.Status == models.IssueStatusDone {
		return nil, failure(CodeForbidden, "reopening a Done issue is a Director action")
	}
	edit := current.Issue
	if req.Version != 0 {
		edit.Version = req.Version
	}
	if req.Title != nil {
		edit.Title = *req.Title
	}
	if req.Description != nil {
		edit.Description = *req.Description
	}
	if req.Status != nil {
		status, failed := parseStatus(*req.Status)
		if failed != nil {
			return nil, failed
		}
		edit.Status = status
	}
	if req.Priority != nil {
		priority, failed := parsePriority(*req.Priority)
		if failed != nil {
			return nil, failed
		}
		edit.Priority = priority
	}
	return s.save(ctx, records, edit)
}
