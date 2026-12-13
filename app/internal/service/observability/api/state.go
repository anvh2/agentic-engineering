package observability

type IssueState struct {
	Key, Title, Phase  string
	Active             bool
	AwaitingReview     bool
	Attempt            int
	Assignee, Reviewer string
	Repositories       int
}
