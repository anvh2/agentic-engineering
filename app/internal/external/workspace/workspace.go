// Package workspace prepares the isolated Git worktree of an issue and captures
// what actually changed in it.
//
// Participants can write anything inside their worktree, including its .git
// file, .gitattributes and hook directories. Every Git command issued here
// therefore names the repository metadata recorded at creation and disables
// hooks, so worktree content never makes the application run a program. Git
// would otherwise also obey the configuration of a submodule it inspects, so
// submodules are handled here: see submodule.go.
package workspace

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

const (
	// MaxPatchBytes bounds one repository's captured patch.
	MaxPatchBytes = 8 << 20

	maxStderrBytes = 4 << 10
)

var (
	// ErrNotRepository means the path is not the root of a Git checkout.
	ErrNotRepository = errors.New("path is not the root of a Git checkout")
	// ErrDirty means a checkout has uncommitted or untracked changes.
	ErrDirty = errors.New("worktree has changes; preserve or resolve them before continuing")
	// ErrPatchTooLarge means a change set exceeds MaxPatchBytes.
	ErrPatchTooLarge = errors.New("change set exceeds the 8 MiB evidence limit")
)

// Repository is one repository linked to a project.
type Repository struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
}

// Checkout is a worktree this application created.
type Checkout struct {
	Repository Repository
	Base       string // commit the worktree started from
	Dir        string
	GitDir     string // the worktree's metadata directory, recorded at creation
	Branch     string // symbolic HEAD at binding, empty for a detached worktree

	objects string // a further object directory to read, when Dir is a submodule
}

// File is one changed file. Added and Deleted are -1 for binary files.
type File struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

// Snapshot is the complete content of a worktree relative to its base,
// including new files and any commits the participant made.
type Snapshot struct {
	Commit      string // a commit on Base holding the content; retained by an evidence ref
	Tree        string
	Files       []File
	Patch       string
	PatchSHA256 string
}

// Changed reports whether the worktree differs from its base.
func (s Snapshot) Changed() bool { return len(s.Files) > 0 }

// Resolve returns the canonical root of the repository at path. A leading "~/"
// is expanded.
func Resolve(ctx context.Context, path string) (string, error) {
	path = strings.TrimSpace(path)
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		path = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%w: %q is not an absolute path", ErrNotRepository, path)
	}
	absolute, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", fmt.Errorf("%w: %s does not exist", ErrNotRepository, path)
	}
	output, err := run(ctx, nil, "-C", absolute, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrNotRepository, path, err)
	}
	root, err := filepath.EvalSymlinks(strings.TrimSpace(output))
	if err != nil {
		return "", fmt.Errorf("%w: %s: %w", ErrNotRepository, path, err)
	}
	if root != absolute {
		return "", fmt.Errorf("%w: select the repository root instead of %s", ErrNotRepository, path)
	}
	return absolute, nil
}

