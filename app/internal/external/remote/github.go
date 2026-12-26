package remote

import (
	"bytes"
	"cmp"
	"context"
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
	DefaultTimeout = time.Minute
	maxOutputBytes = 4 << 20
	maxStderrBytes = 4 << 10
)

type Runner func(ctx context.Context, args ...string) ([]byte, error)

type GitHub struct {
	run Runner
}

func NewGitHub(timeout time.Duration) *GitHub {
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	return &GitHub{run: ghRunner(timeout)}
}

func NewGitHubWithRunner(run Runner) *GitHub { return &GitHub{run: run} }

func ghRunner(timeout time.Duration) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		gh, err := agent.LookPath("gh")
		if err != nil {
			return nil, fmt.Errorf("GitHub CLI is not installed: %w", err)
		}
		cmd := exec.CommandContext(ctx, gh, args...)
		cmd.Env = agent.CleanEnv(map[string]string{"GH_PROMPT_DISABLED": "1", "NO_COLOR": "1", "GH_NO_UPDATE_NOTIFIER": "1"})
		stdout, stderr := &limited{limit: maxOutputBytes}, &limited{limit: maxStderrBytes}
		cmd.Stdout, cmd.Stderr = stdout, stderr
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("gh %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
		}
		return stdout.Bytes(), nil
	}
}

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

// checkJSON is one entry of statusCheckRollup: a check run (name,
// workflowName, status, conclusion, detailsUrl) or a commit status (context,
// state, targetUrl).
type checkJSON struct {
	Name         string `json:"name"`
	WorkflowName string `json:"workflowName"`
	Context      string `json:"context"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	State        string `json:"state"`
	DetailsURL   string `json:"detailsUrl"`
	TargetURL    string `json:"targetUrl"`
}

type statusJSON struct {
	pullRequestJSON
	ReviewDecision   string      `json:"reviewDecision"`
	MergeStateStatus string      `json:"mergeStateStatus"`
	Mergeable        string      `json:"mergeable"`
	Checks           []checkJSON `json:"statusCheckRollup"`
}

// Check is one CI check of a pull request's head. Status is the lifecycle of
// the run (QUEUED, IN_PROGRESS, COMPLETED); Conclusion is its outcome once
// completed. A commit status reports its state as the conclusion.
type Check struct {
	Name       string
	Workflow   string
	Status     string
	Conclusion string
	URL        string
}

// PullRequestChecks is a pull request with every check of its current head.
type PullRequestChecks struct {
	PullRequest
	Checks []Check
}

// Checks reads the head commit of a pull request and every check on it. It
// only reads.
func (g *GitHub) Checks(ctx context.Context, repository Repository, number int) (PullRequestChecks, error) {
	if number <= 0 {
		return PullRequestChecks{}, errors.New("a pull request number is required")
	}
	output, err := g.run(ctx, "pr", "view", strconv.Itoa(number), "--repo", repository.String(), "--json", pullRequestFields+",statusCheckRollup")
	if err != nil {
		return PullRequestChecks{}, err
	}
	var raw statusJSON
	if err := json.Unmarshal(output, &raw); err != nil {
		return PullRequestChecks{}, fmt.Errorf("decode the pull request checks: %w", err)
	}
	result := PullRequestChecks{PullRequest: raw.record(), Checks: make([]Check, 0, len(raw.Checks))}
	for _, check := range raw.Checks {
		result.Checks = append(result.Checks, Check{
			Name:       cmp.Or(check.Name, check.Context),
			Workflow:   check.WorkflowName,
			Status:     strings.ToUpper(cmp.Or(check.Status, "COMPLETED")),
			Conclusion: strings.ToUpper(cmp.Or(check.Conclusion, check.State)),
			URL:        cmp.Or(check.DetailsURL, check.TargetURL),
		})
	}
	return result, nil
}

// CheckCounts counts checks by outcome. A cancelled or abandoned run is never
// a failure, and a skipped one is never a pass.
type CheckCounts struct {
	Success, Failure, Cancelled, Skipped, Pending int
}

// Count sorts each check into exactly one outcome.
func Count(checks []Check) CheckCounts {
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

// Status reads CI, review and merge state for the pull request's current
// head. It only reads: nothing on GitHub or in Antra changes.
func (g *GitHub) Status(ctx context.Context, repository Repository, number int) (Status, error) {
	if number <= 0 {
		return Status{}, errors.New("a pull request number is required")
	}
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
		case check.Status != "" && strings.ToUpper(check.Status) != "COMPLETED":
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
		// GitHub reports DRAFT in place of BLOCKED for every draft, so a
		// draft without conflicts says nothing about branch protection.
		status.Protection = protectionUnknown
		status.Detail = "No conflicts; GitHub checks branch protection once the pull request is marked ready."
	case merge == "BLOCKED", merge == "BEHIND", merge == "DIRTY", strings.ToUpper(raw.Mergeable) == "CONFLICTING":
		status.Protection = Blocked
		status.Detail = "Branch protection or the base branch blocks the merge (" + strings.ToLower(raw.MergeStateStatus) + ")."
	default:
		status.Protection = protectionUnknown
	}
	return status
}
