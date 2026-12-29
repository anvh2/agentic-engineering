package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type fixtureRepository struct {
	path     string
	checkout models.ExecutionRepository
}

func seedWorkspace(ctx context.Context, root string) ([]fixtureRepository, error) {
	names := []string{"engine", "console"}
	repositories := make([]fixtureRepository, 0, len(names))
	for i, name := range names {
		base := filepath.Join(root, "repositories", name)
		worktree := filepath.Join(root, "worktrees", name)
		if err := initFixtureRepository(ctx, base, name); err != nil {
			return nil, err
		}
		const branch = "fixture/courier"
		if _, err := fixtureGit(ctx, base, "", "worktree", "add", "--quiet", "-b", branch, worktree, "main"); err != nil {
			return nil, err
		}
		commit, err := fixtureGit(ctx, base, "", "rev-parse", "--verify", "main^{commit}")
		if err != nil {
			return nil, err
		}
		gitDir, err := fixtureGit(ctx, worktree, "", "rev-parse", "--absolute-git-dir")
		if err != nil {
			return nil, err
		}
		repositories = append(repositories, fixtureRepository{
			path: base,
			checkout: models.ExecutionRepository{
				RepositoryID: int64(i + 1),
				Base:         commit,
				Dir:          worktree,
				GitDir:       gitDir,
				Branch:       branch,
				StartBranch:  "main",
			},
		})
	}
	engine, console := repositories[0].checkout.Dir, repositories[1].checkout.Dir
	if err := os.Symlink(filepath.Join(console, "README.md"), filepath.Join(engine, "readme-link")); err != nil {
		return nil, err
	}
	if err := os.Symlink(console, filepath.Join(engine, "console-link")); err != nil {
		return nil, err
	}
	// Keep credential-shaped paths out of Git objects.
	for i, value := range secretSamples() {
		name := fmt.Sprintf("sample %02d %s", i, value)
		if err := os.WriteFile(filepath.Join(engine, name), []byte("synthetic redaction fixture\n"), 0o600); err != nil {
			var pathErr *os.PathError
			if errors.As(err, &pathErr) {
				err = pathErr.Err
			}
			return nil, fmt.Errorf("write synthetic sample %d: %w", i, err)
		}
	}
	return repositories, nil
}

func initFixtureRepository(ctx context.Context, dir, name string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := fixtureGit(ctx, dir, "", "init", "--quiet", "--initial-branch=main", "--object-format=sha1", "--template="); err != nil {
		return err
	}
	// Import one synthetic commit and its tracked README from a fixed stream.
	readme := "# Courier " + name + "\n"
	stream := fmt.Sprintf("commit refs/heads/main\ncommitter Context Fixture <fixture@example.invalid> 1798272000 +0000\ndata 4\nseed\nM 100644 inline README.md\ndata %d\n%s\ndone\n",
		len(readme), readme)
	if _, err := fixtureGit(ctx, dir, stream, "fast-import", "--quiet"); err != nil {
		return err
	}
	// The import records the ref and tree. Populate the main checkout's index and files.
	_, err := fixtureGit(ctx, dir, "", "read-tree", "--reset", "-u", "HEAD")
	return err
}

func fixtureGit(ctx context.Context, dir, input string, args ...string) (string, error) {
	safe := []string{"--no-optional-locks", "--no-pager", "-c", "core.hooksPath=" + os.DevNull, "-c", "core.fsmonitor=false"}
	command := exec.CommandContext(ctx, "git", append(safe, args...)...)
	command.Dir = dir
	command.Env = []string{
		"PATH=" + os.Getenv("PATH"),
		"LC_ALL=C",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOW_PROTOCOL=",
	}
	command.Stdin = strings.NewReader(input)
	out, err := command.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("git %s: %w", args[0], err)
	}
	return strings.TrimSpace(string(out)), nil
}