// Create adds a detached worktree of the repository's current HEAD under its
// .worktrees directory. repository.Path must come from Resolve.
func Create(ctx context.Context, repository Repository, label string) (Checkout, error) {
	checkout := Checkout{Repository: repository}
	head, err := run(ctx, nil, "-C", repository.Path, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return checkout, fmt.Errorf("repository %s has no commit to start from: %w", repository.Name, err)
	}
	checkout.Base = strings.TrimSpace(head)
	common, err := run(ctx, nil, "-C", repository.Path, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return checkout, fmt.Errorf("locate canonical repository metadata: %w", err)
	}
	root := repository.Path
	if gitDir := strings.TrimSpace(common); filepath.Base(gitDir) == ".git" {
		root = filepath.Dir(gitDir)
	}
	parent := filepath.Join(root, ".worktrees")
	if err := os.MkdirAll(parent, 0700); err != nil {
		return checkout, fmt.Errorf("create worktree directory: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(parent)
	if err != nil {
		return checkout, fmt.Errorf("resolve worktree directory: %w", err)
	}
	if resolved != parent {
		return checkout, errors.New("worktree directory resolves outside its canonical path")
	}
	if err := ignoreWorktrees(ctx, root); err != nil {
		return checkout, err
	}
	// Reserve a unique name; git creates the directory itself.
	dir, err := os.MkdirTemp(parent, label+"-*")
	if err != nil {
		return checkout, fmt.Errorf("reserve worktree name: %w", err)
	}
	if err := os.Remove(dir); err != nil {
		return checkout, fmt.Errorf("reserve worktree name: %w", err)
	}
	if _, err := run(ctx, nil, "-C", repository.Path, "worktree", "add", "--detach", dir, checkout.Base); err != nil {
		return checkout, fmt.Errorf("create isolated worktree of %s: %w", repository.Name, err)
	}
	checkout.Dir = dir
	gitDir, err := run(ctx, nil, "-C", dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return checkout, fmt.Errorf("locate worktree metadata: %w", err)
	}
	checkout.GitDir = strings.TrimSpace(gitDir)
	return checkout, nil
}

// worktreesExclude is the line that keeps the worktree directory out of the
// canonical checkout's status.
const worktreesExclude = "/.worktrees/"

// ignoreWorktrees keeps .worktrees out of the status of the canonical checkout
// without touching a tracked file: unless Git already ignores it, the line goes
// into the repository's local exclude file, which is never committed.
func ignoreWorktrees(ctx context.Context, root string) error {
	if _, err := run(ctx, nil, "-C", root, "check-ignore", "-q", "--", ".worktrees/probe"); err == nil {
		return nil
	}
	located, err := run(ctx, nil, "-C", root, "rev-parse", "--path-format=absolute", "--git-path", "info/exclude")
	if err != nil {
		return fmt.Errorf("locate the local exclude file: %w", err)
	}
	file := strings.TrimSpace(located)
	current, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read the local exclude file: %w", err)
	}
	if slices.Contains(strings.Split(string(current), "\n"), worktreesExclude) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return fmt.Errorf("create the local exclude directory: %w", err)
	}
	line := worktreesExclude + "\n"
	if len(current) > 0 && !strings.HasSuffix(string(current), "\n") {
		line = "\n" + line
	}
	out, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open the local exclude file: %w", err)
	}
	_, err = out.WriteString(line)
	if err != nil {
		_ = out.Close()
		return fmt.Errorf("write the local exclude file: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("write the local exclude file: %w", err)
	}
	return nil
}

// BindCurrent selects the exact clean checkout requested by the Director.
func BindCurrent(ctx context.Context, repository Repository) (Checkout, error) {
	gitDir, err := run(ctx, nil, "-C", repository.Path, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return Checkout{}, err
	}
	checkout := Checkout{
		Repository: repository,
		Dir:        repository.Path,
		GitDir:     strings.TrimSpace(gitDir),
	}
	if err := checkout.VerifyClean(ctx); err != nil {
		return Checkout{}, fmt.Errorf("current checkout must start clean: %w", err)
	}
	head, err := checkout.git(ctx, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return Checkout{}, err
	}
	checkout.Base = strings.TrimSpace(head)
	branch, err := checkout.git(ctx, nil, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return Checkout{}, err
	}
	checkout.Branch = strings.TrimSpace(branch)
	if checkout.Branch == "HEAD" {
		checkout.Branch = ""
	}
	return checkout, nil
}

// VerifyNoCommits reports a commit or branch switch since the checkout was bound.
func (c Checkout) VerifyNoCommits(ctx context.Context) error {
	head, err := c.Head(ctx)
	if err != nil {
		return err
	}
	if head != c.Base+" "+cmp.Or(c.Branch, "HEAD") {
		return errors.New("checkout HEAD or branch changed under NO_COMMITS policy")
	}
	return nil
}

// Head names the commit and the branch the checkout is on.
func (c Checkout) Head(ctx context.Context) (string, error) {
	commit, err := c.git(ctx, nil, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", fmt.Errorf("read checkout HEAD: %w", err)
	}
	branch, err := c.git(ctx, nil, "rev-parse", "--symbolic-full-name", "HEAD")
	if err != nil {
		return "", fmt.Errorf("read checkout branch: %w", err)
	}
	return strings.TrimSpace(commit) + " " + strings.TrimSpace(branch), nil
}

