package verification

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testRepo(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "init"}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %s: %v", args, out, err)
		}
	}
	sha, err := head(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return dir, sha
}

func TestApprovedCommandEvidenceAndExitCode(t *testing.T) {
	dir, sha := testRepo(t)
	command := Command{Path: "/bin/sh", Args: []string{"-c", "printf abc; exit 7"}}
	e, err := (Local{}).Run(t.Context(), Request{Worktree: dir, Snapshot: sha, Command: command, Approved: []Command{command}, EvidenceDir: filepath.Join(t.TempDir(), "evidence"), Timeout: time.Second, OutputLimit: 2})
	if err != nil || e.ExitCode != 7 || e.Output != "ab" || !e.OutputTruncated || e.SnapshotAfter != sha || e.OutputSHA256 == "" {
		t.Fatalf("e=%+v err=%v", e, err)
	}
}

func TestRejectUnapprovedAndStaleSnapshot(t *testing.T) {
	dir, sha := testRepo(t)
	command := Command{Path: "/bin/echo", Args: []string{"ok"}}
	r := Request{Worktree: dir, Snapshot: sha, Command: command, EvidenceDir: t.TempDir(), Timeout: time.Second, OutputLimit: 100}
	if _, err := (Local{}).Run(t.Context(), r); err == nil || !strings.Contains(err.Error(), "approved") {
		t.Fatalf("unapproved: %v", err)
	}
	r.Approved = []Command{command}
	r.Snapshot = "stale"
	if _, err := (Local{}).Run(t.Context(), r); err == nil || !strings.Contains(err.Error(), "snapshot changed") {
		t.Fatalf("stale: %v", err)
	}
}

func TestTimeoutKillsProcessGroup(t *testing.T) {
	dir, sha := testRepo(t)
	command := Command{Path: "/bin/sleep", Args: []string{"30"}}
	e, err := (Local{}).Run(t.Context(), Request{Worktree: dir, Snapshot: sha, Command: command, Approved: []Command{command}, EvidenceDir: t.TempDir(), Timeout: 20 * time.Millisecond, OutputLimit: 100})
	if err != nil || !e.TimedOut || e.ExitCode == 0 {
		t.Fatalf("e=%+v err=%v", e, err)
	}
}

func TestMockRunner(t *testing.T) {
	var runner Runner = fakeRunner{Evidence{ExitCode: 3}}
	e, err := runner.Run(t.Context(), Request{})
	if err != nil || e.ExitCode != 3 {
		t.Fatalf("e=%+v err=%v", e, err)
	}
}

type fakeRunner struct{ result Evidence }

func (f fakeRunner) Run(context.Context, Request) (Evidence, error) { return f.result, nil }
