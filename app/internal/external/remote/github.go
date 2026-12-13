package remote

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

const (
	// DefaultTimeout bounds one provider call (GO-15).
	DefaultTimeout = time.Minute
	maxOutputBytes = 4 << 20
	maxStderrBytes = 4 << 10
)

// Runner runs the GitHub command-line client with fixed arguments and no shell.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// GitHub drives the user's own `gh` login. It never reads or stores a token:
// authorization stays with the tool the Director already signed in to.
type GitHub struct {
	run Runner
}

// NewGitHub returns an adapter that runs `gh` with the given per-call timeout.
// A zero timeout selects DefaultTimeout.
func NewGitHub(timeout time.Duration) *GitHub {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &GitHub{run: ghRunner(timeout)}
}

// NewGitHubWithRunner uses a caller-supplied runner, for tests.
func NewGitHubWithRunner(run Runner) *GitHub { return &GitHub{run: run} }

func ghRunner(timeout time.Duration) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, "gh", args...)
		cmd.Env = agent.CleanEnv(map[string]string{"GH_PROMPT_DISABLED": "1", "NO_COLOR": "1", "GH_NO_UPDATE_NOTIFIER": "1"})
		stdout, stderr := &limited{limit: maxOutputBytes}, &limited{limit: maxStderrBytes}
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("gh %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
		}
		return stdout.Bytes(), nil
	}
}

// limited keeps the first limit bytes and drops the rest without failing.
type limited struct {
	bytes.Buffer
	limit int
}

func (b *limited) Write(p []byte) (int, error) {
	if room := b.limit - b.Len(); room > 0 {
		_, _ = b.Buffer.Write(p[:min(room, len(p))])
	}
	return len(p), nil
}

var branchName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]{0,119}$`)

func checkBranch(name string) error {
	if !branchName.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("unsafe branch name %q", name)
	}
	return nil
}

const pullRequestFields = "number,url,headRefOid,headRefName,baseRefName,state,isDraft"

type pullRequestJSON struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	HeadRefOid  string `json:"headRefOid"`
	HeadRefName string `json:"headRefName"`
	BaseRefName string `json:"baseRefName"`
	State       string `json:"state"`
	IsDraft     bool   `json:"isDraft"`
}

func (p pullRequestJSON) record() PullRequest {
	return PullRequest{
		Number:     p.Number,
		URL:        p.URL,
		Head:       p.HeadRefOid,
		HeadBranch: p.HeadRefName,
		BaseBranch: p.BaseRefName,
		State:      State(strings.ToUpper(p.State)),
		Draft:      p.IsDraft,
	}
}

// FindPullRequest returns the newest pull request opened from head, preferring
// an open one. It makes pull request creation safe to repeat.
func (g *GitHub) FindPullRequest(ctx context.Context, repository Repository, head string) (PullRequest, bool, error) {
	if err := checkBranch(head); err != nil {
		return PullRequest{}, false, err
	}
	output, err := g.run(ctx, "pr", "list", "--repo", repository.String(), "--head", head, "--state", "all", "--limit", "20", "--json", pullRequestFields)
	if err != nil {
		return PullRequest{}, false, err
	}
	var found []pullRequestJSON
	if err := json.Unmarshal(output, &found); err != nil {
		return PullRequest{}, false, fmt.Errorf("decode the pull request list: %w", err)
	}
	var best *PullRequest
	for _, candidate := range found {
		record := candidate.record()
		if record.HeadBranch != head {
			continue
		}
		if best == nil || (record.State == Open && best.State != Open) || (record.State == best.State && record.Number > best.Number) {
			best = &record
		}
	}
	if best == nil {
		return PullRequest{}, false, nil
	}
	return *best, true, nil
}

// CreateDraft opens a draft pull request and returns its record.
func (g *GitHub) CreateDraft(ctx context.Context, request CreateRequest) (PullRequest, error) {
	for _, branch := range []string{request.Base, request.Head} {
		if err := checkBranch(branch); err != nil {
			return PullRequest{}, err
		}
	}
	if strings.TrimSpace(request.Title) == "" {
		return PullRequest{}, errors.New("a pull request needs a title")
	}
	_, err := g.run(ctx, "pr", "create", "--repo", request.Repository.String(), "--draft",
		"--base", request.Base, "--head", request.Head, "--title="+request.Title, "--body="+request.Body)
	if err != nil {
		return PullRequest{}, err
	}
	record, found, err := g.FindPullRequest(ctx, request.Repository, request.Head)
	if err != nil {
		return PullRequest{}, err
	}
	if !found {
		return PullRequest{}, errors.New("the provider did not list the pull request it created")
	}
	return record, nil
}
