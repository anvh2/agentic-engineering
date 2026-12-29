package delivery

import "fmt"

// The contract of reading a pull request's CI checks. A hosting provider
// returns these types; handlers depend on them and not on the provider.

// HostedRepository names a repository on the hosting provider.
type HostedRepository struct {
	Owner string
	Name  string
}

func (r HostedRepository) String() string { return r.Owner + "/" + r.Name }

// PullRequestState is the lifecycle state of a pull request.
type PullRequestState string

const (
	PullRequestOpen   PullRequestState = "OPEN"
	PullRequestMerged PullRequestState = "MERGED"
	PullRequestClosed PullRequestState = "CLOSED"
)

// PullRequest is a pull request and its current head.
type PullRequest struct {
	Number     int
	URL        string
	Head       string
	HeadBranch string
	BaseBranch string
	State      PullRequestState
	Draft      bool
}

// PullRequestCheck is one CI check of a pull request's head. Status is the
// lifecycle of the run (QUEUED, IN_PROGRESS, COMPLETED); Conclusion is its
// outcome once completed. A commit status reports its state as the conclusion.
type PullRequestCheck struct {
	Name       string
	Workflow   string
	Status     string
	Conclusion string
	URL        string
}

// PullRequestChecks is a pull request with every check of its current head.
type PullRequestChecks struct {
	PullRequest
	Checks []PullRequestCheck
}

// CheckCounts counts checks by outcome. A cancelled or abandoned run is never
// a failure, and a skipped one is never a pass.
type CheckCounts struct {
	Success, Failure, Cancelled, Skipped, Pending int
}

// CountChecks sorts each check into exactly one outcome.
func CountChecks(checks []PullRequestCheck) CheckCounts {
	var counts CheckCounts
	for _, check := range checks {
		switch {
		case check.Status != "COMPLETED":
			counts.Pending++
		case check.Conclusion == "SUCCESS":
			counts.Success++
		case check.Conclusion == "CANCELLED", check.Conclusion == "STALE":
			counts.Cancelled++
		case check.Conclusion == "SKIPPED", check.Conclusion == "NEUTRAL":
			counts.Skipped++
		case check.Conclusion == "", check.Conclusion == "PENDING", check.Conclusion == "EXPECTED":
			counts.Pending++
		default: // FAILURE, ERROR, TIMED_OUT, ACTION_REQUIRED, STARTUP_FAILURE
			counts.Failure++
		}
	}
	return counts
}

// String is the summary line of the counts, in a fixed order.
func (c CheckCounts) String() string {
	return fmt.Sprintf("%d success, %d failure, %d cancelled, %d skipped, %d pending", c.Success, c.Failure, c.Cancelled, c.Skipped, c.Pending)
}
