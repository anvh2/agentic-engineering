package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

type call struct {
	args []string
}

type script struct {
	t       *testing.T
	replies []string
	fail    error
	calls   []call
}

func (s *script) run(_ context.Context, args ...string) ([]byte, error) {
	s.calls = append(s.calls, call{args: args})
	if s.fail != nil {
		return nil, s.fail
	}
	if len(s.replies) == 0 {
		s.t.Fatalf("unexpected gh call: %v", args)
	}
	reply := s.replies[0]
	s.replies = s.replies[1:]
	return []byte(reply), nil
}

var repository = Repository{Owner: "org", Name: "repo"}

const head = "0123456789abcdef0123456789abcdef01234567"

func TestFindPullRequestPrefersOpenAndMatchingBranch(t *testing.T) {
	s := &script{
		t: t,
		replies: []string{`[
		{"number":3,"url":"u3","headRefOid":"c","headRefName":"delivery/x","baseRefName":"main","state":"CLOSED","isDraft":false},
		{"number":5,"url":"u5","headRefOid":"b","headRefName":"delivery/x","baseRefName":"main","state":"OPEN","isDraft":true},
		{"number":9,"url":"u9","headRefOid":"a","headRefName":"delivery/xy","baseRefName":"main","state":"OPEN","isDraft":true}
	]`},
	}
	got, found, err := NewGitHubWithRunner(s.run).FindPullRequest(context.Background(), repository, "delivery/x")
	if err != nil || !found || got.Number != 5 || !got.Draft || got.State != Open {
		t.Fatalf("FindPullRequest() = %+v, %v, %v", got, found, err)
	}
	if want := "pr list --repo org/repo --head delivery/x"; !strings.HasPrefix(strings.Join(s.calls[0].args, " "), want) {
		t.Fatalf("arguments = %v", s.calls[0].args)
	}
	s = &script{t: t, replies: []string{`[]`}}
	if _, found, err := NewGitHubWithRunner(s.run).FindPullRequest(context.Background(), repository, "delivery/x"); found || err != nil {
		t.Fatalf("an empty list found a pull request: %v, %v", found, err)
	}
}

func TestCreateDraftNeverBuildsOptionsFromInput(t *testing.T) {
	listing := `[{"number":7,"url":"https://github.com/org/repo/pull/7","headRefOid":"` + head + `","headRefName":"delivery/x","baseRefName":"main","state":"OPEN","isDraft":true}]`
	s := &script{t: t, replies: []string{"https://github.com/org/repo/pull/7\n", listing}}
	createRequest := CreateRequest{
		Repository: repository,
		Base:       "main",
		Head:       "delivery/x",
		Title:      "--web",
		Body:       "--repo=evil/repo",
	}
	got, err := NewGitHubWithRunner(s.run).CreateDraft(context.Background(), createRequest)
	if err != nil || got.Number != 7 || got.Head != head {
		t.Fatalf("CreateDraft() = %+v, %v", got, err)
	}
	args := strings.Join(s.calls[0].args, "\x00")
	for _, want := range []string{"--draft", "--title=--web", "--body=--repo=evil/repo", "--repo\x00org/repo"} {
		if !strings.Contains(args, want) {
			t.Errorf("arguments %q lack %q", s.calls[0].args, want)
		}
	}
	for _, request := range []CreateRequest{
		{Repository: repository, Base: "-x", Head: "delivery/x", Title: "t"},
		{Repository: repository, Base: "main", Head: "a..b", Title: "t"},
		{Repository: repository, Base: "main", Head: "delivery/x", Title: " "},
	} {
		if _, err := NewGitHubWithRunner((&script{t: t}).run).CreateDraft(context.Background(), request); err == nil {
			t.Errorf("CreateDraft(%+v) was accepted", request)
		}
	}
}

func TestProviderErrorsPropagate(t *testing.T) {
	boom := errors.New("provider unavailable")
	github := NewGitHubWithRunner((&script{t: t, fail: boom}).run)
	if _, _, err := github.FindPullRequest(context.Background(), repository, "delivery/x"); !errors.Is(err, boom) {
		t.Fatalf("FindPullRequest() error = %v", err)
	}
	garbage := NewGitHubWithRunner((&script{t: t, replies: []string{"not json"}}).run)
	if _, _, err := garbage.FindPullRequest(context.Background(), repository, "delivery/x"); err == nil {
		t.Fatal("an undecodable provider reply was accepted")
	}
}

