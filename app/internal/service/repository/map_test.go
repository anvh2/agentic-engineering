package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func write(t *testing.T, root, relative, content string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("create the directory of %s: %v", relative, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", relative, err)
	}
}

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	identity := []string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@localhost", "-c", "commit.gpgsign=false"}
	if out, err := exec.Command("git", append(identity, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// newRepository commits files into a new repository and returns its root with
// links resolved.
func newRepository(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git(t, root, "init", "--quiet", "--initial-branch=main")
	for name, content := range files {
		write(t, root, name, content)
	}
	git(t, root, "add", "--all", "--force")
	git(t, root, "commit", "--quiet", "--allow-empty", "-m", "initial")
	return root
}

func readMap(t *testing.T, request MapRequest) Map {
	t.Helper()
	if request.Depth == 0 {
		request.Depth = DefaultMapDepth
	}
	if request.MaxBytes == 0 {
		request.MaxBytes = DefaultMapBytes
	}
	result, err := ReadMap(context.Background(), request)
	if err != nil {
		t.Fatalf("read the map: %v", err)
	}
	return result
}

// gone fails the test while one of the processes listed in file still runs.
func gone(t *testing.T, file string, atLeast int) {
	t.Helper()
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read the process list: %v", err)
	}
	pids := strings.Fields(string(content))
	if len(pids) < atLeast {
		t.Fatalf("the process list %v has fewer than %d entries", pids, atLeast)
	}
	for _, text := range pids {
		pid, err := strconv.Atoi(text)
		if err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(3 * time.Second)
		for !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			if time.Now().After(deadline) {
				t.Fatalf("process %d is still running", pid)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

func TestMapShowsUncommittedWorkAndFollowsABranchSwitch(t *testing.T) {
	root := newRepository(t, map[string]string{
		"go.mod":                  "module example.com/app\n\ngo 1.24\n",
		"main.go":                 "package main\n\nfunc main() {}\n",
		"internal/lib/lib.go":     "package lib\n",
		"tools/main.go":           "package tools\n",
		"web/package.json":        `{"name":"web-ui"}`,
		"web/src/main.tsx":        "export {}\n",
		"docs/plan.md":            "plan\n",
		"internal/lib/deep/a.go":  "package deep\n",
		"internal/lib/deep/b.go":  "package deep\n",
		"internal/lib/removed.go": "package lib\n",
	})
	write(t, root, "internal/new.go", "package internal\n")
	write(t, root, "docs/plan.md", "changed\n")
	if err := os.Remove(filepath.Join(root, "internal/lib/removed.go")); err != nil {
		t.Fatal(err)
	}

	section := readMap(t, MapRequest{Dirs: []string{filepath.Join(root)}}).Worktrees[0]
	if section.Root != root || section.Branch != "main" || len(section.Commit) != 40 || !section.Dirty || section.Changed != 3 {
		t.Fatalf("header = %+v", section)
	}
	if section.Files != 10 {
		t.Errorf("files = %d, want 10: the new file counts and the removed one does not", section.Files)
	}
	wantModules := []Module{{Path: "./", Kind: "go", Name: "example.com/app"}, {Path: "web/", Kind: "npm", Name: "web-ui"}}
	if !slices.Equal(section.Modules, wantModules) {
		t.Errorf("modules = %+v", section.Modules)
	}
	if want := []string{"main.go", "web/src/main.tsx"}; !slices.Equal(section.EntryPoints, want) {
		t.Errorf("entry points = %v, want %v", section.EntryPoints, want)
	}
	wantChanges := []Change{{Status: "modified", Path: "docs/plan.md"}, {Status: "deleted", Path: "internal/lib/removed.go"}, {Status: "untracked", Path: "internal/new.go"}}
	if !slices.Equal(section.Changes, wantChanges) {
		t.Errorf("uncommitted = %+v", section.Changes)
	}
	wantDirectories := []Directory{{"docs/", 1}, {"internal/", 4}, {"internal/lib/", 3}, {"tools/", 1}, {"web/", 2}, {"web/src/", 1}}
	if !slices.Equal(section.Directories, wantDirectories) {
		t.Errorf("directories = %+v", section.Directories)
	}

	git(t, root, "switch", "--quiet", "-c", "feature/x")
	git(t, root, "add", "--all")
	git(t, root, "commit", "--quiet", "-m", "next")
	after := readMap(t, MapRequest{Dirs: []string{root}}).Worktrees[0]
	if after.Branch != "feature/x" || after.Commit == section.Commit || after.Dirty || len(after.Changes) != 0 {
		t.Fatalf("after the switch = %+v", after)
	}

	scoped := readMap(t, MapRequest{Dirs: []string{filepath.Join(root, "internal")}, Depth: 1}).Worktrees[0]
	if scoped.Root != root || scoped.Scope != "internal" || scoped.Files != 4 || !slices.Equal(scoped.Directories, []Directory{{"internal/lib/", 3}}) {
		t.Fatalf("scoped section = %+v", scoped)
	}
}

func TestMapLeavesOutIgnoredAndSecretFilesOtherWorktreesAndLinks(t *testing.T) {
	root := newRepository(t, map[string]string{
		".gitignore":            "ignored/\n*.log\n",
		"kept/a.go":             "package kept\n",
		"config/secrets.json":   "{}",
		"config/server.pem":     "x",
		"node_modules/x/a.js":   "x",
		"build/out.txt":         "x",
		".env":                  "TOKEN=x",
		".claude/settings.json": "{}",
	})
	outside := newRepository(t, map[string]string{"go.mod": "module example.com/outside\n", "inner/o.go": "package inner\n"})
	write(t, root, "ignored/big.txt", "x")
	write(t, root, "debug.log", "x")
	git(t, root, "worktree", "add", "--quiet", "--detach", filepath.Join(root, ".worktrees", "other"))
	git(t, root, "worktree", "add", "--quiet", "--detach", filepath.Join(root, "nested"))
	for name, target := range map[string]string{
		"go.mod":        filepath.Join(outside, "go.mod"),
		"linked-dir":    filepath.Join(outside, "inner"),
		"linked-tree":   outside,
		"linked-inside": "kept",
	} {
		if err := os.Symlink(target, filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}

	result := readMap(t, MapRequest{Dirs: []string{root}})
	section := result.Worktrees[0]
	// .gitignore and kept/a.go are all that may be counted.
	if section.Files != 2 || !slices.Equal(section.Directories, []Directory{{"kept/", 1}}) || len(section.Modules) != 0 {
		t.Fatalf("section = %+v", section)
	}
	text := result.Encode(false)
	for _, hidden := range []string{"nested", "ignored", "debug.log", "secrets.json", "server.pem", "node_modules", "build/", ".env", ".claude", ".worktrees", "example.com/outside", "inner/o.go"} {
		if strings.Contains(text, hidden) {
			t.Errorf("the map shows %q:\n%s", hidden, text)
		}
	}
}

func TestMapHidesNamesThatHoldASecret(t *testing.T) {
	secret := "gh" + "p_" + strings.Repeat("Z", 40)
	root := newRepository(t, map[string]string{"kept.txt": "x\n", secret + "/inner.txt": "x\n"})
	git(t, root, "switch", "--quiet", "-c", "fix/"+secret)
	write(t, root, "note "+secret, "x")
	section := readMap(t, MapRequest{Dirs: []string{root}}).Worktrees[0]
	if section.Files != 1 || len(section.Directories) != 0 || len(section.Changes) != 0 || section.Hidden != 1 || strings.Contains(section.Branch, secret) {
		t.Fatalf("section = %+v", section)
	}
}

func TestMapSharesOneLimitFairlyAndStatesTruncation(t *testing.T) {
	big := map[string]string{}
	for i := range 700 {
		big[fmt.Sprintf("a-directory-with-a-long-name-%03d/file.go", i)] = "package p\n"
	}
	first := newRepository(t, big)
	second := newRepository(t, big)
	small := newRepository(t, map[string]string{"only/file.txt": "x"})
	dirs := []string{first, second, small, first}

	for _, asJSON := range []bool{false, true} {
		for _, limit := range []int{DefaultMapBytes, MaxMapBytes, MinMapBytes} {
			result := readMap(t, MapRequest{Dirs: dirs, MaxBytes: limit, JSON: asJSON})
			encoded := result.Encode(asJSON)
			if len(encoded) > limit {
				t.Errorf("json=%t limit=%d: %d bytes", asJSON, limit, len(encoded))
			}
			if len(result.Worktrees) != 3 {
				t.Fatalf("json=%t limit=%d: %d sections, want 3 without the repeat", asJSON, limit, len(result.Worktrees))
			}
			a, b, c := result.Worktrees[0], result.Worktrees[1], result.Worktrees[2]
			if a.Omitted == 0 || b.Omitted == 0 || !strings.Contains(encoded, "omitted") {
				t.Errorf("json=%t limit=%d: truncation is not stated: %d, %d", asJSON, limit, a.Omitted, b.Omitted)
			}
			if difference := len(a.Directories) - len(b.Directories); difference < -2 || difference > 2 {
				t.Errorf("json=%t limit=%d: unfair shares %d and %d", asJSON, limit, len(a.Directories), len(b.Directories))
			}
			if limit >= DefaultMapBytes {
				if c.Omitted != 0 || len(c.Directories) != 1 {
					t.Errorf("json=%t limit=%d: the small repository was cut: %+v", asJSON, limit, c)
				}
				if len(encoded) < limit/2 {
					t.Errorf("json=%t limit=%d: only %d bytes used", asJSON, limit, len(encoded))
				}
			}
			if asJSON && !json.Valid([]byte(encoded)) {
				t.Errorf("limit=%d: invalid JSON", limit)
			}
		}
	}
}

func TestMapListsEveryUncommittedFileTheLimitHolds(t *testing.T) {
	root := newRepository(t, map[string]string{"go.mod": "module a\n"})
	for i := range 60 {
		write(t, root, fmt.Sprintf("new/%02d.txt", i), "x")
	}
	section := readMap(t, MapRequest{Dirs: []string{root}}).Worktrees[0]
	if len(section.Changes) != 60 || section.Omitted != 0 {
		t.Fatalf("listed %d and omitted %d of 60 uncommitted files within the limit", len(section.Changes), section.Omitted)
	}
	small := readMap(t, MapRequest{Dirs: []string{root}, MaxBytes: MinMapBytes}).Worktrees[0]
	if small.Omitted == 0 || len(small.Modules) != 1 || len(small.Directories) != 1 {
		t.Fatalf("a long list pushed the others out: %+v", small)
	}
}

func TestHiddenAndOutOfScopeChangesDoNotPushOutVisibleOnes(t *testing.T) {
	root := newRepository(t, map[string]string{"README.md": "x\n"})
	// Both kinds sort before src/: hidden ones, and visible ones that a scope
	// leaves out.
	for i := range 2100 {
		write(t, root, fmt.Sprintf("node_modules/p/%04d.js", i), "x")
		write(t, root, fmt.Sprintf("other/%04d.txt", i), "x")
		write(t, root, fmt.Sprintf("pkg/%04d.txt", i), "x")
	}
	write(t, root, "src/new.go", "package src\n")
	want := Change{Status: "untracked", Path: "src/new.go"}

	scoped := readMap(t, MapRequest{Dirs: []string{filepath.Join(root, "src")}, JSON: true}).Worktrees[0]
	if !slices.Equal(scoped.Changes, []Change{want}) || scoped.Changed != 6301 || scoped.Hidden != 2100 || scoped.Files != 1 || scoped.Omitted != 0 {
		t.Fatalf("scoped: uncommitted %v, changed %d, hidden %d, files %d, omitted %d",
			scoped.Changes, scoped.Changed, scoped.Hidden, scoped.Files, scoped.Omitted)
	}

	// Without a scope the output limit cuts the list, and every visible file
	// is either listed or counted as omitted.
	result := readMap(t, MapRequest{Dirs: []string{root}, MaxBytes: MaxMapBytes})
	section := result.Worktrees[0]
	listed := len(section.Changes) + len(section.Directories)
	if section.Changed != 6301 || section.Hidden != 2100 || section.Files != 4202 || listed+section.Omitted != 4201+3 {
		t.Fatalf("changed %d, hidden %d, files %d, listed %d, omitted %d",
			section.Changed, section.Hidden, section.Files, listed, section.Omitted)
	}
	if text := result.Encode(false); !strings.Contains(text, "dirty (6301 changed), 2100 of them hidden") || !strings.Contains(text, "entries omitted") {
		t.Errorf("the counts or the truncation are not stated:\n%.600s", text)
	}

	if err := os.RemoveAll(filepath.Join(root, "other")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(root, "pkg")); err != nil {
		t.Fatal(err)
	}
	only := readMap(t, MapRequest{Dirs: []string{root}}).Worktrees[0]
	if !slices.Equal(only.Changes, []Change{want}) || only.Changed != 2101 || only.Hidden != 2100 || only.Omitted != 0 {
		t.Fatalf("hidden only: uncommitted %v, changed %d, hidden %d, omitted %d", only.Changes, only.Changed, only.Hidden, only.Omitted)
	}
}

func TestMapRefusesLimitsAndDirectoriesItCannotServe(t *testing.T) {
	root := newRepository(t, map[string]string{"a.txt": "x"})
	cases := map[string]struct {
		request MapRequest
		want    error
	}{
		"above 32 KiB": {MapRequest{Dirs: []string{root}, Depth: 1, MaxBytes: MaxMapBytes + 1}, ErrUsage},
		"below 1 KiB":  {MapRequest{Dirs: []string{root}, Depth: 1, MaxBytes: MinMapBytes - 1}, ErrUsage},
		"no depth":     {MapRequest{Dirs: []string{root}, MaxBytes: DefaultMapBytes}, ErrUsage},
		"no directory": {MapRequest{Depth: 1, MaxBytes: DefaultMapBytes}, ErrUsage},
		"not Git":      {MapRequest{Dirs: []string{t.TempDir()}, Depth: 1, MaxBytes: DefaultMapBytes}, ErrNotWorktree},
		"missing":      {MapRequest{Dirs: []string{filepath.Join(root, "no")}, Depth: 1, MaxBytes: DefaultMapBytes}, ErrNotWorktree},
		"a file":       {MapRequest{Dirs: []string{filepath.Join(root, "a.txt")}, Depth: 1, MaxBytes: DefaultMapBytes}, ErrNotWorktree},
		"git internal": {MapRequest{Dirs: []string{filepath.Join(root, ".git")}, Depth: 1, MaxBytes: DefaultMapBytes}, ErrNotWorktree},
	}
	for name, c := range cases {
		if _, err := ReadMap(context.Background(), c.request); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", name, err, c.want)
		}
	}
}

func TestWhatGitStartsForTheMapDoesNotSeeAntraTokens(t *testing.T) {
	root := newRepository(t, map[string]string{"a.txt": "content\n"})
	seen := filepath.Join(t.TempDir(), "env")
	write(t, root, ".git/info/attributes", "*.txt filter=spy\n")
	git(t, root, "config", "filter.spy.clean", "env > '"+seen+"'; cat")
	const secret = "antra-secret-value"
	for _, name := range []string{"ANTRA_CLI_TOKEN", "ANTRA_CLI_SOCKET", agent.TokenEnv} {
		t.Setenv(name, secret)
	}
	// A newer time makes git status run the filter again.
	at := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root, "a.txt"), at, at); err != nil {
		t.Fatal(err)
	}
	readMap(t, MapRequest{Dirs: []string{root}})
	environment, err := os.ReadFile(seen)
	if err != nil {
		t.Fatalf("the filter did not run: %v", err)
	}
	if strings.Contains(string(environment), secret) {
		t.Fatal("a token reached a process git started")
	}
}

func TestMapTimeoutAndCancellationEndWhatGitStarted(t *testing.T) {
	root := newRepository(t, map[string]string{"a.txt": "content\n"})
	pids := filepath.Join(t.TempDir(), "pids")
	// A clean filter that never ends stands for any process git starts.
	write(t, root, ".git/info/attributes", "*.txt filter=slow\n")
	git(t, root, "config", "filter.slow.clean", "echo $$ >> '"+pids+"'; sleep 300 & echo $! >> '"+pids+"'; wait")
	request := MapRequest{Dirs: []string{root}, Depth: 1, MaxBytes: DefaultMapBytes}
	touch := func(after time.Duration) {
		at := time.Now().Add(after)
		if err := os.Chtimes(filepath.Join(root, "a.txt"), at, at); err != nil {
			t.Fatal(err)
		}
	}

	touch(-time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	started := time.Now()
	if _, err := ReadMap(ctx, request); !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want a timeout", err)
	}
	if elapsed := time.Since(started); elapsed > 8*time.Second {
		t.Fatalf("the map returned after %s", elapsed)
	}
	gone(t, pids, 2)

	if err := os.Remove(pids); err != nil {
		t.Fatal(err)
	}
	touch(-2 * time.Hour)
	ctx, cancel = context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := ReadMap(ctx, request)
		done <- err
	}()
	awaitLines(t, pids, 2)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want canceled", err)
	}
	gone(t, pids, 2)
}

// awaitLines waits until a process list has n entries.
func awaitLines(t *testing.T, file string, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		content, _ := os.ReadFile(file)
		if len(strings.Fields(string(content))) >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not reach %d entries", file, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
