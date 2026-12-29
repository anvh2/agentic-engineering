package execution_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func fakeToolchain(t *testing.T) (cache func()) {
	t.Helper()
	dir, marker := t.TempDir(), filepath.Join(t.TempDir(), "cached")
	scripts := map[string]string{
		"go": `if [ "$GOTOOLCHAIN" = local ]; then echo "go version go1.25.10 darwin/arm64"; exit 0; fi
if [ -e ` + marker + ` ]; then echo "go version go1.26.11 darwin/arm64"; exit 0; fi
if [ "$GOPROXY" = off ]; then echo "go: download go1.26.11 for darwin/arm64: toolchain not available" >&2; exit 1; fi
echo "go version go1.26.11 darwin/arm64"`,
		"node": `echo v22.14.0`,
		"npm":  `exit 0`,
	}
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	loginShell(t, "")
	return func() {
		if err := os.WriteFile(marker, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func loginShell(t *testing.T, shadow string) {
	t.Helper()
	body := "#!/bin/sh\nprintf %s \"$PATH\"\n"
	if shadow != "" {
		body = "#!/bin/sh\nprintf '%s:%s' " + shadow + " \"$PATH\"\n"
	}
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", path)
}

func queueSuccess(f *execfixture.Fixture, files map[string]string) {
	f.AssigneeAdapter().Queue(f.Implement(files))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
}

func activityText(t *testing.T, f *execfixture.Fixture, issueID int64, kind string) string {
	t.Helper()
	var lines []string
	for _, entry := range f.Notes(t, issueID) {
		if entry.Kind == kind {
			lines = append(lines, entry.Text)
		}
	}
	return strings.Join(lines, "\n")
}

func worktreeCount(t *testing.T, repository string) int {
	t.Helper()
	out, err := exec.Command("git", "-C", repository, "worktree", "list", "--porcelain").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(out), "worktree ")
}

func TestSwitchingProjectsNeverReusesTheEarlierScope(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	b := f.AddProject(t, "BEE", nil, map[string]string{"b.txt": "b\n"})
	a2 := f.AddIssue(t, f.Project, "FIX2")

	runIssue := func(issueID int64, files map[string]string) executionapi.Execution {
		queueSuccess(f, files)
		f.StartIssue(t, issueID, false)
		return f.WaitIssue(t, issueID, models.ExecutionPhaseInReview)
	}
	assertScope := func(name string, view executionapi.Execution, repos []string, foreign ...string) {
		t.Helper()
		if len(view.Repositories) != len(repos) {
			t.Fatalf("%s: %d repositories, want %d", name, len(view.Repositories), len(repos))
		}
		for i, repository := range view.Repositories {
			if repository.Path != repos[i] || !strings.HasPrefix(repository.AssigneeDir, repos[i]+string(os.PathSeparator)) {
				t.Fatalf("%s: repository %d = %+v, want %s", name, i, repository, repos[i])
			}
			for _, other := range foreign {
				if strings.HasPrefix(repository.AssigneeDir, other) {
					t.Fatalf("%s: workspace %s belongs to another project", name, repository.AssigneeDir)
				}
			}
		}
	}

	first := runIssue(f.IssueID, change)
	assertScope("project A", first, f.Repos, b.Repos[0])
	second := runIssue(b.IssueID, map[string]string{"0/b.txt": "after\n"})
	assertScope("project B", second, b.Repos, f.Repos[0], f.Repos[1])
	third := runIssue(a2, change)
	assertScope("back to project A", third, f.Repos, b.Repos[0])

	for _, spec := range f.AssigneeAdapter().Specs() {
		inA := strings.HasPrefix(spec.Workdir, f.Repos[0])
		inB := strings.HasPrefix(spec.Workdir, b.Repos[0])
		if inA == inB {
			t.Fatalf("launch workdir %s is in neither or both projects", spec.Workdir)
		}
	}
}

func TestRunningExecutionKeepsItsScopeWhenTheDirectorSwitches(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	started := make(chan agent.TurnSpec, 1)
	f.AssigneeAdapter().Queue(f.Hang(map[string]string{"0/hello.txt": "partial\n"}, started))
	f.Start(t)
	launch := <-started
	bound := f.View(t)

	b := f.AddProject(t, "BEE", nil, map[string]string{"b.txt": "b\n"})
	queueSuccess(f, map[string]string{"0/b.txt": "after\n"})
	f.StartIssue(t, b.IssueID, false)
	f.WaitIssue(t, b.IssueID, models.ExecutionPhaseInReview)
	repointed, err := f.DB.Project(context.Background(), f.Project)
	if err != nil {
		t.Fatal(err)
	}
	linked := repointed.Repositories
	repointed.Repositories = []models.Repository{{Name: "other", LocalPath: b.Repos[0]}}
	if _, err := f.Projects.Save(context.Background(), repointed); !errors.Is(err, erp.RepositoryInUse) || !strings.Contains(err.Error(), "FIX-1") {
		t.Fatalf("unlinking the running execution's repositories = %v, want %v naming FIX-1", err, erp.RepositoryInUse)
	}
	// Linking one more repository is still allowed and leaves the running
	// execution where it was bound.
	repointed.Repositories = append(linked, models.Repository{Name: "other", LocalPath: b.Repos[0]})
	if _, err := f.Projects.Save(context.Background(), repointed); err != nil {
		t.Fatal(err)
	}

	live := f.View(t)
	if len(live.Repositories) != len(bound.Repositories) {
		t.Fatalf("running scope changed: %+v -> %+v", bound.Repositories, live.Repositories)
	}
	for i := range live.Repositories {
		if live.Repositories[i].Path != bound.Repositories[i].Path || live.Repositories[i].AssigneeDir != bound.Repositories[i].AssigneeDir {
			t.Fatalf("running scope changed: %+v -> %+v", bound.Repositories[i], live.Repositories[i])
		}
	}
	if _, err := f.Service.Stop(context.Background(), f.IssueID); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseStopped)
	if content, err := os.ReadFile(filepath.Join(launch.Workdir, "hello.txt")); err != nil || string(content) != "partial\n" {
		t.Fatalf("bound worktree lost: %q %v", content, err)
	}
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("retry after reconfiguration = %v, want %v", err, erp.IssueRetryChanged)
	}
}

