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
	MaxPatchBytes = 8 << 20

	maxStderrBytes = 4 << 10
)

var (
	ErrNotRepository = errors.New("path is not the root of a Git checkout")
	ErrDirty         = errors.New("worktree has changes; preserve or resolve them before continuing")
	ErrPatchTooLarge = errors.New("change set exceeds the 8 MiB evidence limit")
	ErrBaseMissing   = errors.New("the base branch is missing")
)

type Repository struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// BaseBranch, when set, is the branch an isolated worktree starts from
	// instead of the checkout's current HEAD.
	BaseBranch string `json:"-"`
}

type Checkout struct {
	Repository Repository
	Base       string
	Dir        string
	GitDir     string
	Branch     string
	// StartBranch is the branch the worktree started from: the chosen base
	// branch, or else the branch the canonical checkout had checked out. It
	// is empty when the checkout was detached. Delivery targets it, so a
	// later branch switch in the canonical checkout does not move the
	// pull request onto a branch without the issue's base.
	StartBranch string

	objects string
}

type File struct {
	Path    string `json:"path"`
	Status  string `json:"status"`
	Added   int    `json:"added"`
	Deleted int    `json:"deleted"`
}

type Snapshot struct {
	Commit      string
	Tree        string
	Files       []File
	Patch       string
	PatchSHA256 string
}

func (s Snapshot) Changed() bool { return len(s.Files) > 0 }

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

func Create(ctx context.Context, repository Repository, label string) (Checkout, error) {
	checkout := Checkout{Repository: repository}
	base, err := startCommit(ctx, repository)
	if err != nil {
		return checkout, err
	}
	checkout.Base = base
	checkout.StartBranch = repository.BaseBranch
	if checkout.StartBranch == "" {
		if head, err := run(ctx, nil, "-C", repository.Path, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
			checkout.StartBranch = strings.TrimSpace(head)
		}
	}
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
	// Each worktree sits in a folder of its own, under the repository's
	// folder name: <root>/.worktrees/<label>-XXXX/<name>. LinkSiblings can
	// then put the issue's other worktrees beside it, so a relative path to
	// a sibling repository (../lib) resolves to that repository's issue
	// worktree, as it resolves to the sibling checkout outside the issue.
	container, err := os.MkdirTemp(parent, label+"-*")
	if err != nil {
		return checkout, fmt.Errorf("reserve worktree name: %w", err)
	}
	dir := filepath.Join(container, filepath.Base(root))
	if _, err := run(ctx, nil, "-C", repository.Path, "worktree", "add", "--detach", dir, checkout.Base); err != nil {
		_ = os.Remove(container)
		return checkout, fmt.Errorf("create isolated worktree of %s: %w", repository.Name, err)
	}
	checkout.Dir = dir
	linkCanonicalSiblings(container, root)
	gitDir, err := run(ctx, nil, "-C", dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return checkout, fmt.Errorf("locate worktree metadata: %w", err)
	}
	checkout.GitDir = strings.TrimSpace(gitDir)
	return checkout, nil
}

// ValidBranch reports whether name is a branch name Antra accepts as an
// issue's base branch.
func ValidBranch(name string) bool { return checkName(name) == nil }

// startCommit is the commit an isolated worktree starts from: the repository's
// base branch when one is set, looked up locally and then as origin's
// remote-tracking branch, or else its current HEAD.
func startCommit(ctx context.Context, repository Repository) (string, error) {
	if repository.BaseBranch == "" {
		head, err := run(ctx, nil, "-C", repository.Path, "rev-parse", "--verify", "HEAD^{commit}")
		if err != nil {
			return "", fmt.Errorf("repository %s has no commit to start from: %w", repository.Name, err)
		}
		return strings.TrimSpace(head), nil
	}
	if err := checkName(repository.BaseBranch); err != nil {
		return "", err
	}
	for _, ref := range []string{"refs/heads/" + repository.BaseBranch, "refs/remotes/origin/" + repository.BaseBranch} {
		commit, err := run(ctx, nil, "-C", repository.Path, "rev-parse", "--verify", "--quiet", ref+"^{commit}")
		if err == nil && strings.TrimSpace(commit) != "" {
			return strings.TrimSpace(commit), nil
		}
	}
	return "", fmt.Errorf("%w: repository %s has no branch %s or origin/%s; fetch it or choose another base branch",
		ErrBaseMissing, repository.Name, repository.BaseBranch, repository.BaseBranch)
}

