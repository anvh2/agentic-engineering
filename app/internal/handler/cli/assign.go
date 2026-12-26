package cli

import (
	"context"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// AssignRequest names the new assignee and reviewer by agent id, username or
// name; "none" removes one, and an empty value leaves it unchanged. An issue
// starts only with an assignee and a different reviewer.
type AssignRequest struct {
	Assignee string `json:"assignee"`
	Reviewer string `json:"reviewer,omitempty"`
	Version  int64  `json:"version,omitempty"`
}

const unassigned = "none"

var assignCommand = command{
	name:    "assign",
	summary: "Assign an issue's assignee and reviewer; starting work stays a separate step",
	usage:   "antra issue assign <id|key> [--assignee <agent id|username|name|none>] [--reviewer <agent id|username|name|none>] [--version <n>] [--json]",
	args:    1,
	setup: func(fs *flag.FlagSet) action {
		var req AssignRequest
		fs.StringVar(&req.Assignee, "assignee", "", "agent id, username or name; \"none\" removes the assignee")
		fs.StringVar(&req.Reviewer, "reviewer", "", "agent id, username or name of a different agent; \"none\" removes the reviewer")
		fs.Int64Var(&req.Version, "version", 0, "fail with a conflict unless the issue is at this version")
		return func(ctx context.Context, client *Client, args []string) (any, func(io.Writer), error) {
			if strings.TrimSpace(req.Assignee) == "" && strings.TrimSpace(req.Reviewer) == "" {
				return nil, nil, failure(CodeUsage, "--assignee or --reviewer is required")
			}
			result, err := client.AssignIssue(ctx, args[0], req)
			if err != nil {
				return nil, nil, err
			}
			return result, func(w io.Writer) {
				fmt.Fprintf(w, "Assigned %s to %s, reviewer %s\n", result.Issue.Key, agentLabel(result.Issue.Assignee), agentLabel(result.Issue.Reviewer))
			}, nil
		}
	},
}

// AssignIssue changes an issue's assignee or reviewer through the desktop's
// work service.
func (c *Client) AssignIssue(ctx context.Context, ref string, req AssignRequest) (IssueResult, error) {
	var result IssueResult
	err := c.do(ctx, http.MethodPut, issuePath(ref)+"/assignee", nil, req, &result)
	return result, err
}

func (s *Server) assignIssue(ctx context.Context, c *call) (any, *Error) {
	var req AssignRequest
	if failed := decode(c.request, &req); failed != nil {
		return nil, failed
	}
	if strings.TrimSpace(req.Assignee) == "" && strings.TrimSpace(req.Reviewer) == "" {
		return nil, failure(CodeInvalid, "assignee or reviewer is required")
	}
	records, current, failed := s.loadIssue(ctx, c)
	if failed != nil {
		return nil, failed
	}
	edit := current.Issue
	if req.Version != 0 {
		edit.Version = req.Version
	}
	agents, err := records.Agents(ctx, models.AgentStatusActive)
	if err != nil {
		return nil, serviceError(err)
	}
	for _, change := range []struct {
		ref    string
		target **int64
	}{{req.Assignee, &edit.AssigneeID}, {req.Reviewer, &edit.ReviewerID}} {
		ref := strings.TrimSpace(change.ref)
		switch {
		case ref == "":
		case strings.EqualFold(ref, unassigned):
			*change.target = nil
		default:
			id, failed := matchAgent(agents, ref)
			if failed != nil {
				return nil, failed
			}
			*change.target = &id
		}
	}
	return s.save(ctx, records, edit)
}

// matchAgent finds exactly one active agent by id, username or name.
func matchAgent(agents []teamapi.Agent, ref string) (int64, *Error) {
	ref = strings.TrimPrefix(strings.TrimSpace(ref), "@")
	if id, err := strconv.ParseInt(ref, 10, 64); err == nil {
		for _, agent := range agents {
			if agent.ID == id {
				return id, nil
			}
		}
		return 0, failure(CodeNotFound, fmt.Sprintf("no active agent has id %d", id))
	}
	for _, agent := range agents {
		if strings.EqualFold(agent.Username, ref) {
			return agent.ID, nil
		}
	}
	var found []int64
	for _, agent := range agents {
		if strings.EqualFold(agent.Name, ref) {
			found = append(found, agent.ID)
		}
	}
	switch len(found) {
	case 0:
		return 0, failure(CodeNotFound, fmt.Sprintf("no active agent is named %q", ref))
	case 1:
		return found[0], nil
	}
	return 0, failure(CodeInvalid, fmt.Sprintf("%d active agents are named %q; use the agent id or username", len(found), ref))
}

// save writes edit through the work service, notifies the desktop and
// returns the saved issue.
func (s *Server) save(ctx context.Context, records Records, edit models.Issue) (any, *Error) {
	work, failed := s.work()
	if failed != nil {
		return nil, failed
	}
	saved, err := work.Save(ctx, edit)
	if err != nil {
		return nil, serviceError(err)
	}
	s.notify(saved.ID)
	return issueResult(ctx, records, saved)
}

func issueResult(ctx context.Context, records Records, issue workapi.Issue) (any, *Error) {
	out, failed := view(ctx, records, issue, true)
	if failed != nil {
		return nil, failed
	}
	return IssueResult{Issue: out}, nil
}
