package workflow

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func (s *service) Integrate(ctx context.Context, issueID int64, at string) ([]executionapi.IntegrationCheck, error) {
	logger := s.log.WithName("Workflow.Integrate").WithValues("issue_id", issueID)
	s.mu.Lock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		s.mu.Unlock()
		return nil, erp.IssueExecutionFailed
	}
	if e == nil || !e.reviewed() {
		s.mu.Unlock()
		return nil, errNotReviewed()
	}
	repositories, checkouts := slices.Clone(e.row.Metadata.Repositories), slices.Clone(e.checkouts)
	executionID, baseBranch := e.row.ID, e.row.Metadata.Request.BaseBranch
	s.mu.Unlock()

	checks := make([]executionapi.IntegrationCheck, 0, len(repositories))
	found := map[int64]models.RepositoryIntegration{}
	for i, repository := range repositories {
		if len(repository.Files) == 0 || i >= len(checkouts) {
			continue
		}
		dir, name := checkouts[i].Repository.Path, checkouts[i].Repository.Name
		if repository.Integrated() {
			checks = append(checks, executionapi.IntegrationCheck{
				Repository: name,
				Branch:     repository.Integration.Branch,
				Commit:     repository.Integration.Commit,
				Integrated: true,
			})
			continue
		}
		branch := cmp.Or(baseBranch, repository.StartBranch)
		if branch == "" {
			if branch, err = workspace.TargetBranch(ctx, dir); err != nil {
				logger.Error(err, "workspace.TargetBranch", "repository_id", repository.RepositoryID)
				return nil, erp.IssueExecutionFailed
			}
		}
		commit, integrated, err := workspace.FindIntegrated(ctx, dir, repository.SnapshotCommit, branch, at)
		if errors.Is(err, workspace.ErrNotOnBranch) {
			return nil, erp.Invalidf("%s has no branch %s with that commit", name, branch)
		}
		if err != nil {
			logger.Error(err, "workspace.FindIntegrated", "repository_id", repository.RepositoryID)
			return nil, erp.IssueExecutionFailed
		}
		check := executionapi.IntegrationCheck{Repository: name, Branch: branch, Integrated: integrated}
		if integrated {
			check.Commit = commit
			found[repository.RepositoryID] = models.RepositoryIntegration{
				SnapshotCommit: repository.SnapshotCommit,
				Branch:         branch,
				Commit:         commit,
				CheckedAt:      time.Now().UTC(),
			}
		}
		checks = append(checks, check)
	}
	if len(found) == 0 {
		return checks, nil
	}
	return checks, s.recordIntegration(ctx, issueID, executionID, found)
}

func errNotReviewed() error {
	return erp.Conflictf("the issue has no independently reviewed change that waits for acceptance")
}

// reviewed reports whether the current change passed independent review and
// waits for the Director.
func (e *execution) reviewed() bool {
	return !e.running && e.row.Phase == models.ExecutionPhaseInReview && e.row.Metadata.Verdict == models.ReviewVerdictApproved
}

// recordIntegration stores what was found for the snapshots that are still
// the reviewed ones: the work may have changed while Git was read.
func (s *service) recordIntegration(ctx context.Context, issueID, executionID int64, found map[int64]models.RepositoryIntegration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, err := s.executionLocked(ctx, issueID)
	if err != nil {
		return erp.IssueExecutionFailed
	}
	if e == nil || e.row.ID != executionID || !e.reviewed() {
		return errNotReviewed()
	}
	repositories := slices.Clone(e.row.Metadata.Repositories)
	for i, repository := range repositories {
		integration, ok := found[repository.RepositoryID]
		if ok && integration.SnapshotCommit == repository.SnapshotCommit {
			repositories[i].Integration = &integration
		}
	}
	previous := e.row.Metadata.Repositories
	e.row.Metadata.Repositories = repositories
	if err := s.persistLocked(e); err != nil {
		e.row.Metadata.Repositories = previous
		return err
	}
	return nil
}
