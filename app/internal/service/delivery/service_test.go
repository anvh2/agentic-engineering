package delivery

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"
	"github.com/go-logr/logr"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

const (
	issueUID     = "00000000-0000-4000-8000-0000000000a1"
	executionUID = "00000000-0000-4000-8000-0000000000b1"
)

// clock is a settable clock.
type clock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

// faultGit is the real Git with the seams the tests need: a fake GitHub URL
// for the local bare remote, injected failures, crashes and a barrier.
type faultGit struct {
	workspace.Git
	mu      sync.Mutex
	fail    map[string]error // operation + ":" + repository directory base name
	crash   map[string]bool  // the operation runs, then the process "dies"
	cancel  context.CancelFunc
	pushes  map[string]int
	barrier *barrier
}

func newFaultGit() *faultGit {
	return &faultGit{fail: map[string]error{}, crash: map[string]bool{}, pushes: map[string]int{}}
}

func (g *faultGit) key(operation, dir string) string { return operation + ":" + filepath.Base(dir) }

func (g *faultGit) injected(operation, dir string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.fail[g.key(operation, dir)]
}

func (g *faultGit) setFail(operation, name string, err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if err == nil {
		delete(g.fail, operation+":"+name)
		return
	}
	g.fail[operation+":"+name] = err
}

// dies simulates a crash after an operation took effect: the context is
// cancelled, so nothing records the outcome.
func (g *faultGit) dies(operation, dir string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.crash[g.key(operation, dir)] {
		return false
	}
	delete(g.crash, g.key(operation, dir))
	g.cancel()
	return true
}

func (g *faultGit) CommitBranch(ctx context.Context, dir string, reviewed workspace.Reviewed, branch, message string, at time.Time) (string, error) {
	if g.barrier != nil {
		if err := g.barrier.arrive(); err != nil {
			return "", err
		}
	}
	if err := g.injected("commit", dir); err != nil {
		return "", err
	}
	commit, err := g.Git.CommitBranch(ctx, dir, reviewed, branch, message, at)
	if err == nil && g.dies("commit", dir) {
		return "", context.Canceled
	}
	return commit, err
}

func (g *faultGit) ExportPatch(ctx context.Context, dir string, reviewed workspace.Reviewed, destination string) error {
	if err := g.injected("export", dir); err != nil {
		return err
	}
	return g.Git.ExportPatch(ctx, dir, reviewed, destination)
}

func (g *faultGit) Push(ctx context.Context, dir string, origin workspace.Remote, commit, branch string) error {
	if err := g.injected("push", dir); err != nil {
		return err
	}
	err := g.Git.Push(ctx, dir, origin, commit, branch)
	g.mu.Lock()
	g.pushes[filepath.Base(dir)]++
	g.mu.Unlock()
	if err == nil && g.dies("push", dir) {
		return context.Canceled
	}
	return err
}

// ResolveRemote presents the local bare remote as its GitHub repository.
func (g *faultGit) ResolveRemote(ctx context.Context, dir, target string) (workspace.Remote, error) {
	origin, err := g.Git.ResolveRemote(ctx, dir, target)
	if err != nil {
		return origin, err
	}
	origin.URL = "https://github.com/org/" + filepath.Base(dir) + ".git"
	return origin, nil
}

// barrier releases its callers only when n of them wait together.
type barrier struct {
	mu      sync.Mutex
	waiting int
	n       int
	open    chan struct{}
}

func newBarrier(n int) *barrier { return &barrier{n: n, open: make(chan struct{})} }

func (b *barrier) arrive() error {
	b.mu.Lock()
	b.waiting++
	if b.waiting == b.n {
		close(b.open)
	}
	b.mu.Unlock()
	select {
	case <-b.open:
		return nil
	case <-time.After(10 * time.Second):
		return errors.New("the repositories were not delivered in parallel")
	}
}

type pullRequest struct {
	remote.Status
}

// fakeProvider is the mocked remote provider boundary.
type fakeProvider struct {
	mu         sync.Mutex
	byBranch   map[string]*pullRequest
	next       int
	merges     []string
	creates    int
	ready      int
	crashNew   func() // runs after a pull request was created, before the caller sees it
	retargetTo string // the target branch is changed while the merge runs
	failMerge  error
	unreach    bool
	// afterMerge runs once after a merge took effect, before the caller sees it.
	afterMerge func()
	// headOf reports the commit a pushed branch holds, as the provider sees it.
	headOf func(branch string) string
}

func newFakeProvider() *fakeProvider {
	return &fakeProvider{byBranch: map[string]*pullRequest{}, next: 1}
}

func (p *fakeProvider) FindPullRequest(_ context.Context, _ remote.Repository, head string) (remote.PullRequest, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr, ok := p.byBranch[head]
	if !ok {
		return remote.PullRequest{}, false, nil
	}
	return pr.PullRequest, true, nil
}

