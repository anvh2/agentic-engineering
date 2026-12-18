package workspace

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

var (
	ErrAlreadyRepository = errors.New("the folder is already inside a Git repository")
	ErrHasCommits        = errors.New("the repository already has commits")
)

// Initialize runs git init in an existing folder that is not inside any Git
// checkout, so a non-Git project folder can be linked. It commits nothing:
// what goes into the first commit is the Owner's decision (see
// CommitInitial). It returns the repository root and how many files a first
// commit would record, which is what Git would add with .gitignore applied.
func Initialize(ctx context.Context, path string) (string, int, error) {
	if !filepath.IsAbs(path) {
		return "", 0, fmt.Errorf("%w: %q is not an absolute path", ErrNotRepository, path)
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", 0, fmt.Errorf("%s does not exist: %w", path, err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", 0, err
	}
	if !info.IsDir() {
		return "", 0, fmt.Errorf("%s is not a folder", path)
	}
	if top, err := run(ctx, nil, "-C", root, "rev-parse", "--show-toplevel"); err == nil {
		return "", 0, fmt.Errorf("%w: %s", ErrAlreadyRepository, strings.TrimSpace(top))
	}
	if _, err := run(ctx, nil, "-C", root, "init", "--quiet"); err != nil {
		return "", 0, fmt.Errorf("initialize Git in %s: %w", root, err)
	}
	files, err := untrackedFiles(ctx, root)
	if err != nil {
		return "", 0, err
	}
	return root, files, nil
}

// CommitInitial records every file Git does not ignore in the first commit of
// a repository that has none yet, so agents have a commit to start their
// worktrees from. It refuses a repository that already has commits.
func CommitInitial(ctx context.Context, root, message string) (string, error) {
	if _, err := run(ctx, nil, "-C", root, "rev-parse", "--verify", "--quiet", "HEAD^{commit}"); err == nil {
		return "", ErrHasCommits
	}
	if _, err := run(ctx, nil, "-C", root, "add", "--all"); err != nil {
		return "", fmt.Errorf("stage the files of %s: %w", root, err)
	}
	if _, err := run(ctx, nil, "-C", root, "commit", "--quiet", "--allow-empty", "-m", message); err != nil {
		return "", fmt.Errorf("record the first commit of %s (set user.name and user.email with git config if Git asks for an identity): %w", root, err)
	}
	head, err := run(ctx, nil, "-C", root, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(head), nil
}

func untrackedFiles(ctx context.Context, root string) (int, error) {
	out, err := run(ctx, nil, "-C", root, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return 0, fmt.Errorf("list the files of %s: %w", root, err)
	}
	return strings.Count(out, "\x00"), nil
}