func TestStatusMapsCIReviewAndMergeState(t *testing.T) {
	check := func(status, conclusion, state string) map[string]string {
		return map[string]string{"status": status, "conclusion": conclusion, "state": state}
	}
	tests := []struct {
		name       string
		reviews    string
		merge      string
		mergeable  string
		checks     []map[string]string
		ci         string
		approvals  string
		protection string
	}{
		{name: "everything satisfied", merge: "CLEAN", mergeable: "MERGEABLE", ci: CIPassed, approvals: Satisfied, protection: Satisfied,
			checks: []map[string]string{check("COMPLETED", "SUCCESS", ""), check("", "", "SUCCESS"), check("COMPLETED", "SKIPPED", "")}},
		{name: "no checks is not a pass", merge: "CLEAN", ci: CINone, approvals: Satisfied, protection: Satisfied},
		{name: "a failed check wins over a pending one", merge: "CLEAN", ci: CIFailed, approvals: Satisfied, protection: Satisfied,
			checks: []map[string]string{check("COMPLETED", "FAILURE", ""), check("IN_PROGRESS", "", "")}},
		{name: "running checks", merge: "CLEAN", ci: CIPending, approvals: Satisfied, protection: Satisfied,
			checks: []map[string]string{check("QUEUED", "", "")}},
		{name: "pending status context", merge: "CLEAN", ci: CIPending, approvals: Satisfied, protection: Satisfied,
			checks: []map[string]string{check("", "", "PENDING")}},
		{name: "cancelled check", merge: "CLEAN", ci: CIFailed, approvals: Satisfied, protection: Satisfied,
			checks: []map[string]string{check("COMPLETED", "CANCELLED", "")}},
		{name: "review required", reviews: "REVIEW_REQUIRED", merge: "BLOCKED", ci: CINone, approvals: Pending, protection: Blocked},
		{name: "changes requested", reviews: "CHANGES_REQUESTED", merge: "CLEAN", ci: CINone, approvals: ChangesRequested, protection: Satisfied},
		{name: "a draft hides branch protection", merge: "DRAFT", mergeable: "MERGEABLE", ci: CINone, approvals: Satisfied, protection: protectionUnknown},
		{name: "conflicting draft", merge: "DRAFT", mergeable: "CONFLICTING", ci: CINone, approvals: Satisfied, protection: Blocked},
		{name: "behind the base", merge: "BEHIND", ci: CINone, approvals: Satisfied, protection: Blocked},
		{name: "unknown merge state", merge: "UNKNOWN", ci: CINone, approvals: Satisfied, protection: protectionUnknown},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload := map[string]any{"number": 4, "headRefOid": head, "state": "OPEN", "reviewDecision": test.reviews,
				"mergeStateStatus": test.merge, "mergeable": test.mergeable, "statusCheckRollup": test.checks}
			data, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			s := &script{t: t, replies: []string{string(data)}}
			got, err := NewGitHubWithRunner(s.run).Status(context.Background(), repository, 4)
			if err != nil {
				t.Fatal(err)
			}
			if got.CI != test.ci || got.Approvals != test.approvals || got.Protection != test.protection || got.Head != head || got.Number != 4 {
				t.Fatalf("Status() = ci %s approvals %s protection %s head %s", got.CI, got.Approvals, got.Protection, got.Head)
			}
			if args := strings.Join(s.calls[0].args, " "); !strings.HasPrefix(args, "pr view 4 --repo org/repo --json ") {
				t.Fatalf("gh args = %s", args)
			}
		})
	}
}

func TestStatusNeedsAPullRequestNumber(t *testing.T) {
	s := &script{t: t}
	if _, err := NewGitHubWithRunner(s.run).Status(context.Background(), repository, 0); err == nil || len(s.calls) != 0 {
		t.Fatalf("Status(0) = %v after %d gh calls", err, len(s.calls))
	}
}

func TestGHIsFoundWhenTheAppStartsWithTheLaunchdPATH(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "/usr/bin:/bin:/usr/sbin:/sbin")
	dir := filepath.Join(home, ".local", "bin")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\necho gh-ran \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A gh in /usr/local/bin or /opt/homebrew/bin is found first; neither is on
	// the launchd PATH either, so the run must succeed whichever one it finds.
	out, err := ghRunner(time.Minute)(context.Background(), "--version")
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Fatalf("gh run = %q, %v", out, err)
	}
}

