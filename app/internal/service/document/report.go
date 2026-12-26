package document

import (
	"context"
	"errors"
	"slices"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

var errNotAReport = erp.Invalidf("only a report names a plan, a verdict and commits")

func verdictNames() string {
	names := make([]string, len(models.ReportVerdicts))
	for i, verdict := range models.ReportVerdicts {
		names[i] = string(verdict)
	}
	return strings.Join(names, ", ")
}

// checkNewReport validates the report of a new document: a REPORT carries a
// plan of its project, a verdict and verified commits, any other type carries
// none of them.
func (s *service) checkNewReport(ctx context.Context, create *api.Create) error {
	if create.Type != models.DocumentTypeReport {
		if create.Report != nil {
			return errNotAReport
		}
		return nil
	}
	if create.Report == nil {
		return erp.Invalidf("a report needs a plan, a verdict and at least one commit")
	}
	report := *create.Report
	if err := s.checkPlan(ctx, create.ProjectID, report.PlanID); err != nil {
		return err
	}
	resolved, err := s.checkReport(ctx, create.ProjectID, report)
	create.Report = &resolved
	return err
}

// checkUpdatedReport validates the report of a new revision. What the update
// leaves out stays as the latest revision has it; the plan never changes.
func (s *service) checkUpdatedReport(ctx context.Context, current api.Document, update *api.Update) error {
	if current.Type != models.DocumentTypeReport {
		if update.Report != nil {
			return errNotAReport
		}
		return nil
	}
	if update.Report == nil {
		return nil
	}
	report := *update.Report
	if current.PlanID == nil {
		return erp.Invalidf("%s has no plan", current.Key)
	}
	if report.PlanID != 0 && report.PlanID != *current.PlanID {
		return erp.Invalidf("the plan of %s does not change", current.Key)
	}
	report.PlanID = *current.PlanID
	if report.Verdict == "" {
		report.Verdict = current.Shown.Subject.Verdict
	}
	if len(report.Commits) == 0 {
		for _, commit := range current.Shown.Subject.Commits {
			report.Commits = append(report.Commits, api.Commit{Repository: commit.Repository, SHA: commit.SHA})
		}
	}
	resolved, err := s.checkReport(ctx, current.ProjectID, report)
	update.Report = &resolved
	return err
}

// checkPlan requires a plan of the project; a document of another project is
// reported like a missing one.
func (s *service) checkPlan(ctx context.Context, projectID, planID int64) error {
	if planID <= 0 {
		return erp.Invalidf("a report names the plan it verifies")
	}
	plan, err := s.Get(ctx, planID, 0)
	if err != nil || plan.ProjectID != projectID {
		if err == nil || errors.Is(err, erp.NotFound) {
			return erp.Invalidf("the plan of a report is a plan of the same project")
		}
		return err
	}
	if plan.Type != models.DocumentTypePlan {
		return erp.Invalidf("%s is not a plan; a report verifies a plan", plan.Key)
	}
	return nil
}

// checkReport validates the verdict and the commits and returns the report
// with each commit's repository resolved. The commits are at most one per
// repository, each a commit of that repository.
func (s *service) checkReport(ctx context.Context, projectID int64, report api.Report) (api.Report, error) {
	if !slices.Contains(models.ReportVerdicts, report.Verdict) {
		return report, erp.Invalidf("the verdict of a report is one of %s", verdictNames())
	}
	if len(report.Commits) == 0 {
		return report, erp.Invalidf("a report names at least one verified commit")
	}
	seen := map[int64]bool{}
	resolved := make([]api.Commit, 0, len(report.Commits))
	for _, commit := range report.Commits {
		sha := strings.TrimSpace(commit.SHA)
		if !workspace.ValidCommitHash(sha) {
			return report, erp.Invalidf("%q is not a full lower-case commit hash", sha)
		}
		repository, err := s.repository(ctx, projectID, commit.Repository)
		if err != nil {
			return report, err
		}
		if seen[repository.ID] {
			return report, erp.Invalidf("a report names one commit per repository; %s appears twice", repository.Name)
		}
		seen[repository.ID] = true
		if err := s.commitExists(ctx, repository, sha); err != nil {
			return report, err
		}
		resolved = append(resolved, api.Commit{Repository: repository.Name, RepositoryID: repository.ID, SHA: sha})
	}
	report.Commits = resolved
	return report, nil
}
