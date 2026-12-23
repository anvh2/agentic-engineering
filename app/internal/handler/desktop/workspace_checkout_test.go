package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/project/inspect"
	"github.com/go-logr/logr"
)

type checkoutRecords struct {
	Records
	projects []projectapi.Project
}

func (r checkoutRecords) Projects(context.Context) ([]projectapi.Project, error) {
	return r.projects, nil
}

type checkoutIssues struct {
	IssueService
	run executionapi.Execution
}

func (s checkoutIssues) Get(_ context.Context, id int64) (executionapi.Execution, error) {
	if id != s.run.IssueID {
		return executionapi.Execution{}, erp.IssueNotFound
	}
	return s.run, nil
}

func checkoutGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@localhost", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@localhost")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}

func checkoutWrite(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A linked repository with one runtime worktree that an attempt recorded.
func checkoutRuntime(t *testing.T) (*IssueRuntime, string, string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	checkoutGit(t, root, "init", "--quiet", "-b", "main")
	checkoutWrite(t, filepath.Join(root, "app.go"), "package app\n")
	checkoutGit(t, root, "add", ".")
	checkoutGit(t, root, "commit", "--quiet", "-m", "base")
	worktree := filepath.Join(root, ".worktrees", "ANT-41")
	checkoutGit(t, root, "worktree", "add", "--quiet", "-b", "ant-41", worktree)
	checkoutWrite(t, filepath.Join(worktree, "app.go"), "package app\n\nfunc Changed() {}\n")
	checkoutWrite(t, filepath.Join(worktree, "added.go"), "package app\n")
	checkoutWrite(t, filepath.Join(worktree, ".env"), "TOKEN=secret\n")
	checkoutWrite(t, filepath.Join(worktree, "blob.dat"), "a\x00b")

	session := &Session{}
	session.Set(context.Background())
	projects := []projectapi.Project{{Project: models.Project{ID: 1}, Repositories: []models.Repository{{ID: 5, LocalPath: root}}}}
	run := executionapi.Execution{Execution: models.Execution{IssueID: 41}, ProjectID: 1, Attempt: 2,
		Repositories: []executionapi.RepositoryState{{Checkout: models.ExecutionRepository{RepositoryID: 5, Dir: worktree}}}}
	runtime := NewIssueRuntime(session, IssueSources{
		Records: func() (Records, error) { return checkoutRecords{projects: projects}, nil },
		Issues:  func() (IssueService, error) { return checkoutIssues{run: run}, nil },
	}, logr.Discard())
	return runtime, root, worktree
}

func TestCheckoutBrowsingResolvesRootAndRecordedAgentWorktree(t *testing.T) {
	runtime, _, _ := checkoutRuntime(t)
	repository := WorkspaceTarget{ProjectID: 1, RepositoryID: 5}
	agent := WorkspaceTarget{ProjectID: 1, RepositoryID: 5, IssueID: 41, Attempt: 2}

	list, err := runtime.ListCheckoutFiles(repository, "")
	if err != nil || len(list.Entries) != 1 || list.Entries[0].Path != "app.go" {
		t.Fatalf("root listing = %+v, %v", list, err)
	}
	list, err = runtime.ListCheckoutFiles(agent, "")
	if err != nil || len(list.Entries) != 3 {
		t.Fatalf("worktree listing = %+v, %v", list, err)
	}
	file, err := runtime.ReadCheckoutFile(agent, "app.go")
	if err != nil || file.Content != "package app\n\nfunc Changed() {}\n" {
		t.Fatalf("worktree file = %+v, %v", file, err)
	}
	index, err := runtime.IndexCheckoutFiles(agent)
	if err != nil || len(index.Paths) != 3 {
		t.Fatalf("worktree index = %+v, %v", index, err)
	}
	legacy, err := runtime.ListWorkspaceFiles(1, 5, "")
	if err != nil || len(legacy.Entries) != 1 {
		t.Fatalf("legacy listing = %+v, %v", legacy, err)
	}
}

func TestCheckoutGitStatusAndHeadFile(t *testing.T) {
	runtime, _, _ := checkoutRuntime(t)
	agent := WorkspaceTarget{ProjectID: 1, RepositoryID: 5, IssueID: 41, Attempt: 2}

	status, err := runtime.CheckoutGitStatus(agent)
	if err != nil || status.Branch != "ant-41" {
		t.Fatalf("status = %+v, %v", status, err)
	}
	byPath := map[string]inspect.ChangedFile{}
	for _, file := range status.Files {
		byPath[file.Path] = file
	}
	if len(byPath) != 3 || byPath["app.go"].Status != "MODIFIED" || byPath["added.go"].Status != "UNTRACKED" || status.Hidden != 1 {
		t.Fatalf("files = %+v hidden=%d", status.Files, status.Hidden)
	}
	root, err := runtime.CheckoutGitStatus(WorkspaceTarget{ProjectID: 1, RepositoryID: 5})
	if err != nil || root.Branch != "main" || len(root.Files) != 0 {
		t.Fatalf("root status = %+v, %v", root, err)
	}

	head, err := runtime.ReadCheckoutFileAtHead(agent, "app.go")
	if err != nil || !head.Exists || head.Content != "package app\n" {
		t.Fatalf("HEAD app.go = %+v, %v", head, err)
	}
	head, err = runtime.ReadCheckoutFileAtHead(agent, "added.go")
	if err != nil || head.Exists {
		t.Fatalf("HEAD added.go = %+v, %v", head, err)
	}
}

func TestCheckoutRefusesOutOfScopeTargetsAndExplainsFailures(t *testing.T) {
	runtime, _, _ := checkoutRuntime(t)
	agent := WorkspaceTarget{ProjectID: 1, RepositoryID: 5, IssueID: 41, Attempt: 2}
	for _, target := range []WorkspaceTarget{{ProjectID: 2, RepositoryID: 5}, {ProjectID: 1, RepositoryID: 6}} {
		if _, err := runtime.ListCheckoutFiles(target, ""); !errors.Is(err, erp.Forbidden) {
			t.Fatalf("target %+v err = %v", target, err)
		}
	}
	if _, err := runtime.ListCheckoutFiles(WorkspaceTarget{ProjectID: 1, RepositoryID: 5, IssueID: 41, Attempt: 1}, ""); err == nil {
		t.Fatal("accepted an attempt the execution did not record")
	}
	if _, err := runtime.ReadCheckoutFile(agent, ".env"); !errors.Is(err, erp.WorkspacePathUnavailable) {
		t.Fatalf(".env err = %v", err)
	}
	if _, err := runtime.ReadCheckoutFileAtHead(agent, ".env"); !errors.Is(err, erp.WorkspacePathUnavailable) {
		t.Fatalf("HEAD .env err = %v", err)
	}
	if _, err := runtime.ReadCheckoutFile(agent, "blob.dat"); !errors.Is(err, erp.WorkspaceFileUnpreviewable) {
		t.Fatalf("binary err = %v", err)
	}
	if _, err := runtime.ReadCheckoutFile(agent, "../escape.go"); !errors.Is(err, erp.WorkspacePathUnavailable) {
		t.Fatalf("escape err = %v", err)
	}
}

func TestPublicWorkspaceError(t *testing.T) {
	cases := []struct {
		err  error
		want error
	}{
		{nil, nil},
		{erp.Forbidden, erp.Forbidden},
		{errWorkspaceFileBinary, erp.WorkspaceFileUnpreviewable},
		{errWorkspaceFileTooLarge, erp.WorkspaceFileUnpreviewable},
		{inspect.ErrTooLarge, erp.WorkspaceFileUnpreviewable},
		{inspect.ErrUnavailable, erp.WorkspaceGitUnavailable},
		{errors.New("workspace path unavailable"), erp.WorkspacePathUnavailable},
	}
	for _, c := range cases {
		if got := publicWorkspaceError(c.err); !errors.Is(got, c.want) && got != c.want {
			t.Errorf("publicWorkspaceError(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
