package execution_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// fakeRemote stands in for GitHub: local commits are real, while the remote,
// its branches and its pull requests live in memory.
type fakeRemote struct {
	workspace.Git

	mu       sync.Mutex
	branches map[string]string // "<repository>@<branch>" -> commit
	pushes   map[string]int
	prs      map[string]remote.PullRequest // "<repository>@<head branch>"
	created  []remote.CreateRequest
	next     int
	// createErr fails the next CreateDraft calls, one call each.
	createErr []error
	// headOf replaces the head GitHub reports for a newly created draft.
	headOf func(commit string) string
	// status is what GitHub reports for every pull request's checks and
	// reviews; statusErr fails the lookup.
	status    remote.Status
	statusErr error
	looked    int
}

func newFakeRemote() *fakeRemote {
	return &fakeRemote{
		branches: map[string]string{},
		pushes:   map[string]int{},
		prs:      map[string]remote.PullRequest{},
		next:     100,
	}
}

func repoName(dir string) string { return "repo-" + filepath.Base(dir) }

func (r *fakeRemote) ResolveRemote(_ context.Context, dir, _ string) (workspace.Remote, error) {
	return workspace.Remote{Name: "origin", URL: "https://github.com/acme/" + repoName(dir) + ".git"}, nil
}

func (r *fakeRemote) Push(_ context.Context, dir string, _ workspace.Remote, commit, branch string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	key := repoName(dir) + "@" + branch
	r.branches[key] = commit
	r.pushes[key]++
	return nil
}

func (r *fakeRemote) RemoteRef(_ context.Context, dir string, _ workspace.Remote, ref string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.branches[repoName(dir)+"@"+strings.TrimPrefix(ref, "refs/heads/")], nil
}

func (r *fakeRemote) FindPullRequest(_ context.Context, repository remote.Repository, head string) (remote.PullRequest, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	pr, ok := r.prs[repository.Name+"@"+head]
	if ok && pr.Head == "" {
		// A pull request follows its branch, so it shows what was pushed.
		pr.Head = r.branches[repository.Name+"@"+head]
	}
	return pr, ok, nil
}

func (r *fakeRemote) CreateDraft(_ context.Context, request remote.CreateRequest) (remote.PullRequest, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.createErr) > 0 {
		err := r.createErr[0]
		r.createErr = r.createErr[1:]
		return remote.PullRequest{}, err
	}
	r.created = append(r.created, request)
	r.next++
	head := r.branches[request.Repository.Name+"@"+request.Head]
	if r.headOf != nil {
		head = r.headOf(head)
	}
	pr := remote.PullRequest{
		Number:     r.next,
		URL:        fmt.Sprintf("https://github.com/acme/%s/pull/%d", request.Repository.Name, r.next),
		Head:       head,
		HeadBranch: request.Head,
		BaseBranch: request.Base,
		State:      remote.Open,
		Draft:      true,
	}
	r.prs[request.Repository.Name+"@"+request.Head] = pr
	return pr, nil
}

func (r *fakeRemote) Status(_ context.Context, repository remote.Repository, number int) (remote.Status, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.looked++
	if r.statusErr != nil {
		return remote.Status{}, r.statusErr
	}
	for key, pr := range r.prs {
		if pr.Number == number && strings.HasPrefix(key, repository.Name+"@") {
			status := r.status
			status.PullRequest = pr
			return status, nil
		}
	}
	return remote.Status{}, errors.New("no such pull request")
}

func (r *fakeRemote) createdCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.created)
}

func prFixture(t *testing.T, fake *fakeRemote) *execfixture.Fixture {
	t.Helper()
	return execfixture.New(t, execfixture.Options{
		Description: testCriteria,
		Delivery:    &execfixture.Delivery{Git: fake, Provider: fake},
	})
}

func prChoice(t *testing.T, f *execfixture.Fixture) executionapi.DeliveryChoice {
	t.Helper()
	choice := policyChoice(t, f, models.DeliveryPolicyPullRequests)
	choice.RemoteAuthorized = true
	return choice
}

func acceptPR(t *testing.T, f *execfixture.Fixture) {
	t.Helper()
	reviewedChange(t, f)
	view, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", prChoice(t, f))
	if err != nil || view.Phase != models.ExecutionPhaseAccepted {
		t.Fatalf("AcceptWithDelivery() = %s, %v", view.Phase, err)
	}
}

