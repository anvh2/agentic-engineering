package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommitExistsFindsACommitOfTheRepositoryAndRefusesAnythingElse(t *testing.T) {
	ctx := context.Background()
	repository, git := fixtureRepository(t, map[string]string{"a.txt": "a"})
	head := strings.TrimSpace(git("rev-parse", "HEAD"))
	other, _ := fixtureRepository(t, map[string]string{"b.txt": "b"})
	type tryCase struct {
		dir, sha string
		want     bool
	}
	for name, tc := range map[string]tryCase{
		"a commit of the repository":     {repository.Path, head, true},
		"a commit of another repository": {other.Path, head, false},
		"a well-formed absent commit":    {repository.Path, strings.Repeat("0", 40), false},
	} {
		got, err := CommitExists(ctx, tc.dir, tc.sha)
		if err != nil || got != tc.want {
			t.Errorf("%s: CommitExists = %t, %v, want %t", name, got, err, tc.want)
		}
	}
	for _, sha := range []string{"", "HEAD", "--help", head[:12], strings.ToUpper(head), head + "^{tree}"} {
		if _, err := CommitExists(ctx, repository.Path, sha); err == nil {
			t.Errorf("CommitExists(%q) = nil error, want a refusal", sha)
		}
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := CommitExists(cancelled, repository.Path, head); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled CommitExists error = %v, want context.Canceled", err)
	}
}

func TestParseStatusReadsBranchAndEveryRecordKind(t *testing.T) {
	out := "# branch.oid 0123abcd\x00# branch.head feature/x\x00# branch.upstream origin/feature/x\x00# branch.ab +2 -1\x00" +
		"1 .M N... 100644 100644 100644 aaa bbb app.go\x00" +
		"2 R. N... 100644 100644 100644 aaa bbb R100 new name.go\x00old name.go\x00" +
		"u UU N... 100644 100644 100644 100644 aaa bbb ccc conflict.go\x00" +
		"? notes/todo.md\x00"
	report := parseStatus(out, 10)
	if report.Branch != "feature/x" || report.Head != "0123abcd" || report.Upstream != "origin/feature/x" || report.Ahead != 2 || report.Behind != 1 || report.Detached {
		t.Fatalf("branch = %+v", report)
	}
	want := []StatusEntry{
		{Path: "app.go", Index: '.', Worktree: 'M'},
		{Path: "new name.go", Original: "old name.go", Index: 'R', Worktree: '.'},
		{Path: "conflict.go", Index: 'U', Worktree: 'U'},
		{Path: "notes/todo.md", Index: '?', Worktree: '?'},
	}
	if len(report.Entries) != len(want) {
		t.Fatalf("entries = %+v", report.Entries)
	}
	for i := range want {
		if report.Entries[i] != want[i] {
			t.Fatalf("entry %d = %+v, want %+v", i, report.Entries[i], want[i])
		}
	}
}

func TestParseStatusReportsDetachedInitialAndTruncation(t *testing.T) {
	report := parseStatus("# branch.oid (initial)\x00# branch.head (detached)\x00? a\x00? b\x00? c\x00", 2)
	if !report.Detached || report.Branch != "" || report.Head != "" {
		t.Fatalf("branch = %+v", report)
	}
	if len(report.Entries) != 2 || !report.Truncated {
		t.Fatalf("entries = %+v truncated=%t", report.Entries, report.Truncated)
	}
	// A rename past the limit still consumes its source record.
	report = parseStatus("? a\x002 R. N... 100644 100644 100644 a b R100 to\x00from\x00? c\x00", 1)
	if len(report.Entries) != 1 || report.Entries[0].Path != "a" || !report.Truncated {
		t.Fatalf("entries = %+v", report.Entries)
	}
}

