package remote

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type call struct {
	args []string
}

// script answers each gh invocation in order and records the arguments.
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

func TestMapStatus(t *testing.T) {
	check := func(typename, status, conclusion, state string) map[string]string {
		return map[string]string{"__typename": typename, "status": status, "conclusion": conclusion, "state": state}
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
		{
			name:       "everything satisfied",
			merge:      "CLEAN",
			mergeable:  "MERGEABLE",
			ci:         CIPassed,
			approvals:  Satisfied,
			protection: Satisfied,
			checks:     []map[string]string{check("CheckRun", "COMPLETED", "SUCCESS", ""), check("StatusContext", "", "", "SUCCESS"), check("CheckRun", "COMPLETED", "SKIPPED", "")},
		},
		{
			name:       "no checks is not a pass",
			merge:      "CLEAN",
			ci:         CINone,
			approvals:  Satisfied,
			protection: Satisfied,
		},
		{
			name:       "a failed check wins over a pending one",
			merge:      "CLEAN",
			ci:         CIFailed,
			approvals:  Satisfied,
			protection: Satisfied,
			checks:     []map[string]string{check("CheckRun", "COMPLETED", "FAILURE", ""), check("CheckRun", "IN_PROGRESS", "", "")},
		},
		{
			name:       "running checks",
			merge:      "CLEAN",
			ci:         CIPending,
			approvals:  Satisfied,
			protection: Satisfied,
			checks:     []map[string]string{check("CheckRun", "QUEUED", "", "")},
		},
		{
			name:       "pending status context",
			merge:      "CLEAN",
			ci:         CIPending,
			approvals:  Satisfied,
			protection: Satisfied,
			checks:     []map[string]string{check("StatusContext", "", "", "PENDING")},
		},
		{
			name:       "cancelled check",
			merge:      "CLEAN",
			ci:         CIFailed,
			approvals:  Satisfied,
			protection: Satisfied,
			checks:     []map[string]string{check("CheckRun", "COMPLETED", "CANCELLED", "")},
		},
		{
			name:       "review required",
			reviews:    "REVIEW_REQUIRED",
			merge:      "BLOCKED",
			ci:         CINone,
			approvals:  Pending,
			protection: Blocked,
		},
		{
			name:       "changes requested",
			reviews:    "CHANGES_REQUESTED",
			merge:      "CLEAN",
			ci:         CINone,
			approvals:  ChangesRequested,
			protection: Satisfied,
		},
		{
			name:       "draft that is only blocked by being a draft",
			merge:      "DRAFT",
			mergeable:  "MERGEABLE",
			ci:         CINone,
			approvals:  Satisfied,
			protection: Satisfied,
		},
		{
			name:       "conflicting draft",
			merge:      "DRAFT",
			mergeable:  "CONFLICTING",
			ci:         CINone,
			approvals:  Satisfied,
			protection: Blocked,
		},
		{
			name:       "behind the base",
			merge:      "BEHIND",
			ci:         CINone,
			approvals:  Satisfied,
			protection: Blocked,
		},
		{
			name:       "unknown merge state",
			merge:      "UNKNOWN",
			ci:         CINone,
			approvals:  Satisfied,
			protection: protectionUnknown,
		},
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
			if got.CI != test.ci || got.Approvals != test.approvals || got.Protection != test.protection || got.Head != head {
				t.Fatalf("Status() = ci %s approvals %s protection %s head %s", got.CI, got.Approvals, got.Protection, got.Head)
			}
		})
	}
}

func TestMergeBindsTheExactHead(t *testing.T) {
	merged := `{"number":4,"headRefOid":"` + head + `","baseRefName":"main","state":"MERGED","mergeCommit":{"oid":"deadbeef"}}`
	s := &script{t: t, replies: []string{"", merged}}
	pr, err := NewGitHubWithRunner(s.run).Merge(context.Background(), repository, 4, head)
	if err != nil || pr.MergeCommit != "deadbeef" || pr.BaseBranch != "main" || pr.Head != head {
		t.Fatalf("Merge() = %+v, %v", pr, err)
	}
	args := strings.Join(s.calls[0].args, " ")
	if !strings.Contains(args, "--match-head-commit "+head) || !strings.Contains(args, "--merge") || strings.Contains(args, "--admin") || strings.Contains(args, "--auto") {
		t.Fatalf("merge arguments = %q", args)
	}
	for _, bad := range []string{"", "main", "abc", "--admin"} {
		if _, err := NewGitHubWithRunner((&script{t: t}).run).Merge(context.Background(), repository, 4, bad); err == nil {
			t.Errorf("Merge() accepted head %q", bad)
		}
	}
	notMerged := &script{t: t, replies: []string{"", `{"number":4,"headRefOid":"` + head + `","state":"OPEN"}`}}
	if _, err := NewGitHubWithRunner(notMerged.run).Merge(context.Background(), repository, 4, head); err == nil {
		t.Fatal("a merge the provider did not confirm was reported as done")
	}
}

func TestProviderErrorsPropagate(t *testing.T) {
	boom := errors.New("provider unavailable")
	github := NewGitHubWithRunner((&script{t: t, fail: boom}).run)
	if _, _, err := github.FindPullRequest(context.Background(), repository, "delivery/x"); !errors.Is(err, boom) {
		t.Fatalf("FindPullRequest() error = %v", err)
	}
	if _, err := github.Status(context.Background(), repository, 1); !errors.Is(err, boom) {
		t.Fatalf("Status() error = %v", err)
	}
	if err := github.MarkReady(context.Background(), repository, 1); !errors.Is(err, boom) {
		t.Fatalf("MarkReady() error = %v", err)
	}
	garbage := NewGitHubWithRunner((&script{t: t, replies: []string{"not json"}}).run)
	if _, err := garbage.Status(context.Background(), repository, 1); err == nil {
		t.Fatal("an undecodable provider reply was accepted")
	}
}
