package desktop

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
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
	scanTimeLimit  = 30 * time.Second
)

func (h *HarnessConsole) ScanProjectFolder(path string) (FolderScan, error) {
	ctx, err := h.session.get()
	if err != nil {
		return FolderScan{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, scanTimeLimit)
	defer cancel()
	return scanFolder(ctx, path, h.resolveRepository, scanEntryLimit)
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
	scan := FolderScan{Repositories: []string{}, Skipped: []string{}}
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
		visited++
		if visited > limit {
			scan.Truncated = true
			return filepath.SkipAll
		}
		if !entry.IsDir() {
			return nil
		}
		if dir != root {
			switch entry.Name() {
			case ".git", ".worktrees", "node_modules", "vendor":
				return filepath.SkipDir
			}
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			resolved, err := resolve(ctx, dir)
			if err != nil {
				scan.Skipped = append(scan.Skipped, dir)
			} else {
				scan.Repositories = append(scan.Repositories, resolved)
			}
			return filepath.SkipDir
		}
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