// settled waits until no repository has delivery work left.
func settled(t *testing.T, f *execfixture.Fixture) deliveryapi.View {
	t.Helper()
	var view deliveryapi.View
	waitUntil(t, "the delivery to settle", func() bool {
		view = current(t, f)
		for _, r := range view.Repositories {
			if r.Status == models.DeliveryRepositoryStatusPending || r.Status == models.DeliveryRepositoryStatusRunning {
				return false
			}
		}
		return true
	})
	return view
}

func operation(r deliveryapi.RepositoryState, kind models.DeliveryOperationKind) models.DeliveryOperationState {
	return r.Metadata.Operations[kind]
}

func retryAll(t *testing.T, f *execfixture.Fixture, view deliveryapi.View) {
	t.Helper()
	for _, r := range view.Repositories {
		if !r.RetryAllowed {
			t.Fatalf("%s: retry not allowed, status %s", r.Path, r.Status)
		}
		if err := f.Deliveries.Retry(context.Background(), f.IssueID, r.ID, r.Version); err != nil {
			t.Fatalf("Retry(%s) = %v", r.Path, err)
		}
	}
}

func TestPullRequestsPushAndOpenADraftPerRepository(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	acceptPR(t, f)
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })

	view := current(t, f)
	if view.Status != "COMPLETED" {
		t.Fatalf("delivery = %+v", view)
	}
	for _, r := range view.Repositories {
		if r.Status != models.DeliveryRepositoryStatusCompleted || r.Commit == "" || r.PullRequestURL == "" || r.PullRequestHead != r.Commit {
			t.Fatalf("repository = %+v", r)
		}
		for _, kind := range []models.DeliveryOperationKind{models.DeliveryOperationKindCommit, models.DeliveryOperationKindPush, models.DeliveryOperationKindCreatePullRequest} {
			if got := operation(r, kind).Status; got != models.DeliveryOperationStatusSucceeded {
				t.Fatalf("%s: %s = %s", r.Path, kind, got)
			}
		}
		key := repoName(r.Path) + "@" + r.DeliveryBranch
		if fake.branches[key] != r.Commit || fake.pushes[key] != 1 {
			t.Fatalf("%s: remote branch %q pushed %d times, want %s once", r.Path, fake.branches[key], fake.pushes[key], r.Commit)
		}
	}
	if len(fake.created) != 2 {
		t.Fatalf("drafts created = %d, want 2", len(fake.created))
	}
	for _, request := range fake.created {
		if !strings.HasPrefix(request.Head, "delivery/fix-") || request.Base == "" || request.Title == "" {
			t.Fatalf("draft request = %+v", request)
		}
	}
}

func TestPullRequestsReuseAnOpenDraftForTheSameHead(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	reviewedChange(t, f)
	choice := prChoice(t, f)
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, models.DeliveryPolicyPullRequests)
	if err != nil {
		t.Fatal(err)
	}
	// A draft for each delivery branch already exists, as after a crash
	// between creating it and recording it.
	for _, planned := range preview.Repositories {
		name := repoName(planned.Path)
		fake.prs[name+"@"+planned.DeliveryBranch] = remote.PullRequest{
			Number: 7, URL: "https://github.com/acme/" + name + "/pull/7",
			HeadBranch: planned.DeliveryBranch, BaseBranch: planned.TargetBranch, State: remote.Open, Draft: true,
		}
	}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	if fake.createdCount() != 0 {
		t.Fatalf("drafts created = %d, want the existing ones reused", fake.createdCount())
	}
	for _, r := range current(t, f).Repositories {
		if r.Status != models.DeliveryRepositoryStatusCompleted || !strings.HasSuffix(r.PullRequestURL, "/pull/7") {
			t.Fatalf("repository = %+v", r)
		}
	}
}

func TestPullRequestsClosedDraftBlocksAndClosesTheOperation(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	reviewedChange(t, f)
	choice := prChoice(t, f)
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, models.DeliveryPolicyPullRequests)
	if err != nil {
		t.Fatal(err)
	}
	for _, planned := range preview.Repositories {
		name := repoName(planned.Path)
		fake.prs[name+"@"+planned.DeliveryBranch] = remote.PullRequest{Number: 9, HeadBranch: planned.DeliveryBranch, State: remote.Closed}
	}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); err != nil {
		t.Fatal(err)
	}
	view := settled(t, f)
	for _, r := range view.Repositories {
		if r.Status != models.DeliveryRepositoryStatusBlocked || r.Metadata.Recovery == nil || r.Metadata.Recovery.Class != models.RecoveryClassReviewRequired || r.RetryAllowed {
			t.Fatalf("repository = %+v", r)
		}
		if got := operation(r, models.DeliveryOperationKindCreatePullRequest); got.Status != models.DeliveryOperationStatusFailed || !strings.Contains(got.Error, "closed") {
			t.Fatalf("%s: create pull request operation = %+v, want FAILED", r.Path, got)
		}
	}
	if f.IssueStatus(t) == models.IssueStatusDone {
		t.Fatal("a blocked delivery marked the issue done")
	}
}