func TestFailedPreflightDiagnosesLeavesNothingAndRetries(t *testing.T) {
	cache := fakeToolchain(t)
	f := execfixture.New(t, execfixture.Options{})
	p := f.AddProject(t, "GOO", nil, map[string]string{"app/go.mod": "module example.com/x\n\ngo 1.26.11\n", "app/main.go": "package main\n"})

	f.StartIssue(t, p.IssueID, false)
	failed := f.WaitIssue(t, p.IssueID, models.ExecutionPhaseFailed)

	if got := len(f.AssigneeAdapter().Specs()) + len(f.ReviewerAdapter().Specs()); got != 0 {
		t.Fatalf("native inference ran %d times after a failed preflight", got)
	}
	if failed.Metadata.Error != erp.IssuePreflightFailed.Error() {
		t.Fatalf("public error = %q", failed.Metadata.Error)
	}
	report := activityText(t, f, p.IssueID, "preflight")
	for _, want := range []string{
		"Failed at environment.preflight", "PREFLIGHT_GO_TOOLCHAIN_UNAVAILABLE", "Requirement: Go >= 1.26.11",
		"Repository: GOO-a (app)", "Remediation: Cache the toolchain once with `GOTOOLCHAIN=go1.26.11 go version`",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("Execution Log lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, f.Dir) {
		t.Errorf("Execution Log leaks a local path:\n%s", report)
	}
	if worktreeCount(t, p.Repos[0]) != 1 {
		t.Fatalf("the failed preflight left worktrees behind: %d", worktreeCount(t, p.Repos[0]))
	}
	if len(failed.Repositories) != 1 || failed.Repositories[0].AssigneeDir != "" {
		t.Fatalf("the view still points at removed worktrees: %+v", failed.Repositories)
	}

	cache()
	queueSuccess(f, map[string]string{"0/hello.txt": "after\n"})
	f.StartIssue(t, p.IssueID, false)
	view := f.WaitIssue(t, p.IssueID, models.ExecutionPhaseInReview)
	if view.Attempt != 2 || len(view.Repositories) != 1 || view.Repositories[0].AssigneeDir == "" {
		t.Fatalf("retry = attempt %d, %+v", view.Attempt, view.Repositories)
	}
}

func TestFreshWorktreeWithNestedFrontendAndCachedToolchainRuns(t *testing.T) {
	fakeToolchain(t)()
	f := execfixture.New(t, execfixture.Options{})
	p := f.AddProject(t, "MONO", nil, map[string]string{
		"app/go.mod":                     "module example.com/x\n\ngo 1.26.11\n",
		"app/frontend/package.json":      `{"engines":{"node":">=22"},"devDependencies":{"typescript":"5.7.3"}}`,
		"app/frontend/package-lock.json": `{}`,
	})
	queueSuccess(f, map[string]string{"0/hello.txt": "after\n"})
	f.StartIssue(t, p.IssueID, false)
	f.WaitIssue(t, p.IssueID, models.ExecutionPhaseInReview)
	if warning := activityText(t, f, p.IssueID, "preflight"); !strings.Contains(warning, "app/frontend/package.json has no installed node_modules; run npm ci in app/frontend") {
		t.Fatalf("the missing install must be a warning with a remedy:\n%s", warning)
	}
}

func TestFailedPreflightDoesNotBlockAnotherProject(t *testing.T) {
	fakeToolchain(t)
	f := execfixture.New(t, execfixture.Options{})
	bad := f.AddProject(t, "BAD", nil, map[string]string{"go.mod": "module example.com/x\n\ngo 1.26.11\n"})
	f.StartIssue(t, bad.IssueID, false)
	f.WaitIssue(t, bad.IssueID, models.ExecutionPhaseFailed)

	queueSuccess(f, change)
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
}

func TestReviewerToolchainShadowedByLoginShellFailsBeforeDispatch(t *testing.T) {
	fakeToolchain(t)()
	old := t.TempDir()
	if err := os.WriteFile(filepath.Join(old, "go"), []byte("#!/bin/sh\necho 'go version go1.20.2 darwin/arm64'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: models.HarnessClaude,
		ReviewerHarness: models.HarnessCodex,
	})
	p := f.AddProject(t, "SHADOW", nil, map[string]string{"go.mod": "module example.com/x\n\ngo 1.26.11\n"})
	loginShell(t, old)
	queueSuccess(f, map[string]string{"0/hello.txt": "after\n"})
	f.StartIssue(t, p.IssueID, false)
	failed := f.WaitIssue(t, p.IssueID, models.ExecutionPhaseFailed)
	if len(failed.Runs) != 0 {
		t.Fatalf("an agent was dispatched despite the failed preflight: %d runs", len(failed.Runs))
	}
	report := activityText(t, f, p.IssueID, "preflight")
	for _, want := range []string{"PREFLIGHT_GO_VERSION", "Go 1.20.2", "Reviewer, Codex"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
}
