package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type fixture struct {
	t        *testing.T
	dir      string
	reviewed Reviewed
}

func (f fixture) git(args ...string) string {
	f.t.Helper()
	output, err := run(context.Background(), nil, append([]string{"-C", f.dir}, args...)...)
	if err != nil {
		f.t.Fatal(err)
	}
	return strings.TrimSpace(output)
}

// newFixture builds a repository with one commit on main and a captured
// snapshot of an isolated worktree that added a file and changed another.
func newFixture(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := fixture{t: t, dir: dir}
	f.git("init", "--quiet", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.git("add", "app.txt")
	f.git("-c", "user.name=Fixture", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "base")
	checkout, err := Create(ctx, Repository{ID: "r", Name: "fixture", Path: dir}, "assignee")
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"app.txt": "one\ntwo\n", "feature.txt": "feature\n"} {
		if err := os.WriteFile(filepath.Join(checkout.Dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := checkout.Capture(ctx, "snapshot")
	if err != nil {
		t.Fatal(err)
	}
	f.reviewed = Reviewed{Base: checkout.Base, Snapshot: snapshot.Commit, PatchSHA256: snapshot.PatchSHA256}
	return f
}

// checkoutState is everything a delivery must leave untouched in the
// Director's checkout.
func (f fixture) checkoutState() string {
	f.t.Helper()
	return strings.Join([]string{
		f.git("rev-parse", "HEAD"),
		f.git("symbolic-ref", "HEAD"),
		f.git("status", "--porcelain=v1", "--untracked-files=all", "--", ".", ":(exclude).worktrees"),
		f.git("ls-files", "--stage"),
		f.git("for-each-ref", "--format=%(refname) %(objectname)", "refs/heads", "refs/tags"),
	}, "\n--\n")
}

func TestVerifySnapshot(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := VerifySnapshot(ctx, f.dir, f.reviewed); err != nil {
		t.Fatalf("VerifySnapshot() error = %v", err)
	}
	tests := map[string]Reviewed{
		"patch digest":    {Base: f.reviewed.Base, Snapshot: f.reviewed.Snapshot, PatchSHA256: strings.Repeat("0", 64)},
		"another base":    {Base: f.reviewed.Snapshot, Snapshot: f.reviewed.Snapshot, PatchSHA256: f.reviewed.PatchSHA256},
		"missing object":  {Base: f.reviewed.Base, Snapshot: strings.Repeat("a", 40), PatchSHA256: f.reviewed.PatchSHA256},
		"short object ID": {Base: f.reviewed.Base, Snapshot: "HEAD", PatchSHA256: f.reviewed.PatchSHA256},
		"no snapshot":     {Base: f.reviewed.Base, Snapshot: f.reviewed.Base, PatchSHA256: f.reviewed.PatchSHA256},
	}
	for name, reviewed := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := VerifySnapshot(ctx, f.dir, reviewed); !errors.Is(err, ErrSnapshotChanged) {
				t.Fatalf("VerifySnapshot() error = %v, want ErrSnapshotChanged", err)
			}
		})
	}
}

func TestExportPatchIsAtomicIdempotentAndVerifiable(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	destination := filepath.Join(t.TempDir(), "nested", "fixture.patch")
	for range 2 {
		if err := ExportPatch(ctx, f.dir, f.reviewed, destination); err != nil {
			t.Fatalf("ExportPatch() error = %v", err)
		}
		if err := VerifyPatchFile(destination, f.reviewed.PatchSHA256); err != nil {
			t.Fatalf("VerifyPatchFile() error = %v", err)
		}
	}
	entries, err := os.ReadDir(filepath.Dir(destination))
	if err != nil || len(entries) != 1 {
		t.Fatalf("a temporary patch file was left behind: %v (%v)", entries, err)
	}
	if err := os.WriteFile(destination, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPatchFile(destination, f.reviewed.PatchSHA256); !errors.Is(err, ErrSnapshotChanged) {
		t.Fatalf("VerifyPatchFile() error = %v, want ErrSnapshotChanged", err)
	}
	broken := f.reviewed
	broken.PatchSHA256 = strings.Repeat("1", 64)
	other := filepath.Join(t.TempDir(), "other.patch")
	if err := ExportPatch(ctx, f.dir, broken, other); !errors.Is(err, ErrSnapshotChanged) {
		t.Fatalf("an unverified snapshot was exported: %v", err)
	}
	if _, err := os.Stat(other); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("a patch file exists for a snapshot that failed verification")
	}
}

