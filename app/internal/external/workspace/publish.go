package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var (
	ErrSnapshotChanged = errors.New("the reviewed snapshot changed")
	ErrBranchConflict  = errors.New("the delivery branch already holds different content")
	ErrUnsafeName      = errors.New("unsafe Git name")
)

type Reviewed struct {
	Base        string
	Snapshot    string
	PatchSHA256 string
}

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

func patchArgs(base, snapshot string) []string {
	return patchArgsWith(base, snapshot, "--full-index")
}

func patchArgsWith(base, snapshot, indexForm string) []string {
	return []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--ignore-submodules=none", "--binary", indexForm, base, snapshot, "--"}
}

var earlierIndexForms = []string{"--abbrev=7", "--abbrev=8", "--abbrev=9", "--abbrev=10", "--abbrev=11", "--abbrev=12"}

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
	deliveryName  = "Antra"
	deliveryEmail = "runtime@localhost"
)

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
	_, err = run(ctx, nil, "-C", repositoryDir, "update-ref", ref, commit, strings.Repeat("0", len(commit)))
	if err == nil {
		return commit, nil
	}
	existing, ok, resolveErr := resolveBranch(ctx, repositoryDir, ref)
	if resolveErr != nil || !ok {
		return "", fmt.Errorf("create the delivery branch: %w", err)
	}
	return existing, matchesDelivery(ctx, repositoryDir, existing, tree, reviewed.Base)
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

type Remote struct {
	Name string
	URL  string
}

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

// Contains reports whether branch, local or on origin, already holds
// commit. A branch that exists in neither place counts as containing it,
// so the remote checks decide.
func Contains(ctx context.Context, repositoryDir, commit, branch string) (bool, error) {
	if err := checkObject(commit); err != nil {
		return false, err
	}
	if err := checkName(branch); err != nil {
		return false, err
	}
	for _, ref := range []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch} {
		if _, err := run(ctx, nil, "-C", repositoryDir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err != nil {
			continue
		}
		_, err := run(ctx, nil, "-C", repositoryDir, "merge-base", "--is-ancestor", commit, ref)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 1 {
			return false, nil
		}
		return err == nil, err
	}
	return true, nil
}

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
