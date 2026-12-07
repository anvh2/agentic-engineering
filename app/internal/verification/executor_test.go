package verification

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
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
	wantHash := sha256.Sum256([]byte("abc"))
	if err != nil || e.ExitCode != 7 || e.Output != "ab" || !e.OutputTruncated || e.SnapshotAfter != sha || e.OutputSHA256 != hex.EncodeToString(wantHash[:]) || e.ToolchainSHA256 == "" || e.EvidenceRef == "" {
		t.Fatalf("e=%+v err=%v", e, err)
	}
	b, err := os.ReadFile(e.EvidenceRef)
	if err != nil {
		t.Fatal(err)
	}
	var saved Evidence
	if err := json.Unmarshal(b, &saved); err != nil || saved.ExitCode != 7 || saved.ToolchainSHA256 != e.ToolchainSHA256 {
		t.Fatalf("saved=%+v err=%v", saved, err)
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

func TestChangedSnapshotStillPersistsEvidence(t *testing.T) {
	dir, sha := testRepo(t)
	command := Command{Path: "/usr/bin/git", Args: []string{"-c", "user.name=Test", "-c", "user.email=test@example.com", "commit", "-q", "--allow-empty", "-m", "changed"}}
	// The timeout only bounds a hung child. A cold /usr/bin/git shim on a loaded
	// macOS runner needs more than a second to start, which timed the commit out.
	e, err := (Local{}).Run(t.Context(), Request{Worktree: dir, Snapshot: sha, Command: command, Approved: []Command{command}, EvidenceDir: t.TempDir(), Timeout: 30 * time.Second, OutputLimit: 100})
	if err == nil || !strings.Contains(err.Error(), "snapshot changed during") || e.SnapshotAfter == sha || e.EvidenceRef == "" {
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
