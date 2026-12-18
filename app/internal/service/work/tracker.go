package work

import (
	"context"
	"errors"
	"strings"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/tracker"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type provider interface {
	Read(context.Context, string, string) (api.RemoteIssue, error)
	Publish(context.Context, api.SyncRequest, api.RemoteIssue, models.Issue) error
	Transitions(context.Context, string) ([]api.Transition, error)
}

func (s *service) SyncIssue(ctx context.Context, req api.SyncRequest) (api.RemoteIssue, error) {
	client, err := tracker.Open()
	if err != nil {
		return api.RemoteIssue{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	return s.syncIssue(ctx, client, req)
}

func (s *service) syncIssue(ctx context.Context, client provider, req api.SyncRequest) (api.RemoteIssue, error) {
	var empty api.RemoteIssue
	if req.ProjectID <= 0 {
		return empty, errors.New("select a project first")
	}
	req.Reference = strings.TrimSpace(req.Reference)
	if req.Provider == "Jira" {
		req.Reference = strings.ToUpper(req.Reference)
	}
	remote, err := client.Read(ctx, req.Provider, req.Reference)
	if err != nil {
		return empty, err
	}
	id, err := s.store.LinkedIssue(ctx, req.ProjectID, remote.Identity)
	if err != nil {
		return empty, errors.New("could not resolve the local link")
	}
	remote.IssueID = id
	if req.Action == "preview" {
		if req.IssueID != 0 && req.IssueID != id {
			return empty, errors.New("this reference no longer identifies the linked issue")
		}
		if req.Provider == "Jira" && id != 0 {
			remote.Transitions, err = client.Transitions(ctx, req.Reference)
			if err != nil {
				return empty, err
			}
		}
		return remote, nil
	}
	if remote.Revision == "" || req.Revision != remote.Revision {
		return empty, errors.New("remote issue changed, preview again")
	}
	if req.Action == "import" {
		if id != 0 {
			return remote, nil
		}
		draft := models.Issue{
			ProjectID:       req.ProjectID,
			Title:           strings.TrimSpace(remote.Title),
			Description:     remote.Description,
			Status:          models.IssueStatusTodo,
			Priority:        models.IssuePriority(remote.Priority),
			WorkspacePolicy: models.WorkspacePolicyIsolated,
			CommitPolicy:    models.CommitPolicyNoCommits,
		}
		if req.Backlog || remote.Category == "DONE" {
			draft.Status = models.IssueStatusBacklog
		}
		if err := validate(draft); err != nil {
			return empty, err
		}
		remote.IssueID, err = s.store.ImportIssue(ctx, draft, remote.Identity, remote.Reference)
		if err != nil {
			return empty, errors.New("import failed, refresh the board and preview again")
		}
		return remote, nil
	}
	if id == 0 || req.IssueID != id {
		return empty, errors.New("no matching issue in this project")
	}
	local, err := s.store.Issue(ctx, id)
	if err != nil || local.ProjectID != req.ProjectID || local.Version != req.Version {
		return empty, errors.New("local issue changed, reload and preview again")
	}
	switch req.Action {
	case "pull":
		local.Title, local.Description = remote.Title, remote.Description
		if _, err = s.Save(ctx, local.Issue); err != nil {
			return empty, err
		}
	case "reopen":
		if local.Status != models.IssueStatusDone || remote.Category != "TODO" {
			return empty, errors.New("only a reopened source can return a completed issue to To Do")
		}
		local.Status = models.IssueStatusTodo
		if _, err = s.Save(ctx, local.Issue); err != nil {
			return empty, err
		}
	case "push", "status":
		if err = client.Publish(ctx, req, remote, local.Issue); err != nil {
			return empty, err
		}
		updated, err := client.Read(ctx, req.Provider, req.Reference)
		if err != nil || updated.Identity != remote.Identity {
			return empty, errors.New("write sent but unconfirmed, refresh before retrying")
		}
		if req.Action == "push" && (local.Title != updated.Title || local.Description != updated.Description) {
			return empty, errors.New("tracker returned different text after saving, compare again")
		}
		if req.Action == "status" && (updated.Category == "DONE") != (local.Status == models.IssueStatusDone) {
			return empty, errors.New("tracker status did not converge, refresh before retrying")
		}
		updated.IssueID = id
		return updated, nil
	default:
		return empty, errors.New("invalid sync action")
	}
	return remote, nil
}