func TestPullRequestsWithAMovedHeadBlock(t *testing.T) {
	fake := newFakeRemote()
	fake.headOf = func(string) string { return "0123456789abcdef0123456789abcdef01234567" }
	f := prFixture(t, fake)
	acceptPR(t, f)
	view := settled(t, f)
	for _, r := range view.Repositories {
		if r.Status != models.DeliveryRepositoryStatusBlocked || r.Metadata.Recovery == nil || r.Metadata.Recovery.Class != models.RecoveryClassReviewRequired {
			t.Fatalf("repository = %+v", r)
		}
		if got := operation(r, models.DeliveryOperationKindCreatePullRequest).Status; got != models.DeliveryOperationStatusFailed {
			t.Fatalf("%s: create pull request operation = %s, want FAILED", r.Path, got)
		}
	}
}

func TestPullRequestsBranchConflictFailsUntilRetried(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	reviewedChange(t, f)
	choice := prChoice(t, f)
	preview, err := f.Service.PreviewDelivery(context.Background(), f.IssueID, models.DeliveryPolicyPullRequests)
	if err != nil {
		t.Fatal(err)
	}
	for _, planned := range preview.Repositories {
		fake.branches[repoName(planned.Path)+"@"+planned.DeliveryBranch] = "fedcba9876543210fedcba9876543210fedcba98"
	}
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", choice); err != nil {
		t.Fatal(err)
	}
	view := settled(t, f)
	for _, r := range view.Repositories {
		if r.Status != models.DeliveryRepositoryStatusFailed || r.Metadata.Recovery == nil || r.Metadata.Recovery.Class != models.RecoveryClassRetryable {
			t.Fatalf("repository = %+v", r)
		}
		if got := operation(r, models.DeliveryOperationKindPush).Status; got != models.DeliveryOperationStatusFailed {
			t.Fatalf("%s: push operation = %s, want FAILED", r.Path, got)
		}
	}
	if fake.createdCount() != 0 {
		t.Fatal("a draft was opened over a conflicting branch")
	}

	// The founder deletes the stale branch on GitHub, then retries.
	fake.mu.Lock()
	for key := range fake.branches {
		delete(fake.branches, key)
	}
	fake.mu.Unlock()
	retryAll(t, f, view)
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	for _, r := range current(t, f).Repositories {
		if r.Status != models.DeliveryRepositoryStatusCompleted || r.PullRequestHead != r.Commit {
			t.Fatalf("repository after retry = %+v", r)
		}
	}
}

func TestPullRequestsCreateFailureRetriesWithoutPushingAgain(t *testing.T) {
	fake := newFakeRemote()
	fake.createErr = []error{errors.New("GitHub API: 502 Bad Gateway"), errors.New("GitHub API: 502 Bad Gateway")}
	f := prFixture(t, fake)
	acceptPR(t, f)
	view := settled(t, f)
	for _, r := range view.Repositories {
		if r.Status != models.DeliveryRepositoryStatusFailed || !r.RetryAllowed {
			t.Fatalf("repository = %+v", r)
		}
		if got := operation(r, models.DeliveryOperationKindCreatePullRequest).Status; got != models.DeliveryOperationStatusFailed {
			t.Fatalf("%s: create pull request operation = %s, want FAILED", r.Path, got)
		}
	}
	if f.IssueStatus(t) == models.IssueStatusDone {
		t.Fatal("a failed delivery marked the issue done")
	}

	retryAll(t, f, view)
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	for _, r := range current(t, f).Repositories {
		if r.Status != models.DeliveryRepositoryStatusCompleted || r.PullRequestURL == "" {
			t.Fatalf("repository after retry = %+v", r)
		}
		key := repoName(r.Path) + "@" + r.DeliveryBranch
		fake.mu.Lock()
		pushes := fake.pushes[key]
		fake.mu.Unlock()
		if pushes != 1 {
			t.Fatalf("%s: pushed %d times, want once", r.Path, pushes)
		}
	}
	if fake.createdCount() != 2 {
		t.Fatalf("drafts created = %d, want 2", fake.createdCount())
	}
}

