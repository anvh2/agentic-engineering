package work

import (
	"encoding/json"
	"strings"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

type Issue struct {
	ID              string                    `json:"id"`
	IssueKey        string                    `json:"issueKey"`
	Project         string                    `json:"project"`
	Title           string                    `json:"title"`
	Description     string                    `json:"description"`
	Assignee        string                    `json:"assignee"`
	Reviewer        string                    `json:"reviewer"`
	Repository      string                    `json:"repository"`
	Priority        workmodel.Priority        `json:"priority"`
	Status          workmodel.Status          `json:"status"`
	CreatedAt       string                    `json:"createdAt"`
	Revision        int64                     `json:"revision"`
	WorkspacePolicy workmodel.WorkspacePolicy `json:"workspacePolicy"`
	CommitPolicy    workmodel.CommitPolicy    `json:"commitPolicy"`
	Comments        []Comment                 `json:"comments"`
	Completions     []ManualCompletion        `json:"completions,omitempty"`
	History         []StatusChange            `json:"history,omitempty"`
}

type ManualCompletion struct {
	Reason string `json:"reason"`
	At     string `json:"at"`
}

const (
	ActorDirector = "Director"
	ActorRuntime  = "Runtime"
)

type StatusChange struct {
	From     workmodel.Status `json:"from"`
	To       workmodel.Status `json:"to"`
	Actor    string           `json:"actor"`
	At       string           `json:"at"`
	Override bool             `json:"override,omitempty"`
	Reason   string           `json:"reason,omitempty"`
}

type Comment struct {
	ID   string `json:"id"`
	Body string `json:"body"`
	At   string `json:"at"`
}

func MergeLegacyCriteria(description, criteria string) string {
	if strings.TrimSpace(criteria) == "" || strings.Contains(description, criteria) {
		return description
	}
	separator := "\n\n"
	if description == "" {
		separator = ""
	}
	return description + separator + "## Acceptance criteria\n\n" + criteria
}

func (i *Issue) UnmarshalJSON(data []byte) error {
	type plain Issue
	var legacy struct {
		*plain
		Criteria string `json:"criteria"`
	}
	legacy.plain = (*plain)(i)
	if err := json.Unmarshal(data, &legacy); err != nil {
		return err
	}
	i.Description = MergeLegacyCriteria(i.Description, legacy.Criteria)
	return nil
}
