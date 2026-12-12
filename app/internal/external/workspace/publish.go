package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	// ErrSnapshotChanged means the reviewed snapshot no longer is what the
	// Director reviewed: it is missing, has another parent, or another patch.
	ErrSnapshotChanged = errors.New("the reviewed snapshot changed")
	// ErrBranchConflict means a branch of that name already holds other content.
	ErrBranchConflict = errors.New("the delivery branch already holds different content")
	// ErrUnsafeName means a branch, remote or tag name is not accepted.
	ErrUnsafeName = errors.New("unsafe Git name")
)

// Reviewed is the exact identity the Director reviewed for one repository.
type Reviewed struct {
	Base        string
	Snapshot    string
	PatchSHA256 string
}

// safeName keeps names that reach a command line free of options and of any
// character Git treats specially.
var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/+-]{0,119}$`)

func checkName(name string) error {
	if !safeName.MatchString(name) || strings.Contains(name, "..") || strings.Contains(name, "//") ||
		strings.HasSuffix(name, "/") || strings.HasSuffix(name, ".") || strings.HasSuffix(name, ".lock") {
		return fmt.Errorf("%w: %q", ErrUnsafeName, name)
	}
	return nil
}

func checkObject(id string) error {
	if len(id) != 40 && len(id) != 64 {
		return fmt.Errorf("%w: not a full Git object ID", ErrSnapshotChanged)
	}
	if _, err := hex.DecodeString(id); err != nil {
		return fmt.Errorf("%w: not a full Git object ID", ErrSnapshotChanged)
	}
	return nil
}

// patchArgs is how Capture produces the reviewed patch. Full blob IDs on the
// index lines keep the text the same however many objects the repository
// holds.
func patchArgs(base, snapshot string) []string {
	return patchArgsWith(base, snapshot, "--full-index")
}

func patchArgsWith(base, snapshot, indexForm string) []string {
	return []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--ignore-submodules=none", "--binary", indexForm, base, snapshot, "--"}
}

// earlierIndexForms are the index lines of patches captured before full blob
// IDs: Git's default abbreviation, which grows with the repository's object
// count, so a reviewed patch may have any of these lengths. Base and snapshot
// are full commit IDs, so the form changes only how the patch is written.
var earlierIndexForms = []string{"--abbrev=7", "--abbrev=8", "--abbrev=9", "--abbrev=10", "--abbrev=11", "--abbrev=12"}

// VerifySnapshot proves that the repository still holds exactly the reviewed
// change: the snapshot is a commit whose only parent is the reviewed base and
// whose patch against it has the reviewed digest. It only reads the
// repository, and returns the patch it checked, in the form that was reviewed.
// A patch captured with abbreviated blob IDs is regenerated in each form it
// may have had, because the default abbreviation grows with the repository.
func VerifySnapshot(ctx context.Context, repositoryDir string, reviewed Reviewed) (string, error) {
	for _, id := range []string{reviewed.Base, reviewed.Snapshot} {
		if err := checkObject(id); err != nil {
			return "", err
		}
	}
	parents, err := run(ctx, nil, "-C", repositoryDir, "rev-list", "--parents", "-n", "1", reviewed.Snapshot)
	if err != nil {
		return "", fmt.Errorf("%w: read the snapshot commit: %w", ErrSnapshotChanged, err)
	}
	fields := strings.Fields(parents)
	if len(fields) != 2 || fields[0] != reviewed.Snapshot || fields[1] != reviewed.Base {
		return "", fmt.Errorf("%w: the snapshot is not a single commit on the reviewed base", ErrSnapshotChanged)
	}
	for _, form := range append([]string{"--full-index"}, earlierIndexForms...) {
		patch, err := run(ctx, nil, append([]string{"-C", repositoryDir}, patchArgsWith(reviewed.Base, reviewed.Snapshot, form)...)...)
		if err != nil {
			return "", fmt.Errorf("%w: regenerate the patch: %w", ErrSnapshotChanged, err)
		}
		if sum := sha256.Sum256([]byte(patch)); hex.EncodeToString(sum[:]) == reviewed.PatchSHA256 {
			return patch, nil
		}
	}
	return "", fmt.Errorf("%w: the patch digest differs from the reviewed one", ErrSnapshotChanged)
}

// ExportPatch writes the verified patch to destination atomically. Repeating
// it with the same snapshot rewrites identical bytes.
func ExportPatch(ctx context.Context, repositoryDir string, reviewed Reviewed, destination string) error {
	patch, err := VerifySnapshot(ctx, repositoryDir, reviewed)
	if err != nil {
		return err
	}
	directory := filepath.Dir(destination)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return fmt.Errorf("create patch directory: %w", err)
	}
	file, err := os.CreateTemp(directory, ".patch-*")
	if err != nil {
		return fmt.Errorf("create patch file: %w", err)
	}
	temporary := file.Name()
	if _, err := file.WriteString(patch); err != nil {
		return errors.Join(fmt.Errorf("write patch file: %w", err), file.Close(), os.Remove(temporary))
	}
	if err := file.Sync(); err != nil {
		return errors.Join(fmt.Errorf("sync patch file: %w", err), file.Close(), os.Remove(temporary))
	}
	if err := file.Close(); err != nil {
		return errors.Join(fmt.Errorf("close patch file: %w", err), os.Remove(temporary))
	}
	if err := os.Rename(temporary, destination); err != nil {
		return errors.Join(fmt.Errorf("publish patch file: %w", err), os.Remove(temporary))
	}
	return nil
}

// VerifyPatchFile reports whether the exported file still has the reviewed digest.
func VerifyPatchFile(path, sha256sum string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read exported patch: %w", err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != sha256sum {
		return fmt.Errorf("%w: the exported patch differs from the reviewed one", ErrSnapshotChanged)
	}
	return nil
}

const (
	deliveryName  = "Agentic Engineering"
	deliveryEmail = "runtime@localhost"
)

// CommitBranch creates refs/heads/<branch> holding one delivery commit whose
// tree is the reviewed snapshot's and whose only parent is the reviewed base.
// The commit identity and time are inputs, so repeating the call after an
// interruption produces the same commit, and an existing branch with that
// content is reused. It never touches the checkout's HEAD, index or files: it
// writes objects and creates one new branch ref.
func CommitBranch(ctx context.Context, repositoryDir string, reviewed Reviewed, branch, message string, at time.Time) (string, error) {
	if err := checkName(branch); err != nil {
		return "", err
	}
	if _, err := VerifySnapshot(ctx, repositoryDir, reviewed); err != nil {
		return "", err
	}
	tree, err := run(ctx, nil, "-C", repositoryDir, "rev-parse", "--verify", reviewed.Snapshot+"^{tree}")
	if err != nil {
		return "", fmt.Errorf("%w: resolve the snapshot tree: %w", ErrSnapshotChanged, err)
	}
	tree = strings.TrimSpace(tree)
	ref := "refs/heads/" + branch
	if existing, ok, err := resolveBranch(ctx, repositoryDir, ref); err != nil {
		return "", err
	} else if ok {
		return existing, matchesDelivery(ctx, repositoryDir, existing, tree, reviewed.Base)
	}
	stamp := at.UTC().Format(time.RFC3339)
	identity := map[string]string{
		"GIT_AUTHOR_NAME": deliveryName, "GIT_AUTHOR_EMAIL": deliveryEmail, "GIT_AUTHOR_DATE": stamp,
		"GIT_COMMITTER_NAME": deliveryName, "GIT_COMMITTER_EMAIL": deliveryEmail, "GIT_COMMITTER_DATE": stamp,
	}
	output, err := run(ctx, identity, "-C", repositoryDir, "commit-tree", "--no-gpg-sign", tree, "-p", reviewed.Base, "-m", message)
	if err != nil {
		return "", fmt.Errorf("create the delivery commit: %w", err)
	}
	commit := strings.TrimSpace(output)
	if _, err := run(ctx, nil, "-C", repositoryDir, "update-ref", ref, commit, strings.Repeat("0", len(commit))); err != nil {
		// A concurrent or interrupted earlier call may have created it.
		existing, ok, resolveErr := resolveBranch(ctx, repositoryDir, ref)
		if resolveErr != nil || !ok {
			return "", fmt.Errorf("create the delivery branch: %w", err)
		}
		return existing, matchesDelivery(ctx, repositoryDir, existing, tree, reviewed.Base)
	}
	return commit, nil
}

func resolveBranch(ctx context.Context, repositoryDir, ref string) (string, bool, error) {
	output, err := run(ctx, nil, "-C", repositoryDir, "for-each-ref", "--format=%(objectname)", ref)
	if err != nil {
		return "", false, fmt.Errorf("read the delivery branch: %w", err)
	}
	commit := strings.TrimSpace(output)
	return commit, commit != "", nil
}

func matchesDelivery(ctx context.Context, repositoryDir, commit, tree, base string) error {
	parents, err := run(ctx, nil, "-C", repositoryDir, "rev-list", "--parents", "-n", "1", commit)
	if err != nil {
		return fmt.Errorf("read the delivery branch commit: %w", err)
	}
	actual, err := run(ctx, nil, "-C", repositoryDir, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil {
		return fmt.Errorf("read the delivery branch tree: %w", err)
	}
	fields := strings.Fields(parents)
	if len(fields) != 2 || fields[1] != base || strings.TrimSpace(actual) != tree {
		return ErrBranchConflict
	}
	return nil
}

// Remote is the Git remote a branch is delivered to.
type Remote struct {
	Name string
	URL  string
}

// ResolveRemote picks the remote configured for the target branch, else origin.
func ResolveRemote(ctx context.Context, repositoryDir, targetBranch string) (Remote, error) {
	name := "origin"
	if err := checkName(targetBranch); err != nil {
		return Remote{}, err
	}
	if configured, err := run(ctx, nil, "-C", repositoryDir, "config", "--get", "branch."+targetBranch+".remote"); err == nil && strings.TrimSpace(configured) != "" {
		name = strings.TrimSpace(configured)
	}
	if err := checkName(name); err != nil || name == "." {
		return Remote{}, fmt.Errorf("%w: remote %q", ErrUnsafeName, name)
	}
	url, err := run(ctx, nil, "-C", repositoryDir, "remote", "get-url", name)
	if err != nil {
		return Remote{}, fmt.Errorf("resolve remote %s: %w", name, err)
	}
	return Remote{Name: name, URL: strings.TrimSpace(url)}, nil
}

// TargetBranch is the branch a delivery is meant for: the checkout's current
// branch, else the remote's default branch.
func TargetBranch(ctx context.Context, repositoryDir string) (string, error) {
	if output, err := run(ctx, nil, "-C", repositoryDir, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && strings.TrimSpace(output) != "" {
		return strings.TrimSpace(output), nil
	}
	output, err := run(ctx, nil, "-C", repositoryDir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	if err != nil {
		return "", errors.New("the target branch is unknown: the checkout is detached and the remote has no default branch")
	}
	return strings.TrimPrefix(strings.TrimSpace(output), "origin/"), nil
}

// Push publishes commit as refs/heads/<branch> on the remote. It never forces:
// a branch that holds other content is rejected by the remote.
func Push(ctx context.Context, repositoryDir string, remote Remote, commit, branch string) error {
	if err := checkName(branch); err != nil {
		return err
	}
	if err := checkName(remote.Name); err != nil {
		return err
	}
	if err := checkObject(commit); err != nil {
		return err
	}
	_, err := run(ctx, nil, "-C", repositoryDir, "push", "--porcelain", "--", remote.Name, commit+":refs/heads/"+branch)
	if err != nil {
		return fmt.Errorf("push the delivery branch: %w", err)
	}
	return nil
}

// RemoteRef returns the commit a remote ref points to, or "" when it does not
// exist. It is how an interrupted push or tag check is reconciled.
func RemoteRef(ctx context.Context, repositoryDir string, remote Remote, ref string) (string, error) {
	if err := checkName(remote.Name); err != nil {
		return "", err
	}
	if err := checkName(strings.TrimPrefix(strings.TrimPrefix(ref, "refs/heads/"), "refs/tags/")); err != nil {
		return "", err
	}
	output, err := run(ctx, nil, "-C", repositoryDir, "ls-remote", "--", remote.Name, ref)
	if err != nil {
		return "", fmt.Errorf("read remote ref %s: %w", ref, err)
	}
	for line := range strings.SplitSeq(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == ref {
			return fields[0], nil
		}
	}
	return "", nil
}
