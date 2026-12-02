package issues

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
)

// toolMarkers map a project file to the command its checks need. Directories
// follow the ones knowledge selection inspects for languages.
var toolMarkers = []struct{ file, tool string }{
	{"go.mod", "go"},
	{"package.json", "npm"},
	{"Cargo.toml", "cargo"},
	{"pyproject.toml", "python3"},
}

var markerDirectories = []string{".", "app", "frontend", filepath.Join("app", "frontend")}

// environmentWarnings reports what is likely to stop a test run in a worktree.
// It runs nothing and grants nothing; the agents still verify for themselves.
func environmentWarnings(directory, searchPath string) []string {
	var warnings []string
	missing := map[string]bool{}
	for _, relative := range markerDirectories {
		base := filepath.Join(directory, relative)
		for _, marker := range toolMarkers {
			if _, err := os.Stat(filepath.Join(base, marker.file)); err != nil {
				continue
			}
			if !onPath(marker.tool, searchPath) && !missing[marker.tool] {
				missing[marker.tool] = true
				warnings = append(warnings, fmt.Sprintf("%s was not found on the agent PATH", marker.tool))
			}
			if marker.tool != "npm" {
				continue
			}
			if _, err := os.Stat(filepath.Join(base, "node_modules")); errors.Is(err, os.ErrNotExist) {
				warnings = append(warnings, fmt.Sprintf("%s has no installed node_modules; frontend checks may be blocked without network access",
					filepath.ToSlash(filepath.Join(relative, "package.json"))))
			}
		}
	}
	return warnings
}

func onPath(tool, searchPath string) bool {
	for _, directory := range filepath.SplitList(searchPath) {
		if path, err := exec.LookPath(filepath.Join(directory, tool)); err == nil && path != "" {
			return true
		}
	}
	return false
}

// preflightTools records environment warnings for every assignee worktree.
func (s *Service) preflightTools(ctx context.Context, e *execution) error {
	searchPath := agent.ResolvedPATH()
	if e.projectSnapshot != nil {
		for name, tool := range e.projectSnapshot.Tools {
			if !tool.Enabled {
				continue
			}
			switch name {
			case "git", "go", "node", "npm", "docker", "kubectl", "gh":
				if !onPath(name, searchPath) {
					return fmt.Errorf("preflight: enabled project tool %s is unavailable", name)
				}
			default:
				s.mu.Lock()
				s.recordLocked(e, "preflight", "Runtime", "Integration "+name+": availability is controlled by the native harness; not verified by host preflight")
				s.mu.Unlock()
			}
		}
	}
	for _, checkout := range e.assignee.checkouts {
		if err := environmentCheck(ctx, checkout.Dir, searchPath, s.probeTimeout); err != nil {
			return err
		}
		warnings := environmentWarnings(checkout.Dir, searchPath)
		if len(warnings) == 0 {
			continue
		}
		s.mu.Lock()
		s.recordLocked(e, "preflight", "Runtime", checkout.Repository.Name+": "+strings.Join(warnings, "; "))
		s.mu.Unlock()
	}
	return nil
}

// recordModelRejection tells the Director which models the account offers.
func (s *Service) recordModelRejection(e *execution, p *participant, err error) {
	var unavailable *discovery.ModelUnavailableError
	if !errors.As(err, &unavailable) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recordLocked(e, "preflight", "Runtime", p.profile.Name+": "+unavailable.Error())
}