func TestInspectStatusAndHeadBlobNeverWriteTheCheckout(t *testing.T) {
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t: t, dir: dir}
	write := func(name, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.git("init", "--quiet", "-b", "main")
	write("app.txt", "one\n")
	write("gone.txt", "gone\n")
	write("src/move.txt", "move\n")
	f.git("add", ".")
	f.git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "base")
	write("app.txt", "one\ntwo\n")
	if err := os.Remove(filepath.Join(dir, "gone.txt")); err != nil {
		t.Fatal(err)
	}
	f.git("mv", "src/move.txt", "src/moved.txt")
	write("new.txt", "new\n")
	write(".worktrees/agent/inside.txt", "runtime worktree\n")

	index := filepath.Join(dir, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	report, err := InspectStatus(ctx, dir, 100)
	if err != nil {
		t.Fatal(err)
	}
	if report.Branch != "main" || report.Head == "" || report.Truncated {
		t.Fatalf("report = %+v", report)
	}
	got := map[string]StatusEntry{}
	for _, entry := range report.Entries {
		got[entry.Path] = entry
	}
	if len(got) != 4 || got["app.txt"].Worktree != 'M' || got["gone.txt"].Worktree != 'D' ||
		got["src/moved.txt"].Index != 'R' || got["src/moved.txt"].Original != "src/move.txt" || got["new.txt"].Index != '?' {
		t.Fatalf("entries = %+v", report.Entries)
	}

	blob, found, err := HeadBlob(ctx, dir, "app.txt", 1024)
	if err != nil || !found || string(blob) != "one\n" {
		t.Fatalf("HEAD app.txt = %q %t %v", blob, found, err)
	}
	for _, missing := range []string{"new.txt", "src", "nope/deeper.txt"} {
		if blob, found, err := HeadBlob(ctx, dir, missing, 1024); err != nil || found || blob != nil {
			t.Fatalf("HEAD %s = %q %t %v", missing, blob, found, err)
		}
	}
	if _, found, err := HeadBlob(ctx, dir, "app.txt", 2); !found || !errors.Is(err, ErrBlobTooLarge) {
		t.Fatalf("limit: found=%t err=%v", found, err)
	}

	if state, err := InspectCheckout(ctx, dir); err != nil || !state.Dirty {
		t.Fatalf("checkout = %+v %v", state, err)
	}

	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	later, err := os.Stat(index)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) || !info.ModTime().Equal(later.ModTime()) {
		t.Fatal("inspection rewrote the checkout's index")
	}
}

func checkoutState(t *testing.T, dir string) CheckoutState {
	t.Helper()
	state, err := InspectCheckout(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func TestInspectCheckoutReadsTheWholeTreeUnderItsOwnConfiguration(t *testing.T) {
	repository, git := fixtureRepository(t, map[string]string{"sub/a.txt": "a"})
	root, sub := repository.Path, filepath.Join(repository.Path, "sub")
	clean := CheckoutState{Root: root, Commit: strings.TrimSpace(git("rev-parse", "HEAD"))}
	if got := checkoutState(t, sub); got != clean {
		t.Fatalf("clean checkout = %+v, want %+v", got, clean)
	}
	writeFile(t, root, "new.txt", "outside the subdirectory")
	if got := checkoutState(t, sub); !got.Dirty {
		t.Fatalf("checkout with an untracked file = %+v", got)
	}
	git("config", "status.showUntrackedFiles", "no")
	if got := checkoutState(t, root); got != clean {
		t.Fatalf("checkout that hides untracked files = %+v", got)
	}
}

func TestInspectCheckoutMapsALinkedWorktreeToItsRepository(t *testing.T) {
	repository, git := fixtureRepository(t, map[string]string{"a.txt": "a"})
	worktree := filepath.Join(repository.Path, ".worktrees", "issue")
	git("worktree", "add", "--quiet", "-b", "issue", worktree)
	writeFile(t, worktree, "a.txt", "work")
	git("-C", worktree, "-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-am", "work")
	want := CheckoutState{Root: repository.Path, Commit: strings.TrimSpace(git("-C", worktree, "rev-parse", "HEAD"))}
	if got := checkoutState(t, worktree); got != want {
		t.Fatalf("worktree checkout = %+v, want %+v", got, want)
	}
	// Git itself reports the unignored .worktrees/ of the main checkout.
	if got := checkoutState(t, repository.Path); !got.Dirty || got.Commit == want.Commit {
		t.Fatalf("main checkout = %+v", got)
	}
}

func TestInspectCheckoutReportsSubmoduleChangesUnlessConfiguredToIgnoreThem(t *testing.T) {
	library, _ := fixtureRepository(t, map[string]string{"a.txt": "a"})
	repository, git := fixtureRepository(t, map[string]string{"b.txt": "b"})
	git("-c", "protocol.file.allow=always", "submodule", "--quiet", "add", library.Path, "lib")
	git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "lib")
	if got := checkoutState(t, repository.Path); got.Dirty {
		t.Fatalf("clean submodule = %+v", got)
	}
	writeFile(t, repository.Path, "lib/a.txt", "changed")
	if got := checkoutState(t, repository.Path); !got.Dirty {
		t.Fatalf("changed submodule = %+v", got)
	}
	git("config", "submodule.lib.ignore", "all")
	if got := checkoutState(t, repository.Path); got.Dirty {
		t.Fatalf("ignored submodule = %+v", got)
	}
}

func TestInspectCheckoutFollowsTheCallersGitConfigurationFile(t *testing.T) {
	repository, _ := fixtureRepository(t, map[string]string{"a.txt": "a"})
	settings := t.TempDir()
	writeFile(t, settings, "ignore", "*.log\n")
	writeFile(t, settings, "config", "[core]\n\texcludesFile = "+filepath.Join(settings, "ignore")+"\n")
	writeFile(t, repository.Path, "build.log", "noise")
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(settings, "config"))
	if got := checkoutState(t, repository.Path); got.Dirty {
		t.Fatalf("checkout with a globally ignored file = %+v", got)
	}
}