const checksReply = `{"number":7,"url":"https://github.com/org/repo/pull/7","headRefOid":"` + head + `","headRefName":"x","baseRefName":"main","state":"OPEN","isDraft":false,
	"statusCheckRollup":[
	{"__typename":"CheckRun","name":"build","workflowName":"CI","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"https://ci/1"},
	{"__typename":"CheckRun","name":"test","workflowName":"CI","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://ci/2"},
	{"__typename":"CheckRun","name":"lint","workflowName":"CI","status":"COMPLETED","conclusion":"CANCELLED","detailsUrl":"https://ci/3"},
	{"__typename":"CheckRun","name":"e2e","workflowName":"CI","status":"COMPLETED","conclusion":"SKIPPED","detailsUrl":"https://ci/4"},
	{"__typename":"CheckRun","name":"deploy","workflowName":"CD","status":"IN_PROGRESS","conclusion":"","detailsUrl":"https://ci/5"},
	{"__typename":"CheckRun","name":"stale","workflowName":"CI","status":"COMPLETED","conclusion":"STALE","detailsUrl":"https://ci/6"},
	{"__typename":"StatusContext","context":"legacy/ci","state":"SUCCESS","targetUrl":"https://ci/7"},
	{"__typename":"StatusContext","context":"legacy/lint","state":"PENDING","targetUrl":"https://ci/8"}]}`

func TestChecksReadsTheHeadAndEveryCheckAndCountsOutcomesSeparately(t *testing.T) {
	s := &script{t: t, replies: []string{checksReply}}
	got, err := NewGitHubWithRunner(s.run).Checks(context.Background(), repository, 7)
	if err != nil {
		t.Fatal(err)
	}
	if got.Head != head || got.Number != 7 || len(got.Checks) != 8 {
		t.Fatalf("Checks() = %+v", got)
	}
	if want := (Check{Name: "test", Workflow: "CI", Status: "COMPLETED", Conclusion: "FAILURE", URL: "https://ci/2"}); got.Checks[1] != want {
		t.Fatalf("check = %+v, want %+v", got.Checks[1], want)
	}
	if status := got.Checks[7]; status.Name != "legacy/lint" || status.Conclusion != "PENDING" || status.URL != "https://ci/8" {
		t.Fatalf("commit status = %+v", status)
	}
	counts := Count(got.Checks)
	if want := (CheckCounts{Success: 2, Failure: 1, Cancelled: 2, Skipped: 1, Pending: 2}); counts != want {
		t.Fatalf("counts = %+v, want %+v", counts, want)
	}
	if want := "2 success, 1 failure, 2 cancelled, 1 skipped, 2 pending"; counts.String() != want {
		t.Fatalf("summary = %q, want %q", counts.String(), want)
	}
	if args := strings.Join(s.calls[0].args, " "); !strings.HasPrefix(args, "pr view 7 --repo org/repo --json ") || !strings.Contains(args, "statusCheckRollup") {
		t.Fatalf("arguments = %q", args)
	}
}

func TestChecksRefusesWhatCannotBeRead(t *testing.T) {
	if _, err := NewGitHubWithRunner((&script{t: t}).run).Checks(context.Background(), repository, 0); err == nil {
		t.Fatal("a missing pull request number was accepted")
	}
	if _, err := NewGitHubWithRunner((&script{t: t, fail: errors.New("no pull request")}).run).Checks(context.Background(), repository, 7); err == nil {
		t.Fatal("a provider failure was swallowed")
	}
	if _, err := NewGitHubWithRunner((&script{t: t, replies: []string{`not json`}}).run).Checks(context.Background(), repository, 7); err == nil {
		t.Fatal("an undecodable reply was accepted")
	}
}

func TestCancelledChecksAreNeverFailures(t *testing.T) {
	counts := Count([]Check{{Status: "COMPLETED", Conclusion: "CANCELLED"}, {Status: "COMPLETED", Conclusion: "CANCELLED"}})
	if counts.Failure != 0 || counts.Cancelled != 2 {
		t.Fatalf("counts = %+v", counts)
	}
}

func TestMissingGHIsNamed(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	if path, err := agent.LookPath("gh"); err == nil {
		t.Skipf("gh is installed system-wide at %s", path)
	}
	if _, err := ghRunner(time.Minute)(context.Background(), "--version"); err == nil || !strings.Contains(err.Error(), "GitHub CLI is not installed") {
		t.Fatalf("error = %v", err)
	}
}
