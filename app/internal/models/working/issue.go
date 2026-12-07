package working

import "slices"

type Status string

const (
	Backlog    Status = "BACKLOG"
	Todo       Status = "TODO"
	InProgress Status = "IN_PROGRESS"
	InReview   Status = "IN_REVIEW"
	Done       Status = "DONE"
)

type Priority string

const (
	Urgent     Priority = "URGENT"
	High       Priority = "HIGH"
	Medium     Priority = "MEDIUM"
	Low        Priority = "LOW"
	Lowest     Priority = "LOWEST"
	NoPriority Priority = "NO_PRIORITY"
)

func (p Priority) Valid() bool {
	return slices.Contains([]Priority{Urgent, High, Medium, Low, Lowest, NoPriority}, p)
}

var transitions = map[Status][]Status{
	Backlog:    {Todo},
	Todo:       {Backlog, InProgress},
	InProgress: {Todo, InReview},
	InReview:   {InProgress, Done},
	Done:       {Todo},
}

func (s Status) Valid() bool {
	_, ok := transitions[s]
	return ok
}

func (s Status) Allows(next Status) bool {
	return s == next || slices.Contains(transitions[s], next)
}

type WorkspacePolicy string
type CommitPolicy string

const (
	Isolated     WorkspacePolicy = "ISOLATED"
	Current      WorkspacePolicy = "CURRENT"
	NoCommits    CommitPolicy    = "NO_COMMITS"
	AllowCommits CommitPolicy    = "ALLOW_COMMITS"
)

func (p WorkspacePolicy) Allows(commitPolicy CommitPolicy) bool {
	return p == Isolated && (commitPolicy == NoCommits || commitPolicy == AllowCommits) ||
		p == Current && commitPolicy == NoCommits
}

// Issue is the Working board record and its optimistic version.
type Issue struct {
	ID              string          `json:"id"`
	IssueKey        string          `json:"issueKey"`
	Project         string          `json:"project"`
	Title           string          `json:"title"`
	Description     string          `json:"description"`
	Criteria        string          `json:"criteria"`
	Assignee        string          `json:"assignee"`
	Reviewer        string          `json:"reviewer"`
	Repository      string          `json:"repository"`
	Priority        Priority        `json:"priority"`
	Status          Status          `json:"status"`
	CreatedAt       string          `json:"createdAt"`
	Revision        int64           `json:"revision"`
	WorkspacePolicy WorkspacePolicy `json:"workspacePolicy"`
	CommitPolicy    CommitPolicy    `json:"commitPolicy"`
	Comments        []Comment       `json:"comments"`
	// Completions is read from the activity history and never written with the record.
	Completions []ManualCompletion `json:"completions,omitempty"`
}

// ManualCompletion is the Director moving a failed issue to Done without an
// accepted execution. It records the decision, not a successful result.
type ManualCompletion struct {
	Reason string `json:"reason"`
	At     string `json:"at"`
}

type Comment struct {
	ID   string `json:"id"`
	Body string `json:"body"`
	At   string `json:"at"`
}
