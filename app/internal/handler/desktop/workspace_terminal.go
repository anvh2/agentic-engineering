package desktop

import (
	"os"
	"path/filepath"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace/terminal"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// StartWorkspaceTerminal opens a local interactive shell, never a harness.
// IDs (not frontend-provided paths) select the linked checkout or latest
// recorded attempt. The desktop owner explicitly starts the terminal.
func (r *IssueRuntime) StartWorkspaceTerminal(projectID, repositoryID, issueID int64, attempt, cols, rows int) (string, error) {
	projects, err := r.ListProjects()
	if err != nil {
		return "", err
	}
	root, err := linkedWorkspaceRoot(projects, projectID, repositoryID)
	if err != nil {
		return "", erp.Forbidden
	}
	var run *executionapi.Execution
	if issueID != 0 {
		execution, err := r.GetIssueExecution(issueID)
		if err != nil {
			return "", err
		}
		run = &execution
	}
	directory, err := workspaceTerminalDirectory(root, run, projectID, repositoryID, issueID, attempt)
	if err != nil {
		return "", err
	}
	id, err := r.workspaceTerminal.Start(directory, cols, rows)
	if err != nil {
		r.log.Error(err, "start integrated terminal")
		return "", erp.WorkspaceTerminalFailed
	}
	return id, nil
}

func workspaceTerminalDirectory(root string, run *executionapi.Execution, projectID, repositoryID, issueID int64, attempt int) (string, error) {
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", erp.WorkingFolderUnavailable
	}
	info, err := os.Stat(canonical)
	if err != nil || !info.IsDir() {
		return "", erp.WorkingFolderUnavailable
	}
	if issueID == 0 && attempt == 0 && run == nil {
		return canonical, nil
	}
	if run == nil || run.ProjectID != projectID || run.IssueID != issueID || run.Attempt != attempt || attempt < 1 {
		return "", erp.IssueWorkspaceChanged
	}
	for _, record := range run.Repositories {
		if record.Checkout.RepositoryID != repositoryID || !filepath.IsAbs(record.Checkout.Dir) {
			continue
		}
		dir, err := filepath.EvalSymlinks(record.Checkout.Dir)
		if err != nil {
			return "", erp.WorkingFolderUnavailable
		}
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			return "", erp.WorkingFolderUnavailable
		}
		if dir == canonical {
			return dir, nil
		}
		rel, err := filepath.Rel(filepath.Join(canonical, ".worktrees"), dir)
		if err != nil || rel == "." || !filepath.IsLocal(rel) {
			return "", erp.Forbidden
		}
		return dir, nil
	}
	return "", erp.NotFound
}

func (r *IssueRuntime) ReadWorkspaceTerminal(id string) (terminal.Output, error) {
	out, err := r.workspaceTerminal.Read(id)
	if err != nil {
		return terminal.Output{}, erp.NotFound
	}
	return out, nil
}
func (r *IssueRuntime) WriteWorkspaceTerminal(id, input string) error {
	if err := r.workspaceTerminal.Write(id, input); err != nil {
		return erp.WorkspaceTerminalFailed
	}
	return nil
}
func (r *IssueRuntime) ResizeWorkspaceTerminal(id string, cols, rows int) error {
	if err := r.workspaceTerminal.Resize(id, cols, rows); err != nil {
		return erp.WorkspaceTerminalFailed
	}
	return nil
}
func (r *IssueRuntime) StopWorkspaceTerminal(id string) error {
	return r.workspaceTerminal.Stop(id)
}

// CloseWorkspaceTerminalRuntime is a shutdown helper, not a Wails method.
func CloseWorkspaceTerminalRuntime(r *IssueRuntime) {
	if r != nil {
		r.workspaceTerminal.Close()
	}
}