func TestInspectCheckoutReadsAStatusLargerThanTheRunnersOutputLimit(t *testing.T) {
	repository, git := fixtureRepository(t, map[string]string{"a.txt": "a"})
	blob := strings.TrimSpace(git("rev-parse", "HEAD:a.txt"))
	// Index entries without files: status prints one long line for each.
	deep := strings.Repeat(strings.Repeat("d", 200)+"/", 4)
	for batch := range 55 {
		args := []string{"update-index", "--add"}
		for i := range 200 {
			args = append(args, "--cacheinfo", fmt.Sprintf("100644,%s,%s%d-%d", blob, deep, batch, i))
		}
		git(args...)
	}
	if _, err := run(context.Background(), nil, "-C", repository.Path, "status", "--porcelain"); !errors.Is(err, ErrPatchTooLarge) {
		t.Fatalf("the status must exceed the limit: %v", err)
	}
	if got := checkoutState(t, repository.Path); !got.Dirty {
		t.Fatalf("checkout = %+v", got)
	}
}

func TestInspectCheckoutNamesAFailedStatusQuery(t *testing.T) {
	repository, _ := fixtureRepository(t, map[string]string{"a.txt": "a"})
	writeFile(t, repository.Path, ".git/index", "not an index")
	_, err := InspectCheckout(context.Background(), repository.Path)
	if err == nil || !strings.HasPrefix(err.Error(), "git status: exit status 128: ") {
		t.Fatalf("corrupt index = %v", err)
	}
}

func TestInspectCheckoutRefusesWhatHasNoWorkTreeOrCommit(t *testing.T) {
	ctx := context.Background()
	if _, err := InspectCheckout(ctx, t.TempDir()); !errors.Is(err, ErrNoWorkTree) {
		t.Fatalf("outside a checkout = %v", err)
	}
	dir := t.TempDir()
	f := fixture{t: t, dir: dir}
	f.git("init", "--quiet", "-b", "main")
	if _, err := InspectCheckout(ctx, dir); !errors.Is(err, ErrNoCommit) {
		t.Fatalf("unborn HEAD = %v", err)
	}
}

func TestHeadBlobOnAnUnbornBranchIsNotFound(t *testing.T) {
	dir := t.TempDir()
	f := fixture{t: t, dir: dir}
	f.git("init", "--quiet", "-b", "main")
	if blob, found, err := HeadBlob(context.Background(), dir, "app.txt", 1024); err != nil || found || blob != nil {
		t.Fatalf("unborn HEAD = %q %t %v", blob, found, err)
	}
	report, err := InspectStatus(context.Background(), dir, 10)
	if err != nil || report.Branch != "main" || report.Head != "" {
		t.Fatalf("unborn status = %+v %v", report, err)
	}
}

func TestFileAtFindsAFileOfACommitOnly(t *testing.T) {
	repository, git := fixtureRepository(t, map[string]string{"notes.txt": "one"})
	commit := strings.TrimSpace(git("rev-parse", "HEAD"))
	for _, tc := range []struct{ commit, path, want string }{
		{commit, "notes.txt", commit},
		{commit[:8], "notes.txt", commit},
		{commit, "missing.txt", ""},
		{commit, "../notes.txt", ""},
		{commit, ".", ""},
		{commit, "/etc/passwd", ""},
		{"HEAD", "notes.txt", ""},
		{"--help", "notes.txt", ""},
		{strings.Repeat("0", 40), "notes.txt", ""},
	} {
		if got, err := FileAt(context.Background(), repository.Path, tc.commit, tc.path); err != nil || got != tc.want {
			t.Errorf("FileAt(%q, %q) = %q, %v; want %q", tc.commit, tc.path, got, err, tc.want)
		}
	}
}
