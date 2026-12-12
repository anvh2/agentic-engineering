package observability

// IssueState is the live lifecycle state of an issue's execution, which a stored
// trace is read against. SQLite's lifecycle stays authoritative over telemetry.
// The zero value means the issue has no execution.
type IssueState struct {
	Key, Title, Phase string
	Active            bool // a worker is running the execution now
	AwaitingReview    bool // the execution waits for the Director
	Attempt           int
	// Assignee and Reviewer are the harnesses of the two participants.
	Assignee, Reviewer string
	Repositories       int
}
