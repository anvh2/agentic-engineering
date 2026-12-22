package desktop

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"sort"
)

const (
	maxWorkspaceIndexEntries = 20000
	maxWorkspaceIndexedFiles = 10000
	maxWorkspaceIndexDepth   = 32
)

type WorkspaceFileIndex struct {
	Paths     []string `json:"paths"`
	Truncated bool     `json:"truncated"`
}

// IndexWorkspaceFiles indexes names only in the authoritative linked repository.
// The same exclusions and root confinement as the file browser apply.
func (r *IssueRuntime) IndexWorkspaceFiles(projectID, repositoryID int64) (WorkspaceFileIndex, error) {
	ctx, err := r.session.get()
	if err != nil {
		return WorkspaceFileIndex{}, err
	}
	projects, err := r.ListProjects()
	if err != nil {
		return WorkspaceFileIndex{}, err
	}
	directory, err := linkedWorkspaceRoot(projects, projectID, repositoryID)
	if err != nil {
		return WorkspaceFileIndex{}, err
	}
	return indexWorkspaceFiles(ctx, directory)
}

func indexWorkspaceFiles(ctx context.Context, directory string) (WorkspaceFileIndex, error) {
	result := WorkspaceFileIndex{Paths: []string{}}
	root, err := os.OpenRoot(directory)
	if err != nil {
		return result, errors.New("linked repository is unavailable")
	}
	defer root.Close()
	visited := 0
	var walk func(string, int) error
	walk = func(relative string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth >= maxWorkspaceIndexDepth {
			result.Truncated = true
			return nil
		}
		folder, err := workspaceOpen(root, relative, true)
		if err != nil {
			if relative == "" {
				return err
			}
			result.Truncated = true
			return nil
		}
		defer folder.Close()
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			entries, readErr := folder.ReadDir(128)
			for _, entry := range entries {
				if visited >= maxWorkspaceIndexEntries || len(result.Paths) >= maxWorkspaceIndexedFiles {
					result.Truncated = true
					return nil
				}
				visited++
				if !workspaceNameAllowed(entry.Name()) || entry.Type()&os.ModeSymlink != 0 {
					continue
				}
				info, err := entry.Info()
				if err != nil {
					result.Truncated = true
					continue
				}
				relativePath := path.Join(relative, entry.Name())
				if info.IsDir() {
					if err := walk(relativePath, depth+1); err != nil {
						return err
					}
				} else if info.Mode().IsRegular() {
					result.Paths = append(result.Paths, relativePath)
				}
			}
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					result.Truncated = true
				}
				return nil
			}
		}
	}
	if err := walk("", 0); err != nil {
		return WorkspaceFileIndex{}, err
	}
	sort.Strings(result.Paths)
	return result, nil
}
