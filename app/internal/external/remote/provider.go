// Package remote is the boundary to the hosting provider of a delivered
// repository: opening a draft pull request, reading what the provider knows
// about its exact head, and merging that head. Adapters return errors with
// context and never log them; the delivery service logs once (GO-11).
package remote

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

// ErrUnsupported means the remote URL is not a repository this build can deliver to.
var ErrUnsupported = errors.New("the remote is not a supported GitHub repository")

// Repository identifies a repository on the provider.
type Repository struct {
	Owner string
	Name  string
}

// String is the provider's owner/name form.
func (r Repository) String() string { return r.Owner + "/" + r.Name }

var part = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)

// ParseRepository reads a GitHub repository from an https, ssh or scp-style
// remote URL. Any other host is unsupported: delivery never guesses a provider.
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

// State is the lifecycle of a pull request at the provider.
type State string

const (
	// Open can still be merged.
	Open State = "OPEN"
	// Merged was merged.
	Merged State = "MERGED"
	// Closed was closed without merging.
	Closed State = "CLOSED"
)

// Evidence values reported for the exact head. NONE means the provider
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

// PullRequest is the provider's record of one pull request.
type PullRequest struct {
	Number      int
	URL         string
	Head        string // the exact head commit
	HeadBranch  string
	BaseBranch  string
	State       State
	Draft       bool
	MergeCommit string
}

// Status is what the provider reports for a pull request's exact head.
type Status struct {
	PullRequest
	CI         string
	Approvals  string
	Protection string
	// Detail explains a gate that is not satisfied, without secrets.
	Detail string
}

// CreateRequest opens a draft pull request from an already pushed branch.
type CreateRequest struct {
	Repository Repository
	Base       string
	Head       string
	Title      string
	Body       string
}
