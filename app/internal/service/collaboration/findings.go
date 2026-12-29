package collaboration

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

const (
	maxReviewFindings = 20
	maxReviewLineage  = 16
)

var findingID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// reviewMetadata records the submitted snapshot identities and validates the
// optional finding ledger before the review message is persisted. Legacy
// reviews remain valid unless they would silently drop a structured blocker.
func (s *service) reviewMetadata(ctx context.Context, executionID int64, input api.SubmitReviewInput) (*models.MessageReview, error) {
	row, err := s.store.Execution(ctx, executionID)
	if err != nil {
		s.log.WithName("Collaboration.reviewMetadata").Error(err, "Store.Execution")
		return nil, erp.Internal
	}
	previous, err := s.previousFindings(ctx, row)
	if err != nil {
		return nil, err
	}
	if err := validateFindings(input.Verdict, previous, input.Findings); err != nil {
		return nil, err
	}
	out := &models.MessageReview{Summary: input.Summary, Verification: input.Verification, Findings: input.Findings, CheckpointRecord: true}
	for _, repo := range row.Metadata.Repositories {
		if repo.SnapshotCommit != "" {
			out.Revisions = append(out.Revisions, models.ReviewRevision{RepositoryID: repo.RepositoryID, Commit: repo.SnapshotCommit})
		}
	}
	return out, nil
}

func (s *service) previousFindings(ctx context.Context, row models.Execution) ([]models.ReviewFinding, error) {
	logger := s.log.WithName("Collaboration.previousFindings")
	for i := 0; i < maxReviewLineage; i++ {
		reviews, err := s.store.Reviews(ctx, row.ID)
		if err != nil {
			logger.Error(err, "Store.Reviews")
			return nil, erp.Internal
		}
		if row.Metadata.LastReviewID != 0 {
			for _, review := range reviews {
				if review.ID == row.Metadata.LastReviewID {
					if review.Metadata.Review != nil {
						return review.Metadata.Review.Findings, nil
					}
					return nil, nil
				}
			}
			return nil, erp.Conflictf("the runtime-validated review could not be found")
		}
		// Legacy raw review messages never had structured findings. A new
		// structured message without the runtime marker is not authoritative.
		if len(reviews) > 0 && reviews[len(reviews)-1].Metadata.Review != nil &&
			!reviews[len(reviews)-1].Metadata.Review.CheckpointRecord {
			return nil, nil
		}
		if row.Metadata.ContinuedFrom == 0 {
			return nil, nil
		}
		parent, err := s.store.Execution(ctx, row.Metadata.ContinuedFrom)
		if err != nil {
			logger.Error(err, "Store.Execution")
			return nil, erp.Internal
		}
		if parent.IssueID != row.IssueID {
			return nil, erp.Conflictf("review lineage does not belong to this issue")
		}
		row = parent
	}
	return nil, erp.Conflictf("review lineage could not be verified")
}

func validateFindings(verdict models.ReviewVerdict, previous, current []models.ReviewFinding) error {
	if len(current) > maxReviewFindings {
		return erp.Invalidf("at most %d review findings are allowed", maxReviewFindings)
	}
	raw, err := json.Marshal(current)
	if err != nil || len(raw) > api.MaxSummaryBytes {
		return erp.Invalidf("structured findings exceed the review summary byte limit")
	}
	byID := make(map[string]models.ReviewFinding, len(current))
	blockers := 0
	for _, f := range current {
		if !findingID.MatchString(f.ID) || strings.TrimSpace(f.Location) == "" || strings.TrimSpace(f.Description) == "" ||
			strings.TrimSpace(f.Evidence) == "" {
			return erp.Invalidf("each finding requires a stable id, location, description and evidence")
		}
		if _, exists := byID[f.ID]; exists {
			return erp.Invalidf("duplicate finding id")
		}
		if f.Severity != models.FindingBlocking && f.Severity != models.FindingNonBlocking {
			return erp.Invalidf("invalid finding severity")
		}
		switch f.Status {
		case models.FindingOpen, models.FindingResolved, models.FindingWithdrawn:
		default:
			return erp.Invalidf("invalid finding status")
		}
		if f.Status == models.FindingOpen && f.Severity == models.FindingBlocking {
			blockers++
		}
		byID[f.ID] = f
	}
	for _, old := range previous {
		if old.Status != models.FindingOpen || old.Severity != models.FindingBlocking {
			continue
		}
		next, ok := byID[old.ID]
		if !ok || next.Severity != models.FindingBlocking {
			return erp.Conflictf("retain every previous open blocking finding with its id and explicit resolution")
		}
	}
	if verdict == models.ReviewVerdictApproved && blockers != 0 {
		return erp.Conflictf("cannot approve with open blocking findings")
	}
	if verdict == models.ReviewVerdictChangesRequested && len(current) != 0 && blockers == 0 {
		return erp.Invalidf("changes requested requires an open blocking finding")
	}
	return nil
}

func formatFindings(findings []models.ReviewFinding) string {
	var b strings.Builder
	for _, f := range findings {
		fmt.Fprintf(&b, "- %s [%s/%s] %s: %s. Evidence: %s\n", f.ID, f.Severity, f.Status, f.Location, f.Description, f.Evidence)
	}
	return b.String()
}
