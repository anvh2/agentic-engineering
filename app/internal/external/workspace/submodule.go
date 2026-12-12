package workspace

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// Git compares a submodule by running "git status" inside it, under the
// configuration in the submodule's own metadata. A participant can write that
// metadata, and configuration names programs to run. So no command here lets
// Git compare a submodule: its commit is read and recorded explicitly, and its
// files are compared under the metadata of the checkout that contains it.

// submodule is one submodule entry of an index.
type submodule struct {
	path   string // slash-separated, relative to the worktree root
	commit string
}

// submodules lists the submodule entries of the index env selects.
func (c Checkout) submodules(ctx context.Context, env map[string]string) ([]submodule, error) {
	return c.listSubmodules(ctx, env, "-C", c.Dir, "ls-files", "--stage", "-z", "--full-name", "--", ":/")
}

// submodulesOf lists the submodule entries of a commit.
func (c Checkout) submodulesOf(ctx context.Context, commit string) ([]submodule, error) {
	return c.listSubmodules(ctx, nil, "ls-tree", "-r", "-z", "--full-tree", commit)
}

func (c Checkout) listSubmodules(ctx context.Context, env map[string]string, args ...string) ([]submodule, error) {
	entries := &submoduleEntries{}
	if err := c.gitTo(ctx, env, entries, args...); err != nil {
		return nil, fmt.Errorf("list submodules: %w", err)
	}
	return entries.found, nil
}

// submoduleEntries keeps the submodule records of "ls-files --stage -z" or
// "ls-tree -r -z" and drops the rest, so the number of files does not matter.
type submoduleEntries struct {
	partial []byte
	found   []submodule
}

func (e *submoduleEntries) Write(p []byte) (int, error) {
	e.partial = append(e.partial, p...)
	for {
		record, rest, ok := bytes.Cut(e.partial, []byte{0})
		if !ok {
			return len(p), nil
		}
		// <mode> <object> <stage>\t<path>, or <mode> commit <object>\t<path>
		if entry, ok := bytes.CutPrefix(record, []byte("160000 ")); ok {
			info, path, _ := strings.Cut(string(entry), "\t")
			info = strings.TrimPrefix(info, "commit ")
			commit, _, _ := strings.Cut(info, " ")
			e.found = append(e.found, submodule{path: path, commit: commit})
		}
		e.partial = rest
	}
}

// populated reports whether a submodule directory holds a repository. Git
// leaves the directory empty until the submodule is initialized.
func (c Checkout) populated(m submodule) (bool, error) {
	_, err := os.Lstat(filepath.Join(c.Dir, filepath.FromSlash(m.path), ".git"))
	if err == nil {
		return true, nil
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return false, nil
	}
	return false, fmt.Errorf("inspect submodule %s: %w", m.path, err)
}

// inSubmodule runs a Git command that only reads the metadata of the submodule
// at dir. Without metadata there, Git must not answer for the repository around
// it.
func inSubmodule(ctx context.Context, dir string, args ...string) (string, error) {
	out, err := run(ctx, map[string]string{"GIT_CEILING_DIRECTORIES": filepath.Dir(dir)}, append([]string{"-C", dir}, args...)...)
	return strings.TrimSpace(out), err
}

// recordSubmodules puts the commit each populated submodule is at into the
// index env selects. It returns the pathspecs that keep "git add" away from
// every submodule that is still a directory.
func (c Checkout) recordSubmodules(ctx context.Context, env map[string]string) ([]string, error) {
	entries, err := c.submodules(ctx, env)
	if err != nil {
		return nil, err
	}
	var exclude []string
	for _, m := range entries {
		dir := filepath.Join(c.Dir, filepath.FromSlash(m.path))
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() {
			continue // removed or replaced by a file: an ordinary change
		}
		exclude = append(exclude, ":(top,exclude,literal)"+m.path)
		ok, err := c.populated(m)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		head, err := inSubmodule(ctx, dir, "rev-parse", "--verify", "HEAD^{commit}")
		if err != nil {
			return nil, fmt.Errorf("read the commit of submodule %s: %w", m.path, err)
		}
		if head == m.commit {
			continue
		}
		if _, err := c.git(ctx, env, "update-index", "--cacheinfo", "160000,"+head+","+m.path); err != nil {
			return nil, fmt.Errorf("record submodule %s: %w", m.path, err)
		}
	}
	return exclude, nil
}

// verifySubmodules checks that the files of every populated submodule are
// those of the commit that the given commit records for it, and the same for
// the submodules inside it.
func (c Checkout) verifySubmodules(ctx context.Context, commit string) error {
	entries, err := c.submodulesOf(ctx, commit)
	if err != nil {
		return err
	}
	for _, m := range entries {
		ok, err := c.populated(m)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		dir := filepath.Join(c.Dir, filepath.FromSlash(m.path))
		objects, err := inSubmodule(ctx, dir, "rev-parse", "--path-format=absolute", "--git-path", "objects")
		if err != nil {
			return fmt.Errorf("locate the objects of submodule %s: %w", m.path, err)
		}
		// Only object data is taken from the submodule.
		content := Checkout{GitDir: c.GitDir, Dir: dir, Base: m.commit, objects: objects}
		expected, err := content.git(ctx, nil, "rev-parse", "--verify", m.commit+"^{tree}")
		if err != nil {
			return fmt.Errorf("%w: submodule %s does not hold its recorded commit", ErrDirty, m.path)
		}
		actual, err := content.Tree(ctx)
		if err != nil {
			return fmt.Errorf("inspect submodule %s: %w", m.path, err)
		}
		if actual != strings.TrimSpace(expected) {
			return ErrDirty
		}
		// The tree holds only the commit of a submodule, not its files.
		if err := content.verifySubmodules(ctx, m.commit); err != nil {
			return fmt.Errorf("inside submodule %s: %w", m.path, err)
		}
	}
	return nil
}
