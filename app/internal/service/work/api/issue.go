package work

import (
	"encoding/json"
	"strings"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// Issue is the Working board record and its optimistic version.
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
	// Completions and History are read from the activity history and never
	// written with the record.
	Completions []ManualCompletion `json:"completions,omitempty"`
	History     []StatusChange     `json:"history,omitempty"`
}

// ManualCompletion is the Director moving an issue to Done by override. It
// records the decision, not a successful result.
type ManualCompletion struct {
	Reason string `json:"reason"`
	At     string `json:"at"`
}

// Activity actors. Records written before actors were distinguished name the
// Director for every status change.
const (
	ActorDirector = "Director"
	ActorRuntime  = "Runtime"
)

// StatusChange is one entry of an issue's status history. Override marks the
// Director's manual move to Done; Reason is the one given with it, if any.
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

// MergeLegacyCriteria preserves old requirements verbatim in the description.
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

// UnmarshalJSON accepts old desktop exports without exposing a criteria field.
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