func (p *fakeProvider) CreateDraft(_ context.Context, request remote.CreateRequest) (remote.PullRequest, error) {
	p.mu.Lock()
	p.creates++
	number := p.next
	p.next++
	pr := &pullRequest{
		Status: remote.Status{
			PullRequest: remote.PullRequest{
				Number:     number,
				URL:        fmt.Sprintf("https://github.com/%s/pull/%d", request.Repository, number),
				Head:       "",
				HeadBranch: request.Head,
				BaseBranch: request.Base,
				State:      remote.Open,
				Draft:      true,
			},
			CI:         remote.CIPending,
			Approvals:  remote.Pending,
			Protection: remote.Satisfied,
		},
	}
	if p.headOf != nil {
		pr.Head = p.headOf(request.Head)
	}
	p.byBranch[request.Head] = pr
	crash := p.crashNew
	p.crashNew = nil
	p.mu.Unlock()
	if crash != nil {
		crash()
		return remote.PullRequest{}, context.Canceled
	}
	return pr.PullRequest, nil
}

// observe sets what the provider reports for a branch's pull request.
func (p *fakeProvider) observe(branch, ci, approvals, protection string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	pr := p.byBranch[branch]
	pr.CI, pr.Approvals, pr.Protection = ci, approvals, protection
}

func (p *fakeProvider) pull(branch string) *pullRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.byBranch[branch]
}

func (p *fakeProvider) Status(_ context.Context, _ remote.Repository, number int) (remote.Status, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.unreach {
		return remote.Status{}, errors.New("the provider is unreachable")
	}
	for _, pr := range p.byBranch {
		if pr.Number == number {
			return pr.Status, nil
		}
	}
	return remote.Status{}, errors.New("no such pull request")
}

func (p *fakeProvider) MarkReady(_ context.Context, _ remote.Repository, number int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, pr := range p.byBranch {
		if pr.Number == number {
			pr.Draft = false
			p.ready++
		}
	}
	return nil
}

func (p *fakeProvider) Merge(_ context.Context, _ remote.Repository, number int, expectedHead string) (remote.PullRequest, error) {
	p.mu.Lock()
	if p.failMerge != nil {
		p.mu.Unlock()
		return remote.PullRequest{}, p.failMerge
	}
	for _, pr := range p.byBranch {
		if pr.Number != number {
			continue
		}
		if pr.Head != expectedHead {
			p.mu.Unlock()
			return remote.PullRequest{}, errors.New("the head does not match")
		}
		pr.State, pr.MergeCommit = remote.Merged, "merge-"+expectedHead[:8]
		if p.retargetTo != "" {
			pr.BaseBranch = p.retargetTo
		}
		p.merges = append(p.merges, expectedHead)
		merged, hook := pr.PullRequest, p.afterMerge
		p.afterMerge = nil
		p.mu.Unlock()
		if hook != nil {
			hook()
			return remote.PullRequest{}, context.Canceled
		}
		return merged, nil
	}
	p.mu.Unlock()
	return remote.PullRequest{}, errors.New("no such pull request")
}

// fakeRegistry is the mocked package registry boundary.
type fakeRegistry struct {
	mu        sync.Mutex
	available map[string]bool
	calls     int
}

func newFakeRegistry() *fakeRegistry {
	return &fakeRegistry{available: map[string]bool{}}
}

func (r *fakeRegistry) Available(_ context.Context, _ string, module, version string) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls++
	return r.available[module+"@"+version], nil
}

func (r *fakeRegistry) set(available map[string]bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.available = available
}

type checkout struct {
	id       string
	name     string
	dir      string
	remote   string
	reviewed workspace.Reviewed
}

// bed is a deterministic fixture: real Git repositories with bare remotes,
// the real SQLite store, and fakes only at the provider and registry.
type bed struct {
	t        *testing.T
	ctx      context.Context
	db       *sqlite.Store
	root     string
	order    []string
	repos    map[string]*checkout
	git      *faultGit
	provider *fakeProvider
	registry *fakeRegistry
	clock    *clock
	service  *Service
	mu       sync.Mutex
	notified []string
}

func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Fixture", "-c", "user.email=test@localhost", "-c", "core.hooksPath=/dev/null"}, args...)...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
	return strings.TrimSpace(string(output))
}