const worktreesExclude = "/.worktrees/"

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

func Discard(ctx context.Context, checkout Checkout) error {
	if _, err := run(ctx, nil, "-C", checkout.Repository.Path, "worktree", "remove", checkout.Dir); err != nil {
		return err
	}
	return removeContainer(checkout.Dir)
}

// LinkSiblings puts a link to each of an issue's other worktrees beside
// every worktree, under the other repository's folder name, when the two
// canonical checkouts share a parent folder. A relative reference such as
// a Go replace or an npm file: dependency on ../lib then reaches lib's
// issue worktree. Links that would hide a real file are not made.
func LinkSiblings(checkouts []Checkout) error {
	var errs []error
	for _, c := range checkouts {
		container := filepath.Dir(c.Dir)
		if c.Dir == c.Repository.Path || filepath.Base(container) == ".worktrees" {
			continue // the canonical checkout, or a worktree from before containers
		}
		for _, other := range checkouts {
			if other.Dir == c.Dir || filepath.Dir(other.Repository.Path) != filepath.Dir(c.Repository.Path) {
				continue
			}
			link := filepath.Join(container, filepath.Base(other.Repository.Path))
			if link == c.Dir {
				continue
			}
			if target, err := os.Readlink(link); err == nil && target == other.Dir {
				continue
			} else if err == nil && target == other.Repository.Path {
				// A link to the sibling's canonical checkout from Create; the
				// sibling is in this issue, so its worktree takes over.
				if err := os.Remove(link); err != nil {
					errs = append(errs, fmt.Errorf("replace the link to %s beside %s: %w", other.Repository.Name, c.Repository.Name, err))
					continue
				}
			}
			if _, err := os.Lstat(link); err == nil {
				continue
			}
			if err := os.Symlink(other.Dir, link); err != nil {
				errs = append(errs, fmt.Errorf("link %s beside %s: %w", other.Repository.Name, c.Repository.Name, err))
			}
		}
	}
	return errors.Join(errs...)
}

// removeContainer removes the folder that held a removed worktree, with the
// sibling links in it. It removes only symlinks, never a file or a folder.
func removeContainer(dir string) error {
	container := filepath.Dir(dir)
	if filepath.Base(container) == ".worktrees" {
		return nil
	}
	entries, err := os.ReadDir(container)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type()&os.ModeSymlink == 0 {
			return nil
		}
	}
	for _, entry := range entries {
		if err := os.Remove(filepath.Join(container, entry.Name())); err != nil {
			return err
		}
	}
	return os.Remove(container)
}

// Uncommitted lists the tracked files that differ from HEAD in a canonical
// checkout. An isolated worktree starts from a commit, so these changes are
// not part of it.
func Uncommitted(ctx context.Context, path string) ([]string, error) {
	out, err := run(ctx, nil, "-C", path, "status", "--porcelain=v1", "-z", "--untracked-files=no", "--ignore-submodules=dirty",
		"--", ".", ":(exclude,top,glob).worktrees/**")
	if err != nil {
		return nil, fmt.Errorf("inspect canonical checkout: %w", err)
	}
	var files []string
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		record := records[i]
		if len(record) < 4 {
			continue
		}
		files = append(files, record[3:])
		if record[0] == 'R' || record[0] == 'C' {
			i++ // the rename's source path follows
		}
	}
	return files, nil
}

