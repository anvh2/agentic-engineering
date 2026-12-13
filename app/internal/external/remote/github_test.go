package remote

import (
	"context"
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
