package desktop

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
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

func (h *HarnessConsole) ScanProjectFolder(path string) ([]string, error) {
	ctx, err := h.session.get()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if !filepath.IsAbs(path) {
		return nil, fmt.Errorf("select an absolute folder path")
	}
	root, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("select a directory")
	}
	result := []string{}
	visited := 0
	err = filepath.WalkDir(root, func(dir string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		visited++
		if visited > 100000 {
			return fmt.Errorf("workspace scan limit exceeded")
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
			resolved, err := workspace.Resolve(ctx, dir)
			if err != nil {
				return err
			}
			result = append(result, resolved)
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
