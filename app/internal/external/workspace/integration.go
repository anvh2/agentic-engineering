package workspace

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strings"
)

// ErrNotOnBranch reports a commit or branch that cannot be compared with a
// reviewed change.
var ErrNotOnBranch = errors.New("the branch or commit does not exist there")

// namedCommit is a full or abbreviated commit hash.
var namedCommit = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// FindIntegrated reports whether branch holds the whole change of a reviewed
// snapshot, and at which commit. It merges the snapshot into the branch in
// memory: a branch that has all of it gives its own tree back. Any way of
// integrating counts, a merge, a squash or a rebase, and nothing is written to
// a branch or checkout. at names an earlier commit of the branch, for a change
// that later work has rewritten; empty is the tip.
func FindIntegrated(ctx context.Context, repositoryDir, snapshot, branch, at string) (string, bool, error) {
	if err := checkObject(snapshot); err != nil {
		return "", false, err
	}
	if err := checkName(branch); err != nil {
		return "", false, err
	}
	commit, found, err := resolveBranch(ctx, repositoryDir, "refs/heads/"+branch)
	if err != nil {
		return "", false, err
	}
	if !found {
		return "", false, ErrNotOnBranch
	}
	if at != "" {
		if commit, err = commitOn(ctx, repositoryDir, at, commit); err != nil {
			return "", false, err
		}
	}
	merged, err := run(ctx, nil, "-C", repositoryDir, "merge-tree", "--write-tree", "--no-messages", commit, snapshot)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return commit, false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("compare the snapshot with the branch: %w", err)
	}
	tree, err := run(ctx, nil, "-C", repositoryDir, "rev-parse", "--verify", commit+"^{tree}")
	if err != nil {
		return "", false, fmt.Errorf("read the branch tree: %w", err)
	}
	return commit, strings.TrimSpace(merged) == strings.TrimSpace(tree), nil
}

// commitOn resolves at to a commit that tip can reach.
func commitOn(ctx context.Context, repositoryDir, at, tip string) (string, error) {
	if !namedCommit.MatchString(at) {
		return "", ErrNotOnBranch
	}
	resolved, err := run(ctx, nil, "-C", repositoryDir, "rev-parse", "--verify", "--quiet", at+"^{commit}")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", ErrNotOnBranch
	}
	if err != nil {
		return "", fmt.Errorf("resolve the commit: %w", err)
	}
	commit := strings.TrimSpace(resolved)
	_, err = run(ctx, nil, "-C", repositoryDir, "merge-base", "--is-ancestor", commit, tip)
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", ErrNotOnBranch
	}
	if err != nil {
		return "", fmt.Errorf("look for the commit on the branch: %w", err)
	}
	return commit, nil
}