// ChangedSince lists the files whose content differs from a captured tree. It
// is empty when the worktree still holds exactly that content.
func (c Checkout) ChangedSince(ctx context.Context, tree string) ([]string, error) {
	current, err := c.Tree(ctx)
	if err != nil || current == tree {
		return nil, err
	}
	names, err := c.git(ctx, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=none", "--name-only", "-z", tree, current, "--")
	if err != nil {
		return nil, fmt.Errorf("list files changed since the snapshot: %w", err)
	}
	return strings.Split(strings.TrimSuffix(names, "\x00"), "\x00"), nil
}

// VerifyBinding checks the immutable local identity before any resumed turn.
func (c Checkout) VerifyBinding(ctx context.Context) error {
	dir, err := Resolve(ctx, c.Dir)
	if err != nil {
		return err
	}
	if dir != c.Dir {
		return errors.New("bound worktree resolves to a different path")
	}
	gitDir, err := run(ctx, nil, "-C", c.Dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return err
	}
	if strings.TrimSpace(gitDir) != c.GitDir {
		return errors.New("bound worktree Git metadata changed")
	}
	return nil
}

// Discard removes a worktree that holds no work. Git refuses when it has
// changes, and that refusal is returned so the files stay for inspection.
func Discard(ctx context.Context, checkout Checkout) error {
	_, err := run(ctx, nil, "-C", checkout.Repository.Path, "worktree", "remove", checkout.Dir)
	return err
}

func (c Checkout) git(ctx context.Context, env map[string]string, args ...string) (string, error) {
	env, args = c.command(env, args)
	return run(ctx, env, args...)
}

func (c Checkout) gitTo(ctx context.Context, env map[string]string, stdout io.Writer, args ...string) error {
	env, args = c.command(env, args)
	return runTo(ctx, env, stdout, args...)
}

// command completes a Git command that uses the checkout's own metadata.
func (c Checkout) command(env map[string]string, args []string) (map[string]string, []string) {
	if c.objects != "" {
		env = maps.Clone(env)
		if env == nil {
			env = map[string]string{}
		}
		env["GIT_ALTERNATE_OBJECT_DIRECTORIES"] = c.objects
	}
	return env, append([]string{"--git-dir=" + c.GitDir, "--work-tree=" + c.Dir}, args...)
}

// Tree stores the worktree's current content and returns its tree id. It uses a
// private index, so the participant's index state (including assume-unchanged
// flags) cannot hide a change.
func (c Checkout) Tree(ctx context.Context) (string, error) {
	directory, err := os.MkdirTemp("", "ae-index-*")
	if err != nil {
		return "", fmt.Errorf("create snapshot index: %w", err)
	}
	defer func() { _ = os.RemoveAll(directory) }() // Best effort: a stray temp index is harmless.
	env := map[string]string{"GIT_INDEX_FILE": filepath.Join(directory, "index")}
	if _, err := c.git(ctx, env, "read-tree", c.Base); err != nil {
		return "", fmt.Errorf("read base tree: %w", err)
	}
	submodules, err := c.recordSubmodules(ctx, env)
	if err != nil {
		return "", fmt.Errorf("index submodules: %w", err)
	}
	if _, err := c.git(ctx, env, append([]string{"-C", c.Dir, "add", "--all", "--", "."}, submodules...)...); err != nil {
		return "", fmt.Errorf("index worktree: %w", err)
	}
	// The native harness's own bookkeeping and linked worktrees are never part of
	// a change set, so those paths return to their base state. Excluding them in
	// "git add" fails when the repository ignores them.
	if _, err := c.git(ctx, env, "-C", c.Dir, "reset", "--quiet", c.Base, "--",
		":(top,glob)**/.claude/.cc-writes/**", ":(top,glob)**/.claude/settings.local.json", ":(top,glob).worktrees/**"); err != nil {
		return "", fmt.Errorf("exclude harness files: %w", err)
	}
	tree, err := c.git(ctx, env, "write-tree")
	if err != nil {
		return "", fmt.Errorf("write worktree tree: %w", err)
	}
	return strings.TrimSpace(tree), nil
}

// Capture records the worktree's content as a commit and its patch.
func (c Checkout) Capture(ctx context.Context, message string) (Snapshot, error) {
	var snapshot Snapshot
	tree, err := c.Tree(ctx)
	if err != nil {
		return snapshot, err
	}
	snapshot.Tree = tree
	baseTree, err := c.git(ctx, nil, "rev-parse", "--verify", c.Base+"^{tree}")
	if err != nil {
		return snapshot, fmt.Errorf("resolve snapshot base tree: %w", err)
	}
	if tree == strings.TrimSpace(baseTree) {
		snapshot.Commit = c.Base
		return snapshot, nil
	}
	identity := map[string]string{
		"GIT_AUTHOR_NAME": "Agentic Engineering", "GIT_AUTHOR_EMAIL": "runtime@localhost",
		"GIT_COMMITTER_NAME": "Agentic Engineering", "GIT_COMMITTER_EMAIL": "runtime@localhost",
	}
	commit, err := c.git(ctx, identity, "commit-tree", "--no-gpg-sign", tree, "-p", c.Base, "-m", message)
	if err != nil {
		return snapshot, fmt.Errorf("record snapshot commit: %w", err)
	}
	snapshot.Commit = strings.TrimSpace(commit)
	diff := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "--ignore-submodules=none"}
	diffArgs := func(extra ...string) []string {
		args := append(append([]string{}, diff...), extra...)
		return append(args, c.Base, snapshot.Commit, "--")
	}
	status, err := c.git(ctx, nil, diffArgs("--name-status", "-z")...)
	if err != nil {
		return snapshot, fmt.Errorf("list changed files: %w", err)
	}
	counts, err := c.git(ctx, nil, diffArgs("--numstat", "-z")...)
	if err != nil {
		return snapshot, fmt.Errorf("count changed lines: %w", err)
	}
	snapshot.Files = parseFiles(status, counts)
	snapshot.Patch, err = c.git(ctx, nil, patchArgs(c.Base, snapshot.Commit)...)
	if err != nil {
		return snapshot, fmt.Errorf("capture patch: %w", err)
	}
	sum := sha256.Sum256([]byte(snapshot.Patch))
	snapshot.PatchSHA256 = hex.EncodeToString(sum[:])
	ref := "refs/agentic-engineering/evidence/" + snapshot.Commit
	if _, err := c.git(ctx, nil, "update-ref", ref, snapshot.Commit); err != nil {
		return Snapshot{}, fmt.Errorf("retain snapshot evidence: %w", err)
	}
	return snapshot, nil
}

