package remote

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
)

var ErrUnsupported = errors.New("the remote is not a supported GitHub repository")

type Repository struct {
	Owner string
	Name  string
}

func (r Repository) String() string { return r.Owner + "/" + r.Name }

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

type State string

const (
	Open   State = "OPEN"
	Merged State = "MERGED"
	Closed State = "CLOSED"
)

type PullRequest struct {
	Number     int
	URL        string
	Head       string
	HeadBranch string
	BaseBranch string
	State      State
	Draft      bool
}

type CreateRequest struct {
	Repository Repository
	Base       string
	Head       string
	Title      string
	Body       string
}
