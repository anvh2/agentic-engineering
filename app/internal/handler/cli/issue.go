package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// IssueView is the CLI representation of an issue.
type IssueView struct {
	ID          int64         `json:"id"`
	Key         string        `json:"key"`
	ProjectID   int64         `json:"project_id"`
	Title       string        `json:"title"`
	Description string        `json:"description"`
	Status      string        `json:"status"`
	Priority    string        `json:"priority"`
	Assignee    *AgentRef     `json:"assignee"`
	Reviewer    *AgentRef     `json:"reviewer"`
	Version     int64         `json:"version"`
	CreatedAt   time.Time     `json:"created_at"`
	UpdatedAt   time.Time     `json:"updated_at"`
	Comments    []CommentView `json:"comments,omitzero"`
	// Scope is set when the issue works in some of its project's
	// repositories, from a base branch or with a context manifest.
	Scope models.IssueScope `json:"scope,omitzero"`
}

// AgentRef names an agent referenced by an issue.
type AgentRef struct {
	ID       int64  `json:"id"`
	Username string `json:"username,omitempty"`
	Name     string `json:"name,omitempty"`
}

// CommentView is one issue comment. Actor is HUMAN for the Owner and
// RUNTIME for agents and the runtime.
type CommentView struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// IssueResult is the response of every command that returns one issue.
type IssueResult struct {
	Issue IssueView `json:"issue"`
}

var (
	issueStatuses   = []models.IssueStatus{models.IssueStatusBacklog, models.IssueStatusTodo, models.IssueStatusInProgress, models.IssueStatusInReview, models.IssueStatusDone}
	issuePriorities = []models.IssuePriority{models.IssuePriorityUrgent, models.IssuePriorityHigh, models.IssuePriorityMedium, models.IssuePriorityLow, models.IssuePriorityLowest, models.IssuePriorityNoPriority}
)

// enumName accepts "in-progress", "in progress" and "IN_PROGRESS" alike.
func enumName(value string) string {
	return strings.NewReplacer("-", "_", " ", "_").Replace(strings.ToUpper(strings.TrimSpace(value)))
}

func parseStatus(value string) (models.IssueStatus, *Error) {
	status := models.IssueStatus(enumName(value))
	if !slices.Contains(issueStatuses, status) {
		return "", failure(CodeInvalid, "status must be one of "+joinEnum(issueStatuses))
	}
	return status, nil
}

func parsePriority(value string) (models.IssuePriority, *Error) {
	priority := models.IssuePriority(enumName(value))
	if !slices.Contains(issuePriorities, priority) {
		return "", failure(CodeInvalid, "priority must be one of "+joinEnum(issuePriorities))
	}
	return priority, nil
}

func joinEnum[T ~string](values []T) string {
	names := make([]string, len(values))
	for i, v := range values {
		names[i] = string(v)
	}
	return strings.Join(names, ", ")
}

// allows reports whether scope may read or change issues of projectID. A
// project grant reaches only its project; an all-projects grant reaches all.
func (s Scope) allows(projectID int64) bool {
	return s.ProjectID == 0 || s.ProjectID == projectID
}

func forbidden() *Error {
	return failure(CodeForbidden, "this agent's grant does not cover that project")
}

// findIssue resolves a numeric id or a key such as AEP-12 and checks that
// the grant covers the issue's project.
func findIssue(issues []workapi.Issue, ref string, scope Scope) (workapi.Issue, *Error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return workapi.Issue{}, failure(CodeInvalid, "an issue id or key is required")
	}
	id, numeric := strconv.ParseInt(ref, 10, 64)
	for _, issue := range issues {
		if numeric == nil && issue.ID == id || numeric != nil && strings.EqualFold(issue.Key, ref) {
			if !scope.allows(issue.ProjectID) {
				return workapi.Issue{}, forbidden()
			}
			return issue, nil
		}
	}
	return workapi.Issue{}, failure(CodeNotFound, fmt.Sprintf("issue %s was not found", ref))
}

// loadIssue reads the issue named by the request path.
func (s *Server) loadIssue(ctx context.Context, c *call) (Records, workapi.Issue, *Error) {
	records, failed := s.records()
	if failed != nil {
		return nil, workapi.Issue{}, failed
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		return nil, workapi.Issue{}, serviceError(err)
	}
	issue, failed := findIssue(issues, c.request.PathValue("ref"), c.scope)
	return records, issue, failed
}

// view renders issue with the names of its agents.
func view(ctx context.Context, records Records, issue workapi.Issue, comments bool) (IssueView, *Error) {
	agents, failed := allAgents(ctx, records)
	if failed != nil {
		return IssueView{}, failed
	}
	return render(issue, agents, comments), nil
}

func allAgents(ctx context.Context, records Records) ([]teamapi.Agent, *Error) {
	var all []teamapi.Agent
	for _, status := range []models.AgentStatus{models.AgentStatusActive, models.AgentStatusInactive} {
		agents, err := records.Agents(ctx, status)
		if err != nil {
			return nil, serviceError(err)
		}
		all = append(all, agents...)
	}
	return all, nil
}

func render(issue workapi.Issue, agents []teamapi.Agent, comments bool) IssueView {
	out := IssueView{
		ID:          issue.ID,
		Key:         issue.Key,
		ProjectID:   issue.ProjectID,
		Title:       issue.Title,
		Description: issue.Description,
		Status:      string(issue.Status),
		Priority:    string(issue.Priority),
		Version:     issue.Version,
		CreatedAt:   issue.CreatedAt,
		UpdatedAt:   issue.UpdatedAt,
		Assignee:    agentRef(issue.AssigneeID, agents),
		Reviewer:    agentRef(issue.ReviewerID, agents),
		Scope:       issue.Scope,
	}
	if !comments {
		out.Scope.Context = nil // a list of issues would repeat every manifest
		return out
	}
	out.Comments = make([]CommentView, 0, len(issue.Comments))
	for _, comment := range issue.Comments {
		out.Comments = append(out.Comments, commentView(comment))
	}
	return out
}

func commentView(comment models.IssueComment) CommentView {
	return CommentView{ID: comment.ID, Actor: string(comment.Actor), Body: comment.Content, CreatedAt: comment.CreatedAt}
}

func agentRef(id *int64, agents []teamapi.Agent) *AgentRef {
	if id == nil {
		return nil
	}
	for _, agent := range agents {
		if agent.ID == *id {
			return &AgentRef{ID: agent.ID, Username: agent.Username, Name: agent.Name}
		}
	}
	return &AgentRef{ID: *id}
}

// decode reads one JSON object and rejects unknown fields.
func decode(r *http.Request, into any) *Error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(into); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return failure(CodeInvalid, "the request is too large")
		}
		return failure(CodeInvalid, "the request body is not valid JSON")
	}
	return nil
}
