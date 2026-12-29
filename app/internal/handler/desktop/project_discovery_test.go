package desktop

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
)

func gitInit(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return resolved
}

func TestScanFolderFindsNestedRepositoriesAndSkipsWhatItCannotUse(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	api := gitInit(t, filepath.Join(base, "services", "api"))
	web := gitInit(t, filepath.Join(base, "web"))
	gitInit(t, filepath.Join(base, "web", "node_modules", "dep"))
	broken := filepath.Join(base, "broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}
	// A .git file pointing nowhere, as a moved submodule leaves behind.
	if err := os.WriteFile(filepath.Join(broken, ".git"), []byte("gitdir: /nowhere\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(base, "locked")
	if err := os.MkdirAll(filepath.Join(locked, "inner"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	scan, err := scanFolder(ctx, base, workspace.Resolve, scanEntryLimit)
	if err != nil {
		t.Fatalf("one unusable folder failed the whole scan: %v", err)
	}
	slices.Sort(scan.Repositories)
	if !slices.Equal(scan.Repositories, []string{api, web}) {
		t.Fatalf("repositories = %v, want %v", scan.Repositories, []string{api, web})
	}
	root, _ := filepath.EvalSymlinks(base)
	if !slices.Contains(scan.Skipped, filepath.Join(root, "broken")) {
		t.Fatalf("skipped = %v, want the broken repository listed", scan.Skipped)
	}
	if os.Geteuid() != 0 && !slices.Contains(scan.Skipped, filepath.Join(root, "locked")) {
		t.Fatalf("skipped = %v, want the unreadable folder listed", scan.Skipped)
	}
	if scan.Truncated || scan.Enclosing != "" {
		t.Fatalf("scan = %+v", scan)
	}
}

func TestScanFolderReturnsWhatItFoundAtTheLimit(t *testing.T) {
	base := t.TempDir()
	gitInit(t, filepath.Join(base, "a"))
	for i := range 20 {
		if err := os.MkdirAll(filepath.Join(base, "z", string(rune('a'+i))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := scanFolder(context.Background(), base, workspace.Resolve, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !scan.Truncated || len(scan.Repositories) != 1 {
		t.Fatalf("scan = %+v, want one repository and Truncated", scan)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	scan, err = scanFolder(ctx, base, workspace.Resolve, scanEntryLimit)
	if err != nil || !scan.Truncated {
		t.Fatalf("a scan that ran out of time = %+v, %v; want a truncated result", scan, err)
	}
}

func TestScanFolderNamesTheRepositoryAroundAChosenSubfolder(t *testing.T) {
	ctx := context.Background()
	repository := gitInit(t, filepath.Join(t.TempDir(), "api"))
	inner := filepath.Join(repository, "pkg", "server")
	if err := os.MkdirAll(inner, 0o755); err != nil {
		t.Fatal(err)
	}
	scan, err := scanFolder(ctx, inner, workspace.Resolve, scanEntryLimit)
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Repositories) != 0 || scan.Enclosing != repository {
		t.Fatalf("scan = %+v, want Enclosing %q", scan, repository)
	}

	plain := t.TempDir()
	scan, err = scanFolder(ctx, plain, workspace.Resolve, scanEntryLimit)
	if err != nil || len(scan.Repositories) != 0 || scan.Enclosing != "" {
		t.Fatalf("plain folder scan = %+v, %v", scan, err)
	}
	if _, err := scanFolder(ctx, "relative", workspace.Resolve, scanEntryLimit); err == nil {
		t.Fatal("a relative path was scanned")
	}
	failing := func(context.Context, string) (string, error) { return "", errors.New("boom") }
	scan, err = scanFolder(ctx, filepath.Dir(repository), failing, scanEntryLimit)
	if err != nil || len(scan.Skipped) != 1 {
		t.Fatalf("scan with a failing resolve = %+v, %v; want the repository skipped", scan, err)
	}
}

func TestFolderGitInitializesAndCommitsThroughTheWorkspace(t *testing.T) {
	// Git runs with a clean environment, so give it an identity the way a
	// user's ~/.gitconfig would, not through GIT_* variables.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Fixture\n\temail = test@localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := &Session{}
	session.Set(context.Background())
	console := NewHarnessConsole(session, nil, FolderGit{
		Current:       workspace.Current,
		Resolve:       workspace.Resolve,
		Initialize:    workspace.Initialize,
		CommitInitial: workspace.CommitInitial,
	})
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := console.InitializeRepository(dir)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if got.Root != want || got.Files != 1 {
		t.Fatalf("InitializeRepository = %+v; want root %s with 1 file", got, want)
	}
	commit, err := console.CommitInitialFiles(got.Root)
	if err != nil || commit == "" {
		t.Fatalf("CommitInitialFiles = %q, %v", commit, err)
	}
	if scan, err := console.ScanProjectFolder(dir); err != nil || !slices.Equal(scan.Repositories, []string{want}) {
		t.Fatalf("ScanProjectFolder after init = %+v, %v", scan, err)
	}
}

// QA-005: a repository kept inside another (not a submodule) and one reached
// through a symlink are found; a submodule stays part of its repository.
func TestScanFolderFindsARepositoryInsideAnotherAndOneBehindASymlink(t *testing.T) {
	ctx := context.Background()
	base := t.TempDir()
	platform := gitInit(t, filepath.Join(base, "platform"))
	billing := gitInit(t, filepath.Join(base, "platform", "services", "billing"))
	gitInit(t, filepath.Join(base, "platform", "a", "b", "c", "too-deep"))
	submodule := filepath.Join(base, "platform", "third_party", "lib")
	if err := os.MkdirAll(submodule, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(submodule, ".git"), []byte("gitdir: ../../.git/modules/lib\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	shared := gitInit(t, filepath.Join(t.TempDir(), "shared"))
	if err := os.Symlink(shared, filepath.Join(base, "shared")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(shared, filepath.Join(base, "shared-again")); err != nil {
		t.Fatal(err)
	}

	scan, err := scanFolder(ctx, base, workspace.Resolve, scanEntryLimit)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{billing, platform, shared}
	slices.Sort(want)
	slices.Sort(scan.Repositories)
	if !slices.Equal(scan.Repositories, want) {
		t.Fatalf("repositories = %v, want %v", scan.Repositories, want)
	}
	if len(scan.Skipped) != 0 || scan.Truncated {
		t.Fatalf("scan = %+v", scan)
	}
}

// QA-017: a repository that was linked without a first commit, for example
// because the commit failed, is named by the scan with what a first commit
// would hold, and can be committed then, still without its secrets.
func TestScanNamesARepositoryThatStillNeedsItsFirstCommit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[user]\n\tname = Fixture\n\temail = test@localhost\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	session := &Session{}
	session.Set(context.Background())
	console := NewHarnessConsole(session, nil, FolderGit{
		Resolve:       workspace.Resolve,
		CommitInitial: workspace.CommitInitial,
		FirstCommit:   workspace.FirstCommitPending,
	})
	dir := gitInit(t, filepath.Join(t.TempDir(), "notes"))
	for name, body := range map[string]string{"notes.txt": "hello\n", ".env": "TOKEN=x\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	scan, err := console.ScanProjectFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(scan.Uncommitted) != 1 || scan.Uncommitted[0].Root != dir || scan.Uncommitted[0].Files != 1 || !slices.Equal(scan.Uncommitted[0].Excluded, []string{".env"}) {
		t.Fatalf("uncommitted = %+v; want %s with 1 file and .env left out", scan.Uncommitted, dir)
	}
	if _, err := console.CommitInitialFiles(dir); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", dir, "ls-tree", "-r", "--name-only", "HEAD").Output()
	if err != nil || string(out) != "notes.txt\n" {
		t.Fatalf("first commit holds %q, %v; want notes.txt only", out, err)
	}
	if scan, err := console.ScanProjectFolder(dir); err != nil || len(scan.Uncommitted) != 0 {
		t.Fatalf("after the commit uncommitted = %+v, %v", scan.Uncommitted, err)
	}
}
