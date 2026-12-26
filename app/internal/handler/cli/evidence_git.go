package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// checkout is what the agent's working directory says about the work it
// verifies: the repository root, the commit at HEAD and whether the tree has
// uncommitted changes. It is read on the client side, in the checkout the
// agent works in, which is a worktree of the repository and not its path.
type checkout struct {
	Root   string
	Commit string
	Dirty  bool
}

// gitIn runs a read-only git command in dir. Hooks and the file system
// monitor are off and git never prompts or refreshes the index, so looking at
// the checkout changes nothing in it.
func gitIn(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "--no-pager", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}, args...)...)
	command.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0")
	var stdout, stderr bytes.Buffer
	command.Stdout, command.Stderr = &stdout, &stderr
	if err := command.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

// readCheckout reads the repository root, HEAD and the dirty flag of the
// checkout at dir. A worktree maps to its repository through the common git
// directory, so a checkout under .worktrees/ names the repository it belongs
// to. A repository whose common directory is not named .git (a bare
// repository, a submodule) is its own root.
func readCheckout(ctx context.Context, dir string) (checkout, error) {
	top, err := gitIn(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return checkout{}, failure(CodeUsage, "the working directory is not in a git checkout: "+dir)
	}
	root := top
	if common, err := gitIn(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil && filepath.Base(common) == ".git" {
		root = filepath.Dir(common)
	}
	head, err := gitIn(ctx, dir, "rev-parse", "HEAD")
	if err != nil {
		return checkout{}, failure(CodeUsage, "the checkout has no commit at HEAD yet; commit before recording evidence")
	}
	status, err := gitIn(ctx, dir, "status", "--porcelain")
	if err != nil {
		return checkout{}, failure(CodeInternal, "read the checkout status: "+err.Error())
	}
	return checkout{Root: root, Commit: strings.ToLower(head), Dirty: status != ""}, nil
}

// repositoryOf returns the name of the repository, among the project's, that
// the checkout belongs to. Paths are compared after symbolic links resolve.
func repositoryOf(root string, repositories []RepositoryView) (string, *Error) {
	want := realPath(root)
	for _, repository := range repositories {
		if realPath(repository.LocalPath) == want {
			return repository.Name, nil
		}
	}
	names := make([]string, len(repositories))
	for i, repository := range repositories {
		names[i] = repository.Name
	}
	return "", failure(CodeInvalid, fmt.Sprintf("the checkout of %s is not a repository of the project (%s); run the command in one of them or pass --repository", root, strings.Join(names, ", ")))
}

func realPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	return filepath.Clean(path)
}
