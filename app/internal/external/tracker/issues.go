package tracker

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func (c *Client) Read(ctx context.Context, provider, ref string) (api.RemoteIssue, error) {
	var remote api.RemoteIssue
	base, err := c.endpoint(provider, ref)
	if err != nil {
		return remote, err
	}
	url := base
	if provider == "Jira" {
		url += "?fields=summary,description,status,priority,updated"
	}
	data, err := c.send(ctx, http.MethodGet, url, nil)
	if err != nil {
		return remote, err
	}
	if provider == "GitHub" {
		remote, err = githubIssue(data, ref)
	} else {
		remote, err = jiraIssue(data, c.config.JiraSite)
	}
	if err != nil {
		return remote, err
	}
	if strings.TrimSpace(remote.Title) == "" || len(remote.Title)+len(remote.Description) > api.MaxIssueTextBytes {
		return remote, errors.New("empty title or issue exceeds the 128 KiB text limit")
	}
	remote.Revision = fmt.Sprintf("%x", sha256.Sum256(data))
	return remote, nil
}

func githubIssue(data []byte, ref string) (api.RemoteIssue, error) {
	var issue struct {
		ID          int64
		Title       string
		Body        string
		State       string
		PullRequest json.RawMessage `json:"pull_request"`
	}
	if json.Unmarshal(data, &issue) != nil || issue.ID <= 0 || (issue.State != "open" && issue.State != "closed") {
		return api.RemoteIssue{}, errors.New("invalid GitHub issue")
	}
	if len(issue.PullRequest) > 0 {
		return api.RemoteIssue{}, errors.New("this number belongs to a pull request")
	}
	category := "TODO"
	if issue.State == "closed" {
		category = "DONE"
	}
	return api.RemoteIssue{
		Identity:    fmt.Sprintf("github:%d", issue.ID),
		Reference:   ref,
		Title:       issue.Title,
		Description: issue.Body,
		Status:      issue.State,
		Category:    category,
		Priority:    "NO_PRIORITY",
	}, nil
}

func (c *Client) Publish(ctx context.Context, req api.SyncRequest, remote api.RemoteIssue, local models.Issue) error {
	base, err := c.endpoint(req.Provider, req.Reference)
	if err != nil {
		return err
	}
	if req.Action == "push" {
		fields := map[string]any{}
		if remote.Title != local.Title {
			fields["title"] = local.Title
		}
		if remote.Description != local.Description {
			fields["body"] = local.Description
		}
		if len(fields) == 0 {
			return nil
		}
		if req.Provider == "Jira" {
			if _, renamed := fields["title"]; renamed {
				delete(fields, "title")
				fields["summary"] = local.Title
			}
			if _, edited := fields["body"]; edited {
				if remote.RichText {
					return errors.New("Jira formatting is protected, edit the rich description in Jira")
				}
				delete(fields, "body")
				fields["description"] = document(local.Description)
			}
			_, err = c.send(ctx, http.MethodPut, base, map[string]any{"fields": fields})
		} else {
			_, err = c.send(ctx, http.MethodPatch, base, fields)
		}
		return err
	}
	if req.Action != "status" {
		return errors.New("unknown publish operation")
	}
	if req.Provider == "GitHub" {
		state := "open"
		if local.Status == models.IssueStatusDone {
			state = "closed"
		}
		if remote.Status == state {
			return nil
		}
		_, err = c.send(ctx, http.MethodPatch, base, map[string]string{"state": state})
		return err
	}
	transitions, err := c.Transitions(ctx, req.Reference)
	if err != nil {
		return err
	}
	for _, transition := range transitions {
		if transition.ID != "" && transition.ID == req.Transition && matches(local.Status, transition.Category) {
			body := map[string]any{"transition": map[string]string{"id": transition.ID}}
			_, err = c.send(ctx, http.MethodPost, base+"/transitions", body)
			return err
		}
	}
	return errors.New("transition unavailable or incompatible with local status, refresh the preview")
}

func matches(local models.IssueStatus, category string) bool {
	switch local {
	case models.IssueStatusBacklog, models.IssueStatusTodo:
		return category == "TODO"
	case models.IssueStatusInProgress, models.IssueStatusInReview:
		return category == "IN_PROGRESS"
	case models.IssueStatusDone:
		return category == "DONE"
	}
	return false
}
