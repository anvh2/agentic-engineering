package remote

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
)

var ErrUnsupported = errors.New("the remote is not a supported GitHub repository")

// These are the provider's names for the contract types api/delivery owns.
type (
	Repository        = deliveryapi.HostedRepository
	State             = deliveryapi.PullRequestState
	PullRequest       = deliveryapi.PullRequest
	Check             = deliveryapi.PullRequestCheck
	PullRequestChecks = deliveryapi.PullRequestChecks
)

const (
	Open   = deliveryapi.PullRequestOpen
	Merged = deliveryapi.PullRequestMerged
	Closed = deliveryapi.PullRequestClosed
)

var part = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)

func ParseRepository(raw string) (Repository, error) {
	raw = strings.TrimSpace(raw)
	path := ""
	switch {
	case strings.HasPrefix(raw, "git@github.com:"):
		path = strings.TrimPrefix(raw, "git@github.com:")
	case strings.Contains(raw, "://"):
		parsed, err := url.Parse(raw)
		if err != nil || parsed.Hostname() != "github.com" || (parsed.Scheme != "https" && parsed.Scheme != "ssh") {
			return Repository{}, fmt.Errorf("%w: %q", ErrUnsupported, raw)
		}
		if parsed.Scheme == "https" && parsed.User != nil {
			return Repository{}, fmt.Errorf("%w: the remote URL embeds credentials", ErrUnsupported)
		}
		path = strings.TrimPrefix(parsed.Path, "/")
	default:
		return Repository{}, fmt.Errorf("%w: %q", ErrUnsupported, raw)
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	owner, name, ok := strings.Cut(path, "/")
	if !ok || !part.MatchString(owner) || !part.MatchString(name) {
		return Repository{}, fmt.Errorf("%w: %q", ErrUnsupported, raw)
	}
	return Repository{Owner: owner, Name: name}, nil
}

// Values reported for a pull request's current head. NONE means GitHub
// reported no check at all, which is not a pass.
const (
	CIPassed  = "PASSED"
	CIFailed  = "FAILED"
	CIPending = "PENDING"
	CINone    = "NONE"

	Satisfied         = "SATISFIED"
	Pending           = "PENDING"
	ChangesRequested  = "CHANGES_REQUESTED"
	Blocked           = "BLOCKED"
	protectionUnknown = "UNKNOWN"
)

// Status is what GitHub reports for a pull request's current head.
type Status struct {
	PullRequest
	CI         string
	Approvals  string
	Protection string
	// Detail explains a merge gate that is not satisfied, without secrets.
	Detail string
}

type CreateRequest struct {
	Repository Repository
	Base       string
	Head       string
	Title      string
	Body       string
}