func newBed(t *testing.T, ids ...string) *bed {
	t.Helper()
	ctx := context.Background()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.OpenStore(ctx, filepath.Join(root, "delivery.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	b := &bed{
		t:        t,
		ctx:      ctx,
		db:       db,
		root:     root,
		order:    ids,
		repos:    map[string]*checkout{},
		git:      newFaultGit(),
		provider: newFakeProvider(),
		registry: newFakeRegistry(),
		clock:    &clock{now: time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)},
	}
	var linked []projectmodel.Repository
	for _, id := range ids {
		repository := b.repository(id)
		linked = append(linked, projectmodel.Repository{ID: id, Name: id, Path: repository.dir})
	}
	project := projectmodel.Project{ID: "project-1", Name: "Fixture", Repositories: linked}
	if err := db.SaveWorkingProjects(ctx, []projectmodel.Project{project}); err != nil {
		t.Fatal(err)
	}
	issue := workmodel.Issue{
		ID:              issueUID,
		IssueKey:        "DLV",
		Project:         project.ID,
		Title:           "Deliver the fixture",
		Status:          workmodel.Todo,
		Priority:        workmodel.NoPriority,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	if err := db.SaveWorkingIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	b.provider.headOf = func(branch string) string {
		for _, id := range b.order {
			output, err := exec.Command("git", "--git-dir="+b.repos[id].remote, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Output()
			if err == nil {
				return strings.TrimSpace(string(output))
			}
		}
		return ""
	}
	b.checkpoint("PREPARING", 1)
	b.checkpoint("IN_REVIEW", 1)
	b.restart()
	return b
}

// repository creates a checkout with one commit on main, a bare remote named
// origin, and the captured change of an isolated worktree.
func (b *bed) repository(id string) *checkout {
	b.t.Helper()
	dir := filepath.Join(b.root, id)
	remoteDir := filepath.Join(b.root, id+".git")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		b.t.Fatal(err)
	}
	if output, err := exec.Command("git", "init", "--quiet", "--bare", remoteDir).CombinedOutput(); err != nil {
		b.t.Fatalf("init remote: %v: %s", err, output)
	}
	git(b.t, dir, "init", "--quiet", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("one\n"), 0o600); err != nil {
		b.t.Fatal(err)
	}
	git(b.t, dir, "add", "app.txt")
	git(b.t, dir, "commit", "--quiet", "-m", "base")
	git(b.t, dir, "remote", "add", "origin", remoteDir)
	git(b.t, dir, "push", "--quiet", "origin", "main")
	worktree, err := workspace.Create(b.ctx, workspace.Repository{ID: id, Name: id, Path: dir}, "assignee")
	if err != nil {
		b.t.Fatal(err)
	}
	for name, content := range map[string]string{"app.txt": "one\ntwo\n", "feature-" + id + ".txt": "feature\n"} {
		if err := os.WriteFile(filepath.Join(worktree.Dir, name), []byte(content), 0o600); err != nil {
			b.t.Fatal(err)
		}
	}
	snapshot, err := worktree.Capture(b.ctx, "snapshot of "+id)
	if err != nil {
		b.t.Fatal(err)
	}
	repository := &checkout{
		id:     id,
		name:   id,
		dir:    dir,
		remote: remoteDir,
		reviewed: workspace.Reviewed{
			Base:        worktree.Base,
			Snapshot:    snapshot.Commit,
			PatchSHA256: snapshot.PatchSHA256,
		},
	}
	b.repos[id] = repository
	return repository
}

// restart builds a new Service over the same database, as a restart does.
func (b *bed) restart() {
	b.t.Helper()
	if b.service != nil {
		if err := b.service.Close(b.ctx); err != nil {
			b.t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(b.ctx)
	b.t.Cleanup(cancel)
	b.git.cancel = cancel
	deliveryConfig := Config{
		Store:    b.db,
		Git:      b.git,
		Provider: b.provider,
		Registry: b.registry,
		PatchDir: filepath.Join(b.root, "evidence"),
		Notify: func(issue string) {
			b.mu.Lock()
			defer b.mu.Unlock()
			b.notified = append(b.notified, issue)
		},
		Log:           logr.Discard(),
		CheckInterval: time.Minute,
		Parallelism:   4,
		Now:           b.clock.Now,
	}
	service, err := New(ctx, deliveryConfig)
	if err != nil {
		b.t.Fatal(err)
	}
	b.service = service
	b.t.Cleanup(func() { _ = service.Close(context.Background()) })
}

func (b *bed) checkpoint(phase string, attempt int) {
	b.t.Helper()
	saved, err := b.db.LoadExecutions(b.ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	cp := wfmodel.ExecutionCheckpoint{
		UID:      executionUID,
		IssueUID: issueUID,
		Phase:    phase,
		Attempt:  attempt,
		Data:     []byte("{}"),
	}
	if len(saved) == 1 {
		cp.Version = saved[0].Version
	}
	if err := b.db.SaveExecution(b.ctx, cp); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bed) input(attempt int, dependencies ...delivery.Dependency) deliveryapi.PlanInput {
	in := deliveryapi.PlanInput{
		IssueUID:     issueUID,
		IssueKey:     "DLV-01",
		Title:        "Deliver the fixture",
		ProjectID:    "project-1",
		Attempt:      attempt,
		Linked:       b.order,
		Dependencies: dependencies,
	}
	for _, id := range b.order {
		repository := b.repos[id]
		changedRepository := deliveryapi.ChangedRepository{
			ID:             id,
			Name:           repository.name,
			Path:           repository.dir,
			BaseCommit:     repository.reviewed.Base,
			SnapshotCommit: repository.reviewed.Snapshot,
			PatchSHA256:    repository.reviewed.PatchSHA256,
		}
		in.Repositories = append(in.Repositories, changedRepository)
	}
	return in
}

// accept previews, prepares and records the acceptance of the attempt, as the
// Director's acceptance does, and returns the activated group.
func (b *bed) accept(policy delivery.Policy, remoteAuthorized bool, dependencies ...delivery.Dependency) delivery.Group {
	b.t.Helper()
	in := b.input(1, dependencies...)
	preview, err := b.service.Preview(b.ctx, in, policy)
	if err != nil {
		b.t.Fatal(err)
	}
	choice := deliveryapi.Choice{
		Policy:              policy,
		PlanRevision:        preview.Revision,
		RemoteAuthorized:    remoteAuthorized,
		DependencyConfirmed: len(dependencies) > 0,
	}
	if err := b.service.Prepare(b.ctx, in, choice); err != nil {
		b.t.Fatal(err)
	}
	b.checkpoint("ACCEPTED", 1)
	return b.group()
}

func (b *bed) group() delivery.Group {
	b.t.Helper()
	group, err := b.db.IssueDelivery(b.ctx, issueUID, 0)
	if err != nil {
		b.t.Fatal(err)
	}
	return group
}

func (b *bed) repo(id string) delivery.RepositoryDelivery {
	b.t.Helper()
	repository, ok := b.group().Repository(b.repos[id].dir)
	if !ok {
		b.t.Fatalf("no delivery for %s", id)
	}
	return repository
}

func (b *bed) drive() {
	b.t.Helper()
	if err := b.service.Drive(b.service.ctx, b.group().UID); err != nil {
		b.t.Fatalf("Drive() error = %v", err)
	}
}

func (b *bed) issueStatus() workmodel.Status {
	b.t.Helper()
	issue, err := b.db.WorkingIssue(b.ctx, issueUID)
	if err != nil {
		b.t.Fatal(err)
	}
	return issue.Status
}

// checkoutState is everything delivery must leave untouched in a Director's
// checkout: HEAD, branch, status, index, tracked files and its main branch.
func (b *bed) checkoutState(id string) string {
	b.t.Helper()
	dir := b.repos[id].dir
	data, err := os.ReadFile(filepath.Join(dir, "app.txt"))
	if err != nil {
		b.t.Fatal(err)
	}
	return strings.Join([]string{
		git(b.t, dir, "rev-parse", "HEAD"),
		git(b.t, dir, "symbolic-ref", "HEAD"),
		git(b.t, dir, "status", "--porcelain=v1", "--untracked-files=all", "--", ".", ":(exclude).worktrees"),
		git(b.t, dir, "ls-files", "--stage"),
		git(b.t, dir, "rev-parse", "refs/heads/main"),
		string(data),
	}, "\n--\n")
}

func (b *bed) events() []delivery.Event {
	b.t.Helper()
	events, err := b.db.DeliveryEvents(b.ctx, b.group().UID, 500)
	if err != nil {
		b.t.Fatal(err)
	}
	return events
}

func TestNewRequiresItsDependencies(t *testing.T) {
	if _, err := New(context.Background(), Config{}); err == nil {
		t.Fatal("a service without its dependencies was created")
	}
}

func TestKickFoldsRequestsAndCloseJoinsTheDrivers(t *testing.T) {
	b := newBed(t, "api")
	group := b.accept(delivery.LocalCommits, false)
	for range 5 {
		b.service.Kick(group.UID)
	}
	if err := b.service.Close(b.ctx); err != nil {
		t.Fatalf("Close() error = %v", err)
	}
	b.service.Kick(group.UID) // a closed service starts nothing
	b.service.mu.Lock()
	running := len(b.service.running)
	b.service.mu.Unlock()
	if running != 0 {
		t.Fatalf("%d drivers outlived Close", running)
	}
}

func TestStartRecoversOpenDeliveries(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.LocalCommits, false)
	// A new service, as after a restart, finds the open group and delivers it.
	b.restart()
	if err := b.service.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for b.repo("api").Status != delivery.Completed {
		if time.Now().After(deadline) {
			t.Fatalf("the open delivery was not resumed: %+v", b.repo("api"))
		}
		time.Sleep(20 * time.Millisecond)
	}
	if b.issueStatus() != workmodel.Done {
		t.Fatalf("issue = %s", b.issueStatus())
	}
}
