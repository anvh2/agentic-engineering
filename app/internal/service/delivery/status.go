package delivery

import (
	"context"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// PullRequestStatus reads, on the Director's request, what GitHub reports for
// the draft pull request a repository delivery opened. It only reads: the
// delivery, the issue and the pull request stay as they are.
func (s *service) PullRequestStatus(ctx context.Context, projectID, issueID, repositoryID int64) (api.PullRequestStatus, error) {
	logger := s.log.WithName("Delivery.PullRequestStatus").WithValues("issue_id", issueID, "repository_id", repositoryID)
	view, ok, err := s.Current(ctx, projectID, issueID)
	if err != nil {
		return api.PullRequestStatus{}, err
	}
	if !ok {
		return api.PullRequestStatus{}, erp.DeliveryNotFound
	}
	var repository *api.RepositoryState
	for i := range view.Repositories {
		if view.Repositories[i].ID == repositoryID {
			repository = &view.Repositories[i]
		}
	}
	if repository == nil {
		return api.PullRequestStatus{}, erp.DeliveryNotFound
	}
	opened, ok := succeeded(repository.DeliveryRepository, models.DeliveryOperationKindCreatePullRequest)
	if !ok || opened.Number <= 0 {
		return api.PullRequestStatus{}, erp.DeliveryNotFound
	}
	origin, err := s.git.ResolveRemote(ctx, repository.Path, repository.TargetBranch)
	var target remote.Repository
	if err == nil {
		target, err = remote.ParseRepository(origin.URL)
	}
	if err != nil {
		logger.Error(err, "Git.ResolveRemote")
		return api.PullRequestStatus{}, erp.DeliveryStatusUnavailable
	}
	status, err := s.provider.Status(ctx, target, opened.Number)
	if err != nil {
		logger.Error(err, "Provider.Status")
		return api.PullRequestStatus{}, erp.DeliveryStatusUnavailable
	}
	delivered := opened.Head
	if pushed, ok := succeeded(repository.DeliveryRepository, models.DeliveryOperationKindCommit); ok && pushed.Commit != "" {
		delivered = pushed.Commit
	}
	url := status.URL
	if url == "" {
		url = opened.URL
	}
	return api.PullRequestStatus{
		RepositoryID: repositoryID,
		Number:       opened.Number,
		URL:          url,
		State:        string(status.State),
		Draft:        status.Draft,
		Head:         status.Head,
		HeadMoved:    status.Head != "" && delivered != "" && status.Head != delivered,
		CI:           status.CI,
		Approvals:    status.Approvals,
		Protection:   status.Protection,
		Detail:       status.Detail,
		CheckedAt:    s.now().UTC(),
	}, nil
}
