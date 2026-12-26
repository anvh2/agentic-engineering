package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type MachineTool struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

func (h *HarnessConsole) DetectProjectTools() []MachineTool {
	names := []string{"git", "gcloud", "kubectl", "psql", "gh", "docker", "terraform"}
	result := make([]MachineTool, 0, len(names))
	for _, name := range names {
		path, err := exec.LookPath(name)
		if err != nil {
			path = ""
		}
		result = append(result, MachineTool{Name: name, Path: path})
	}
	return result
}

// FolderScan is what linking a folder found. Repositories are the Git
// repository roots in it. When it holds none and sits inside a repository,
// Enclosing names that repository's root. Skipped lists folders that could not
// be read or are not usable repositories, and Truncated says the scan stopped
// at its entry or time limit, so the list may be incomplete.
type FolderScan struct {
	Repositories []string `json:"repositories"`
	Enclosing    string   `json:"enclosing"`
	Skipped      []string `json:"skipped"`
	Truncated    bool     `json:"truncated"`
	// Uncommitted are found repositories with no commit yet, such as one
	// whose first commit failed: agents cannot start an issue there until
	// it has one.
	Uncommitted []GitInit `json:"uncommitted"`
}

// GitInit is the result of initializing Git in a folder: its root and how
// many files a first commit would record.
type GitInit struct {
	Root  string `json:"root"`
	Files int    `json:"files"`
	// Excluded names files that look like secrets; the first commit leaves
	// them out.
	Excluded []string `json:"excluded"`
}

var errNoEnclosingRepository = errors.New("the folder is not inside a Git repository")

const (
	scanEntryLimit = 100000
	// nestedDepth is how many folder levels below a repository's root the
	// scan looks for another repository kept inside it.
	nestedDepth   = 3
	scanTimeLimit = 30 * time.Second
)

func (h *HarnessConsole) ScanProjectFolder(path string) (FolderScan, error) {
	ctx, err := h.session.get()
	if err != nil {
		return FolderScan{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeLimit)
	defer cancel()
	scan, err := scanFolder(ctx, path, h.resolveRepository, scanEntryLimit)
	if err != nil || h.git.FirstCommit == nil {
		return scan, err
	}
	for _, root := range scan.Repositories {
		files, secrets, pending, err := h.git.FirstCommit(ctx, root)
		if err == nil && pending {
			scan.Uncommitted = append(scan.Uncommitted, GitInit{Root: root, Files: files, Excluded: append([]string{}, secrets...)})
		}
	}
	return scan, nil
}

// InitializeRepository runs git init in a folder that is not a repository.
// The desktop asks the Owner before it calls this; nothing is committed.
func (h *HarnessConsole) InitializeRepository(path string) (GitInit, error) {
	ctx, err := h.session.get()
	if err != nil {
		return GitInit{}, err
	}
	root, files, excluded, err := h.git.Initialize(ctx, path)
	if err != nil {
		return GitInit{}, err
	}
	return GitInit{Root: root, Files: files, Excluded: append([]string{}, excluded...)}, nil
}

// CommitInitialFiles records the files Git does not ignore in the first commit
// of a repository that has none, after the Owner agreed to it.
func (h *HarnessConsole) CommitInitialFiles(root string) (string, error) {
	ctx, err := h.session.get()
	if err != nil {
		return "", err
	}
	return h.git.CommitInitial(ctx, root, "Initial commit")
}

func scanFolder(ctx context.Context, path string, resolve func(context.Context, string) (string, error), limit int) (FolderScan, error) {
	scan := FolderScan{Repositories: []string{}, Skipped: []string{}, Uncommitted: []GitInit{}}
	if !filepath.IsAbs(path) {
		return scan, fmt.Errorf("select an absolute folder path")
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return scan, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return scan, err
	}
	if !info.IsDir() {
		return scan, fmt.Errorf("select a directory")
	}
	visited := 0
	// found holds the walk paths of the repositories found so far. The walk
	// goes on inside each one, a few levels deep, for a separate repository
	// kept inside it, such as one its .gitignore leaves out.
	var found []string
	enclosing := func(dir string) string {
		for i := len(found) - 1; i >= 0; i-- {
			if strings.HasPrefix(dir, found[i]+string(filepath.Separator)) {
				return found[i]
			}
		}
		return ""
	}
	add := func(dir string) {
		resolved, err := resolve(ctx, dir)
		switch {
		case err != nil:
			scan.Skipped = append(scan.Skipped, dir)
		case !slices.Contains(scan.Repositories, resolved):
			scan.Repositories = append(scan.Repositories, resolved)
		}
	}
	err = filepath.WalkDir(root, func(dir string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if dir == root {
				return walkErr
			}
			// An unreadable folder deep in the tree must not hide every
			// repository beside it.
			scan.Skipped = append(scan.Skipped, dir)
			if entry != nil && entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if ctx.Err() != nil {
			scan.Truncated = true
			return filepath.SkipAll
		}
		parent := enclosing(dir)
		// Files inside a repository are not counted: its folders are what
		// the walk looks through there.
		if parent == "" || entry.IsDir() {
			visited++
		}
		if visited > limit {
			scan.Truncated = true
			return filepath.SkipAll
		}
		if !entry.IsDir() {
			// A symlink outside any repository may point at one kept
			// elsewhere; the walk does not follow it any further.
			if parent == "" && entry.Type()&fs.ModeSymlink != 0 {
				if info, err := os.Stat(dir); err == nil && info.IsDir() {
					if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
						add(dir)
					}
				}
			}
			return nil
		}
		if dir != root {
			switch entry.Name() {
			case ".git", ".worktrees", "node_modules", "vendor":
				return filepath.SkipDir
			}
		}
		if parent != "" && strings.Count(dir[len(parent):], string(filepath.Separator)) > nestedDepth {
			return filepath.SkipDir
		}
		git, err := os.Lstat(filepath.Join(dir, ".git"))
		if err != nil {
			return nil
		}
		if parent != "" && !git.IsDir() {
			// A submodule belongs to the repository around it.
			return filepath.SkipDir
		}
		add(dir)
		found = append(found, dir)
		return nil
	})
	if err != nil {
		return scan, err
	}
	if len(scan.Repositories) == 0 && !scan.Truncated {
		if top, err := enclosingRepository(ctx, root, resolve); err == nil {
			scan.Enclosing = top
		}
	}
	return scan, nil
}

// enclosingRepository finds the repository root that contains dir, for a
// folder chosen inside a repository rather than at its root.
func enclosingRepository(ctx context.Context, dir string, resolve func(context.Context, string) (string, error)) (string, error) {
	for parent := filepath.Dir(dir); parent != dir; dir, parent = parent, filepath.Dir(parent) {
		if _, err := os.Lstat(filepath.Join(parent, ".git")); err == nil {
			return resolve(ctx, parent)
		}
	}
	return "", errNoEnclosingRepository
}