func TestPullRequestStatusReadsGitHubWithoutChangingAnything(t *testing.T) {
	fake := newFakeRemote()
	fake.status = remote.Status{CI: remote.CIFailed, Approvals: remote.ChangesRequested, Protection: remote.Blocked, Detail: "Branch protection blocks the merge (blocked)."}
	f := prFixture(t, fake)
	acceptPR(t, f)
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	before := current(t, f)

	for _, r := range before.Repositories {
		got, err := f.Deliveries.PullRequestStatus(context.Background(), f.Project, f.IssueID, r.ID)
		if err != nil {
			t.Fatalf("%s: PullRequestStatus() = %v", r.Path, err)
		}
		if got.RepositoryID != r.ID || got.Number == 0 || got.URL != r.PullRequestURL || got.State != string(remote.Open) || !got.Draft ||
			got.CI != remote.CIFailed || got.Approvals != remote.ChangesRequested || got.Protection != remote.Blocked || got.HeadMoved || got.CheckedAt.IsZero() {
			t.Fatalf("%s: status = %+v", r.Path, got)
		}
	}

	after := current(t, f)
	if f.IssueStatus(t) != models.IssueStatusDone || after.Status != before.Status || len(after.Events) != len(before.Events) {
		t.Fatalf("reading the status changed the delivery: %s -> %s, events %d -> %d, issue %s", before.Status, after.Status, len(before.Events), len(after.Events), f.IssueStatus(t))
	}
	for i, r := range after.Repositories {
		if r.Version != before.Repositories[i].Version || r.Status != before.Repositories[i].Status {
			t.Fatalf("reading the status changed %s", r.Path)
		}
	}
}

func TestPullRequestStatusShowsAHeadThatMovedAfterDelivery(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	acceptPR(t, f)
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	r := current(t, f).Repositories[0]
	fake.mu.Lock()
	for key, pr := range fake.prs {
		pr.Head = "0123456789abcdef0123456789abcdef01234567"
		fake.prs[key] = pr
	}
	fake.mu.Unlock()
	got, err := f.Deliveries.PullRequestStatus(context.Background(), f.Project, f.IssueID, r.ID)
	if err != nil || !got.HeadMoved {
		t.Fatalf("PullRequestStatus() = %+v, %v: want the moved head reported", got, err)
	}
}

func TestPullRequestStatusRefusals(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	acceptPR(t, f)
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	r := current(t, f).Repositories[0]
	ctx := context.Background()

	if _, err := f.Deliveries.PullRequestStatus(ctx, f.Project, f.IssueID, r.ID+999); !errors.Is(err, erp.DeliveryNotFound) {
		t.Fatalf("unknown repository: %v", err)
	}
	if _, err := f.Deliveries.PullRequestStatus(ctx, f.Project+999, f.IssueID, r.ID); err == nil {
		t.Fatal("another project read this issue's pull request")
	}
	fake.mu.Lock()
	fake.statusErr = errors.New("gh: not logged in")
	fake.mu.Unlock()
	if _, err := f.Deliveries.PullRequestStatus(ctx, f.Project, f.IssueID, r.ID); !errors.Is(err, erp.DeliveryStatusUnavailable) {
		t.Fatalf("GitHub unreadable: %v", err)
	}
}

func TestPullRequestStatusNeedsAPullRequest(t *testing.T) {
	fake := newFakeRemote()
	f := prFixture(t, fake)
	reviewedChange(t, f)
	if _, err := f.Service.AcceptWithDelivery(context.Background(), f.IssueID, "", policyChoice(t, f, models.DeliveryPolicyLocalCommits)); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "the issue to be done", func() bool { return f.IssueStatus(t) == models.IssueStatusDone })
	r := current(t, f).Repositories[0]
	if _, err := f.Deliveries.PullRequestStatus(context.Background(), f.Project, f.IssueID, r.ID); !errors.Is(err, erp.DeliveryNotFound) {
		t.Fatalf("local commits: %v", err)
	}
	if fake.looked != 0 {
		t.Fatal("GitHub was asked about a delivery that opened no pull request")
	}
}