func TestCommitBranchLeavesTheCheckoutUntouched(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	before := f.checkoutState()
	at := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	commit, err := CommitBranch(ctx, f.dir, f.reviewed, "delivery/ae-1-a1-fixture", "AE-1: change\n", at)
	if err != nil {
		t.Fatalf("CommitBranch() error = %v", err)
	}
	if got := f.git("rev-parse", "refs/heads/delivery/ae-1-a1-fixture"); got != commit {
		t.Fatalf("branch = %s, want %s", got, commit)
	}
	if f.git("rev-parse", commit+"^") != f.reviewed.Base || f.git("rev-parse", commit+"^{tree}") != f.git("rev-parse", f.reviewed.Snapshot+"^{tree}") {
		t.Fatal("the delivery commit is not the reviewed tree on the reviewed base")
	}
	after := f.checkoutState()
	withoutBranch := strings.ReplaceAll(after, "refs/heads/delivery/ae-1-a1-fixture "+commit+"\n", "")
	withoutBranch = strings.ReplaceAll(withoutBranch, "refs/heads/delivery/ae-1-a1-fixture "+commit, "")
	if strings.TrimSpace(withoutBranch) != strings.TrimSpace(before) {
		t.Fatalf("the original checkout changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}

func TestCommitBranchIsIdempotentAndNeverOverwrites(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	first, err := CommitBranch(ctx, f.dir, f.reviewed, "delivery/one", "message", at)
	if err != nil {
		t.Fatal(err)
	}
	again, err := CommitBranch(ctx, f.dir, f.reviewed, "delivery/one", "message", at)
	if err != nil || again != first {
		t.Fatalf("a repeat created another commit: %s, %v", again, err)
	}
	// The commit is deterministic, so a lost outcome is reproduced exactly.
	other, err := CommitBranch(ctx, f.dir, f.reviewed, "delivery/two", "message", at)
	if err != nil || other != first {
		t.Fatalf("equal input gave another commit: %s, %v", other, err)
	}
	f.git("branch", "delivery/taken", f.reviewed.Base)
	if _, err := CommitBranch(ctx, f.dir, f.reviewed, "delivery/taken", "message", at); !errors.Is(err, ErrBranchConflict) {
		t.Fatalf("CommitBranch() over a branch with other content: %v", err)
	}
	if f.git("rev-parse", "delivery/taken") != f.reviewed.Base {
		t.Fatal("an existing branch was moved")
	}
	broken := f.reviewed
	broken.PatchSHA256 = strings.Repeat("2", 64)
	if _, err := CommitBranch(ctx, f.dir, broken, "delivery/broken", "message", at); !errors.Is(err, ErrSnapshotChanged) {
		t.Fatalf("an unverified snapshot was committed: %v", err)
	}
	if out := f.git("for-each-ref", "refs/heads/delivery/broken"); out != "" {
		t.Fatal("a branch exists for a snapshot that failed verification")
	}
}

func TestUnsafeNamesAreRejected(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	at := time.Now()
	for _, name := range []string{"", "-delete", "a..b", "x y", "a/", "x.lock", "a//b", "$(id)", strings.Repeat("a", 121)} {
		if _, err := CommitBranch(ctx, f.dir, f.reviewed, name, "m", at); !errors.Is(err, ErrUnsafeName) {
			t.Errorf("CommitBranch(%q) error = %v, want ErrUnsafeName", name, err)
		}
		if err := Push(ctx, f.dir, Remote{Name: "origin"}, f.reviewed.Snapshot, name); !errors.Is(err, ErrUnsafeName) {
			t.Errorf("Push(%q) error = %v, want ErrUnsafeName", name, err)
		}
	}
	if err := Push(ctx, f.dir, Remote{Name: "--upload-pack=x"}, f.reviewed.Snapshot, "ok"); !errors.Is(err, ErrUnsafeName) {
		t.Fatalf("a remote option was accepted: %v", err)
	}
}

func TestPushAndReconcile(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if _, err := run(ctx, nil, "init", "--quiet", "--bare", remoteDir); err != nil {
		t.Fatal(err)
	}
	f.git("remote", "add", "origin", remoteDir)
	remote, err := ResolveRemote(ctx, f.dir, "main")
	if err != nil || remote.Name != "origin" || remote.URL != remoteDir {
		t.Fatalf("ResolveRemote() = %+v, %v", remote, err)
	}
	commit, err := CommitBranch(ctx, f.dir, f.reviewed, "delivery/push", "message", time.Unix(1_800_000_000, 0))
	if err != nil {
		t.Fatal(err)
	}
	if head, err := RemoteRef(ctx, f.dir, remote, "refs/heads/delivery/push"); err != nil || head != "" {
		t.Fatalf("RemoteRef() before the push = %q, %v", head, err)
	}
	for range 2 { // pushing the same commit again is a no-op, not a failure
		if err := Push(ctx, f.dir, remote, commit, "delivery/push"); err != nil {
			t.Fatalf("Push() error = %v", err)
		}
	}
	if head, err := RemoteRef(ctx, f.dir, remote, "refs/heads/delivery/push"); err != nil || head != commit {
		t.Fatalf("RemoteRef() after the push = %q, %v; want %s", head, err, commit)
	}
	// A branch with other content is never overwritten: pushing the base
	// (not a descendant of the delivery commit) must be refused.
	if err := Push(ctx, f.dir, remote, f.reviewed.Base, "delivery/push"); err == nil {
		t.Fatal("a non-fast-forward push was accepted")
	}
	if head, _ := RemoteRef(ctx, f.dir, remote, "refs/heads/delivery/push"); head != commit {
		t.Fatalf("the remote branch moved to %s", head)
	}
}

func TestTargetBranch(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if branch, err := TargetBranch(ctx, f.dir); err != nil || branch != "main" {
		t.Fatalf("TargetBranch() = %q, %v", branch, err)
	}
	f.git("checkout", "--quiet", "--detach")
	if _, err := TargetBranch(ctx, f.dir); err == nil {
		t.Fatal("a detached checkout without a remote default has no target branch")
	}
}

// A patch captured before full blob IDs carries Git's default abbreviation of
// that time. The repository grows, the default lengthens, and the same change
// must still verify, export and commit (AEP-29).
func TestVerifySnapshotAcceptsAPatchReviewedWithAShorterAbbreviation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	earlier := f.git(append([]string{"-c", "core.abbrev=7"}, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color",
		"--ignore-submodules=none", "--binary", f.reviewed.Base, f.reviewed.Snapshot, "--")...)
	// git() trims the output; the reviewed patch is Git's output as written.
	earlier += "\n"
	if !regexp.MustCompile(`(?m)^index [0-9a-f]{7}\.\.[0-9a-f]{7}`).MatchString(earlier) {
		t.Fatalf("setup: no abbreviated index line in\n%s", earlier)
	}
	sum := sha256.Sum256([]byte(earlier))
	reviewed := Reviewed{
		Base:        f.reviewed.Base,
		Snapshot:    f.reviewed.Snapshot,
		PatchSHA256: hex.EncodeToString(sum[:]),
	}
	f.git("config", "core.abbrev", "9")

	patch, err := VerifySnapshot(ctx, f.dir, reviewed)
	if err != nil {
		t.Fatalf("VerifySnapshot() error = %v", err)
	}
	if patch != earlier {
		t.Fatalf("VerifySnapshot() returned another form:\n%s", patch)
	}
	destination := filepath.Join(t.TempDir(), "change.patch")
	if err := ExportPatch(ctx, f.dir, reviewed, destination); err != nil {
		t.Fatal(err)
	}
	if err := VerifyPatchFile(destination, reviewed.PatchSHA256); err != nil {
		t.Fatalf("the exported patch differs from the reviewed one: %v", err)
	}
	if _, err := CommitBranch(ctx, f.dir, reviewed, "delivery/abbrev", "deliver", time.Unix(0, 0)); err != nil {
		t.Fatalf("CommitBranch() error = %v", err)
	}

	// Another digest is still refused in every form.
	reviewed.PatchSHA256 = strings.Repeat("0", 64)
	if _, err := VerifySnapshot(ctx, f.dir, reviewed); !errors.Is(err, ErrSnapshotChanged) {
		t.Fatalf("VerifySnapshot() with another digest = %v", err)
	}
}

// A new capture names full blob IDs, so its patch does not depend on the size
// of the repository.
func TestCaptureRecordsFullBlobIDs(t *testing.T) {
	f := newFixture(t)
	f.git("config", "core.abbrev", "7")
	patch, err := VerifySnapshot(context.Background(), f.dir, f.reviewed)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`(?m)^index [0-9a-f]{40}\.\.[0-9a-f]{40}`).MatchString(patch) {
		t.Fatalf("the captured patch abbreviates its blob IDs:\n%s", patch)
	}
}
