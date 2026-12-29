package desktop

import (
	"errors"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/project/inspect"
)

// WorkspaceTarget names a checkout by IDs only: a linked repository root when
// IssueID and Attempt are zero, otherwise the checkout that attempt recorded
// for the repository. The frontend never supplies a filesystem path.
type WorkspaceTarget struct {
	ProjectID    int64 `json:"project_id"`
	RepositoryID int64 `json:"repository_id"`
	IssueID      int64 `json:"issue_id"`
	Attempt      int   `json:"attempt"`
}

// WorkspaceHeadFile is a file as committed at HEAD. Exists is false for a
// path that is new in the checkout.
type WorkspaceHeadFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
	Size    int64  `json:"size"`
	Exists  bool   `json:"exists"`
}

// checkoutDirectory resolves target from the authoritative project registry
// and execution record on every call, with the same confinement as the
// integrated terminal: an agent checkout must be the repository itself or a
// runtime worktree below its .worktrees folder.
func (r *IssueRuntime) checkoutDirectory(target WorkspaceTarget) (string, error) {
	projects, err := r.ListProjects()
	if err != nil {
		return "", err
	}
	root, err := linkedWorkspaceRoot(projects, target.ProjectID, target.RepositoryID)
	if err != nil {
		return "", erp.Forbidden
	}
	var run *executionapi.Execution
	if target.IssueID != 0 {
		execution, err := r.GetIssueExecution(target.IssueID)
		if err != nil {
			return "", err
		}
		run = &execution
	}
	return workspaceCheckoutDirectory(root, run, target.ProjectID, target.RepositoryID, target.IssueID, target.Attempt)
}

// ListCheckoutFiles lists one folder of a checkout, read-only.
func (r *IssueRuntime) ListCheckoutFiles(target WorkspaceTarget, relative string) (WorkspaceDirectory, error) {
	directory, err := r.checkoutDirectory(target)
	if err != nil {
		return WorkspaceDirectory{}, err
	}
	list, err := listWorkspaceDirectory(directory, relative)
	return list, publicWorkspaceError(err)
}

// ReadCheckoutFile reads one text file or supported image of a checkout, read-only.
func (r *IssueRuntime) ReadCheckoutFile(target WorkspaceTarget, relative string) (WorkspaceFile, error) {
	directory, err := r.checkoutDirectory(target)
	if err != nil {
		return WorkspaceFile{}, err
	}
	file, err := readWorkspaceFile(directory, relative)
	return file, publicWorkspaceError(err)
}

// IndexCheckoutFiles indexes file names of a checkout for Quick Open.
func (r *IssueRuntime) IndexCheckoutFiles(target WorkspaceTarget) (WorkspaceFileIndex, error) {
	ctx, err := r.session.get()
	if err != nil {
		return WorkspaceFileIndex{}, err
	}
	directory, err := r.checkoutDirectory(target)
	if err != nil {
		return WorkspaceFileIndex{}, err
	}
	index, err := indexWorkspaceFiles(ctx, directory)
	return index, publicWorkspaceError(err)
}

// CheckoutGitStatus reads the branch and working-tree changes of a checkout
// without writing to it. Paths the file browser excludes are counted, not named.
func (r *IssueRuntime) CheckoutGitStatus(target WorkspaceTarget) (inspect.Status, error) {
	ctx, err := r.session.get()
	if err != nil {
		return inspect.Status{}, err
	}
	directory, err := r.checkoutDirectory(target)
	if err != nil {
		return inspect.Status{}, err
	}
	status, err := inspect.ReadStatus(ctx, directory, workspacePathAllowed)
	return status, publicWorkspaceError(err)
}

// ReadCheckoutFileAtHead reads a file as committed at the checkout's HEAD, for
// comparing it with the working copy.
func (r *IssueRuntime) ReadCheckoutFileAtHead(target WorkspaceTarget, relative string) (WorkspaceHeadFile, error) {
	ctx, err := r.session.get()
	if err != nil {
		return WorkspaceHeadFile{}, err
	}
	if !workspacePathAllowed(relative) {
		return WorkspaceHeadFile{}, erp.WorkspacePathUnavailable
	}
	directory, err := r.checkoutDirectory(target)
	if err != nil {
		return WorkspaceHeadFile{}, err
	}
	content, found, err := inspect.ReadHeadFile(ctx, directory, relative, maxWorkspacePreviewBytes)
	if err != nil {
		return WorkspaceHeadFile{}, publicWorkspaceError(err)
	}
	return WorkspaceHeadFile{Path: relative, Content: content, Size: int64(len(content)), Exists: found}, nil
}

func workspacePathAllowed(relative string) bool {
	_, err := workspaceRelative(relative, false)
	return err == nil
}

// publicWorkspaceError turns a browsing failure into a message the Owner can
// act on; the generic internal error would hide why a file is not shown.
func publicWorkspaceError(err error) error {
	var code erp.Code
	switch {
	case err == nil:
		return nil
	case errors.As(err, &code):
		return err
	case errors.Is(err, errWorkspaceFileTooLarge), errors.Is(err, errWorkspaceImageTooLarge), errors.Is(err, errWorkspaceFileBinary),
		errors.Is(err, inspect.ErrTooLarge), errors.Is(err, inspect.ErrBinary):
		return erp.WorkspaceFileUnpreviewable
	case errors.Is(err, inspect.ErrUnavailable):
		return erp.WorkspaceGitUnavailable
	default:
		return erp.WorkspacePathUnavailable
	}
}