// VerifyClean reports uncommitted or untracked changes.
func (c Checkout) VerifyClean(ctx context.Context) error {
	status, err := c.git(ctx, nil, "-C", c.Dir, "status", "--porcelain=v1", "-z", "--untracked-files=all", "--ignore-submodules=dirty", "--", ".", ":(exclude,top,glob).worktrees/**")
	if err != nil {
		return fmt.Errorf("inspect worktree: %w", err)
	}
	if status != "" {
		return ErrDirty
	}
	return c.verifySubmodules(ctx, "HEAD")
}

func parseFiles(status, counts string) []File {
	type lines struct{ added, deleted int }
	byPath := map[string]lines{}
	for _, record := range strings.Split(counts, "\x00") {
		fields := strings.SplitN(record, "\t", 3)
		if len(fields) != 3 {
			continue
		}
		byPath[fields[2]] = lines{lineCount(fields[0]), lineCount(fields[1])}
	}
	files := []File{}
	fields := strings.Split(status, "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		path := fields[i+1]
		files = append(files, File{
			Path:    path,
			Status:  fields[i],
			Added:   byPath[path].added,
			Deleted: byPath[path].deleted,
		})
	}
	return files
}

func lineCount(field string) int {
	n, err := strconv.Atoi(field)
	if err != nil {
		return -1 // Git prints "-" for binary content.
	}
	return n
}

type cappedBuffer struct {
	bytes.Buffer
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.Len()+len(p) > b.limit {
		b.overflow = true
		return 0, ErrPatchTooLarge
	}
	return b.Buffer.Write(p)
}

func run(ctx context.Context, env map[string]string, args ...string) (string, error) {
	stdout := &cappedBuffer{limit: MaxPatchBytes}
	err := runTo(ctx, env, stdout, args...)
	if stdout.overflow {
		return "", ErrPatchTooLarge
	}
	if err != nil {
		return "", err
	}
	return stdout.String(), nil
}

// runTo runs one Git command and streams its output to stdout.
func runTo(ctx context.Context, env map[string]string, stdout io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, CommandTimeout())
	defer cancel()
	safe := []string{"--no-pager", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}
	cmd := exec.CommandContext(ctx, "git", append(safe, args...)...)
	extra := map[string]string{"GIT_TERMINAL_PROMPT": "0"}
	for key, value := range env {
		extra[key] = value
	}
	cmd.Env = agent.CleanEnv(extra)
	stderr := &cappedBuffer{limit: maxStderrBytes}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Current returns the root of the process's current repository.
func Current(ctx context.Context) (string, error) {
	return run(ctx, nil, "rev-parse", "--show-toplevel")
}
