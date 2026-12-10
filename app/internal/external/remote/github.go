package remote

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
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

func checkHead(sha string) error {
	if _, err := hex.DecodeString(sha); err != nil || (len(sha) != 40 && len(sha) != 64) {
		return errors.New("the pull request head must be a full commit ID")
	}
	return nil
}

const pullRequestFields = "number,url,headRefOid,headRefName,baseRefName,state,isDraft,mergeCommit"

type pullRequestJSON struct {
	Number      int    `json:"number"`
	URL         string `json:"url"`
	HeadRefOid  string `json:"headRefOid"`
	HeadRefName string `json:"headRefName"`
	BaseRefName string `json:"baseRefName"`
	State       string `json:"state"`
	IsDraft     bool   `json:"isDraft"`
	MergeCommit *struct {
		Oid string `json:"oid"`
	} `json:"mergeCommit"`
}

func (p pullRequestJSON) record() PullRequest {
	record := PullRequest{
		Number:     p.Number,
		URL:        p.URL,
		Head:       p.HeadRefOid,
		HeadBranch: p.HeadRefName,
		BaseBranch: p.BaseRefName,
		State:      State(strings.ToUpper(p.State)),
		Draft:      p.IsDraft,
	}
	if p.MergeCommit != nil {
		record.MergeCommit = p.MergeCommit.Oid
	}
	return record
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

type statusJSON struct {
	pullRequestJSON
	ReviewDecision   string `json:"reviewDecision"`
	MergeStateStatus string `json:"mergeStateStatus"`
	Mergeable        string `json:"mergeable"`
	Checks           []struct {
		Typename   string `json:"__typename"`
		Status     string `json:"status"`
		Conclusion string `json:"conclusion"`
		State      string `json:"state"`
	} `json:"statusCheckRollup"`
}

// Status reads CI, approvals and branch protection for the pull request's
// current head. The checks reported by the provider belong to that head.
func (g *GitHub) Status(ctx context.Context, repository Repository, number int) (Status, error) {
	output, err := g.run(ctx, "pr", "view", strconv.Itoa(number), "--repo", repository.String(),
		"--json", pullRequestFields+",reviewDecision,mergeStateStatus,mergeable,statusCheckRollup")
	if err != nil {
		return Status{}, err
	}
	var raw statusJSON
	if err := json.Unmarshal(output, &raw); err != nil {
		return Status{}, fmt.Errorf("decode the pull request status: %w", err)
	}
	return mapStatus(raw), nil
}

func mapStatus(raw statusJSON) Status {
	status := Status{PullRequest: raw.record(), CI: CINone}
	var failed, pending int
	for _, check := range raw.Checks {
		switch conclusion := strings.ToUpper(check.Conclusion + check.State); {
		case strings.ToUpper(check.Status) != "" && strings.ToUpper(check.Status) != "COMPLETED":
			pending++
		case conclusion == "SUCCESS", conclusion == "NEUTRAL", conclusion == "SKIPPED":
		case conclusion == "PENDING", conclusion == "EXPECTED", conclusion == "STALE", conclusion == "":
			pending++
		default: // FAILURE, ERROR, CANCELLED, TIMED_OUT, ACTION_REQUIRED, STARTUP_FAILURE
			failed++
		}
	}
	switch {
	case failed > 0:
		status.CI = CIFailed
	case pending > 0:
		status.CI = CIPending
	case len(raw.Checks) > 0:
		status.CI = CIPassed
	}
	switch strings.ToUpper(raw.ReviewDecision) {
	case "", "APPROVED":
		status.Approvals = Satisfied
	case "CHANGES_REQUESTED":
		status.Approvals = ChangesRequested
	default:
		status.Approvals = Pending
	}
	switch merge := strings.ToUpper(raw.MergeStateStatus); {
	case merge == "CLEAN", merge == "HAS_HOOKS", merge == "UNSTABLE":
		status.Protection = Satisfied
	case merge == "DRAFT" && strings.ToUpper(raw.Mergeable) == "MERGEABLE":
		// Only the draft flag blocks it, and the merge flow clears that flag.
		status.Protection = Satisfied
	case merge == "BLOCKED", merge == "BEHIND", merge == "DIRTY", strings.ToUpper(raw.Mergeable) == "CONFLICTING":
		status.Protection = Blocked
		status.Detail = "Branch protection or the base branch blocks the merge (" + strings.ToLower(raw.MergeStateStatus) + ")."
	default:
		status.Protection = protectionUnknown
	}
	return status
}

// MarkReady takes a draft pull request out of draft.
func (g *GitHub) MarkReady(ctx context.Context, repository Repository, number int) error {
	_, err := g.run(ctx, "pr", "ready", strconv.Itoa(number), "--repo", repository.String())
	return err
}

// Merge merges the pull request only if its head still is expectedHead, and
// returns the pull request as it was merged. The provider enforces the head
// match, so a push after review can never be merged by mistake. It cannot
// enforce the target branch, so the caller must check the returned one.
func (g *GitHub) Merge(ctx context.Context, repository Repository, number int, expectedHead string) (PullRequest, error) {
	if err := checkHead(expectedHead); err != nil {
		return PullRequest{}, err
	}
	if _, err := g.run(ctx, "pr", "merge", strconv.Itoa(number), "--repo", repository.String(), "--merge", "--match-head-commit", expectedHead); err != nil {
		return PullRequest{}, err
	}
	status, err := g.Status(ctx, repository, number)
	if err != nil {
		return PullRequest{}, err
	}
	if status.State != Merged {
		return PullRequest{}, errors.New("the provider did not report the pull request as merged")
	}
	return status.PullRequest, nil
}