// Retire removes an isolated worktree once its change has been delivered.
// It removes the worktree only when the files Git would record there are
// exactly the reviewed snapshot (ignored files such as installed
// dependencies do not count), so no work is lost: anything else returns
// ErrDirty and keeps the worktree. A worktree that is already gone is not an
// error. The snapshot commit stays reachable through its evidence ref.
func Retire(ctx context.Context, checkout Checkout, snapshot string) error {
	if checkout.Dir == "" || checkout.Dir == checkout.Repository.Path {
		return errors.New("only an isolated worktree can be retired")
	}
	if _, err := os.Stat(checkout.Dir); errors.Is(err, os.ErrNotExist) {
		if _, err := run(ctx, nil, "-C", checkout.Repository.Path, "worktree", "prune"); err != nil {
			return err
		}
		return removeContainer(checkout.Dir)
	}
	if snapshot == "" {
		snapshot = checkout.Base
	}
	want, err := run(ctx, nil, "-C", checkout.Repository.Path, "rev-parse", "--verify", snapshot+"^{tree}")
	if err != nil {
		return fmt.Errorf("resolve reviewed snapshot: %w", err)
	}
	tree, err := checkout.Tree(ctx)
	if err != nil {
		return err
	}
	if tree != strings.TrimSpace(want) {
		return ErrDirty
	}
	if _, err := run(ctx, nil, "-C", checkout.Repository.Path, "worktree", "remove", "--force", checkout.Dir); err != nil {
		return err
	}
	return removeContainer(checkout.Dir)
}

func (c Checkout) git(ctx context.Context, env map[string]string, args ...string) (string, error) {
	env, args = c.command(env, args)
	return run(ctx, env, args...)
}

func (c Checkout) gitTo(ctx context.Context, env map[string]string, stdout io.Writer, args ...string) error {
	env, args = c.command(env, args)
	return runTo(ctx, env, stdout, args...)
}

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

func (c Checkout) Tree(ctx context.Context) (string, error) {
	directory, err := os.MkdirTemp("", "ae-index-*")
	if err != nil {
		return "", fmt.Errorf("create snapshot index: %w", err)
	}
	defer func() { _ = os.RemoveAll(directory) }()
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
		"GIT_AUTHOR_NAME": "Antra", "GIT_AUTHOR_EMAIL": "runtime@localhost",
		"GIT_COMMITTER_NAME": "Antra", "GIT_COMMITTER_EMAIL": "runtime@localhost",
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
		return -1
	}
	return n
}

// cappedBuffer holds a command's output up to limit. The buffer is a named
// field, not embedded: an embedded bytes.Buffer promotes ReadFrom, and
// io.Copy (used by os/exec) would then bypass Write and the limit.
// A truncating buffer keeps the first limit bytes and drops the rest without
// failing the command; a strict one refuses the write and marks the overflow.
type cappedBuffer struct {
	buf      bytes.Buffer
	limit    int
	truncate bool
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) <= b.limit {
		return b.buf.Write(p)
	}
	b.overflow = true
	if !b.truncate {
		return 0, ErrPatchTooLarge
	}
	if room := b.limit - b.buf.Len(); room > 0 {
		b.buf.Write(p[:room])
	}
	return len(p), nil
}

func (b *cappedBuffer) String() string { return b.buf.String() }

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

func runTo(ctx context.Context, env map[string]string, stdout io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, CommandTimeout())
	defer cancel()
	cmd := gitCommand(ctx, env, args)
	stderr := &cappedBuffer{limit: maxStderrBytes, truncate: true}
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("git: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// gitCommand builds a git process with hooks and fsmonitor off and only the
// filtered environment. GIT_OPTIONAL_LOCKS=0 stops `git status` from refreshing
// the index, so looking at a checkout a person or an agent is using never
// writes to it or makes their own git command fail on its index lock.
func gitCommand(ctx context.Context, env map[string]string, args []string) *exec.Cmd {
	safe := []string{"--no-pager", "-c", "core.hooksPath=/dev/null", "-c", "core.fsmonitor=false"}
	cmd := exec.CommandContext(ctx, "git", append(safe, args...)...)
	extra := map[string]string{"GIT_TERMINAL_PROMPT": "0", "GIT_OPTIONAL_LOCKS": "0"}
	for key, value := range env {
		extra[key] = value
	}
	cmd.Env = agent.CleanEnv(extra)
	return cmd
}

func Current(ctx context.Context) (string, error) {
	return run(ctx, nil, "rev-parse", "--show-toplevel")
}
