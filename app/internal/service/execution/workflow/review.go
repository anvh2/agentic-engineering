package workflow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func (s *service) reviews(ctx context.Context, e *execution) ([]models.Message, error) {
	reviews, err := s.store.Reviews(ctx, e.row.ID)
	if err != nil {
		s.log.WithName("Workflow.reviews").Error(err, "Store.Reviews", "execution_id", e.row.ID)
		return nil, err
	}
	return reviews, nil
}

func (s *service) review(ctx context.Context, e *execution) error {
	s.mu.Lock()
	commits := make([]string, len(e.row.Metadata.Repositories))
	for i, r := range e.row.Metadata.Repositories {
		commits[i] = r.SnapshotCommit
	}
	trees := slices.Clone(e.row.Metadata.Trees)
	answering := e.row.Metadata.Verdict == models.ReviewVerdictApproved
	previous := slices.Clone(e.row.Metadata.LastReviewed)
	lastRejection := e.row.Metadata.Rejection
	var rejected *models.ExecutionRejection
	if lastRejection != nil && slices.Equal(lastRejection.Trees, trees) && !answering {
		rejected = lastRejection
	}
	s.mu.Unlock()
	changed, err := changedSince(ctx, e.checkouts, trees)
	if err != nil {
		return err
	}
	if changed != "" {
		s.notice(ctx, e, "review-withdrawn-"+strconv.Itoa(e.turnSeq),
			"The worktree changed after the handoff, so it returns to "+e.assignee.agent.Name+" before a review. "+changed)
		s.mu.Lock()
		defer s.mu.Unlock()
		withdraw(e)
		return s.persistLocked(e)
	}
	var dispute []string
	if lastRejection != nil && !answering {
		if _, dispute, err = s.assigneeHandoff(ctx, e, lastRejection.MessageID); err != nil {
			return err
		}
	}
	heads, err := s.heads(ctx, e)
	if err != nil {
		return err
	}
	changes := reviewChanges(e, previous, commits)
	var findings string
	if changes != "" {
		if findings, err = s.reviewFindings(ctx, e); err != nil {
			return err
		}
	}
	purpose, detail := purposeReview, executionapi.DetailReviewing
	prompt, continued := reviewPrompt(e, commits)+reviewDelta(changes, findings), reReviewPrompt(e, changes)
	if answering {
		purpose, detail, prompt, continued = purposeRespond, executionapi.DetailResponding, respondPrompt, ""
	}
	var note string
	if !answering {
		prior, err := s.openReview(ctx, e)
		if err != nil {
			return err
		}
		ledger := findingLedger(prior)
		if changes == "" {
			note += ledger
		} else if continued != "" {
			continued += ledger
		}
	}
	if rejected != nil {
		note += unchangedReviewNote
	}
	if len(dispute) > 0 {
		note += "\n\nThe handoff disputes findings. " + disputeRule
	}
	prompt += note
	if continued != "" {
		continued += note
	}
	verdict, err := s.reviewTurn(ctx, e, detail, purpose, prompt, continued)
	if err != nil {
		return err
	}
	if verdict == nil && !answering {
		return fmt.Errorf("%w: %s", erp.IssueReviewMissing, e.reviewer.agent.Name)
	}
	if err := s.verifyReviewed(ctx, e, trees, commits, heads); err != nil {
		return err
	}
	if verdict == nil {
		return nil
	}
	if !answering {
		s.mu.Lock()
		e.row.Metadata.LastReviewed = commits
		s.mu.Unlock()
	}
	summary, verification := reviewText(verdict)
	missing, err := s.missingContext(ctx, e, &e.reviewer, summary+"\n"+verification)
	if err != nil {
		return err
	}
	if missing != "" {
		s.notice(ctx, e, "review-context-"+strconv.FormatInt(verdict.ID, 10), "Required context the reviewer was not supplied:\n"+missing)
	}
	var lastMessage int64
	var runs int
	if verdict.Verdict == models.ReviewVerdictChangesRequested {
		messages, err := s.executionMessages(ctx, e.row.ID, 0)
		if err != nil {
			return err
		}
		if n := len(messages); n > 0 {
			lastMessage = messages[n-1].ID
		}
		turns, err := s.turnHistory(ctx, e)
		if err != nil {
			return err
		}
		runs = len(turns)
	}
	var evidence int
	if rejected != nil {
		if evidence, err = s.assigneeEvidence(ctx, e, rejected.Runs); err != nil {
			return err
		}
	}
	return s.recordVerdict(ctx, e, verdict, rejected, trees, len(dispute) > 0, lastMessage, runs, evidence)
}

func (s *service) recordVerdict(ctx context.Context, e *execution, verdict *models.Message, rejected *models.ExecutionRejection,
	trees []string, disputed bool, lastMessage int64, runs, evidence int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e.row.Metadata.ReviewRounds++
	e.row.Metadata.LastReviewID = verdict.ID
	e.row.Metadata.Verdict = verdict.Verdict
	if verdict.Verdict == models.ReviewVerdictApproved {
		e.row.Metadata.ApprovedReview = strconv.FormatInt(verdict.ID, 10)
		e.row.Metadata.Rejection = nil
		return s.persistLocked(e)
	}
	e.row.Metadata.Submitted, e.row.Metadata.ApprovedReview = false, ""
	current := &models.ExecutionRejection{Trees: trees, MessageID: lastMessage, Runs: runs}
	if rejected != nil {
		current.Escalated = repeatedRejection(disputed)
		current.SinceMessageID, current.Evidence = rejected.MessageID, evidence
	}
	e.row.Metadata.Rejection = current
	if current.Escalated != "" {
		e.trace.Root().Event("review.escalated", map[string]string{
			"classification": current.Escalated,
			"rounds_used":    strconv.Itoa(e.row.Metadata.ReviewRounds), "evidence": "REVIEWER_REPORTED",
		})
		s.notice(ctx, e, "escalation-"+strconv.FormatInt(verdict.ID, 10), escalationText(*current))
		err := errors.Join(erp.IssueReviewUnresolved, s.persistLocked(e))
		if current.Escalated == EscalationDisputed {
			return escalation{err}
		}
		return err
	}
	if err := s.persistLocked(e); err != nil {
		return err
	}
	if e.row.Metadata.ReviewRounds >= s.maxRounds {
		return fmt.Errorf("%w after %d rounds", erp.IssueReviewRounds, e.row.Metadata.ReviewRounds)
	}
	return nil
}

func (s *service) reviewTurn(ctx context.Context, e *execution, detail, purpose, prompt, continued string) (*models.Message, error) {
	report, err := s.turn(ctx, e, &e.reviewer, detail, purpose, prompt, continued)
	if err != nil {
		return nil, err
	}
	reviews, err := s.reviews(ctx, e)
	if err != nil {
		return nil, err
	}
	for _, review := range slices.Backward(reviews) {
		if review.TurnID != nil && *review.TurnID == report.TurnID {
			return &review, nil
		}
	}
	return nil, nil
}

func (s *service) verifyUnchanged(ctx context.Context, e *execution, trees []string) error {
	logger := s.log.WithName("Workflow.verifyUnchanged").WithValues("issue_id", e.row.IssueID)
	if len(trees) != len(e.checkouts) {
		return erp.IssueStale
	}
	changed, err := changedSince(ctx, e.checkouts, trees)
	if err != nil {
		logger.Error(err, "workspace.ChangedSince")
		return err
	}
	if changed != "" {
		return fmt.Errorf("%w: %s", erp.IssueStale, changed)
	}
	return nil
}

func (s *service) verifyReviewed(ctx context.Context, e *execution, trees, commits, heads []string) error {
	err := s.verifyUnchanged(ctx, e, trees)
	if err == nil {
		after, headErr := s.heads(ctx, e)
		if headErr != nil {
			return headErr
		}
		if slices.Equal(after, heads) {
			return nil
		}
		err = fmt.Errorf("%w: HEAD or branch moved from %s to %s", erp.IssueStale, strings.Join(heads, ", "), strings.Join(after, ", "))
	}
	s.notice(ctx, e, "verdict-discarded-"+strconv.Itoa(e.turnSeq),
		fmt.Sprintf("Verdict discarded. The snapshot under review was %s. %s", strings.Join(commits, ", "), err))
	s.mu.Lock()
	defer s.mu.Unlock()
	withdraw(e)
	return err
}

func (s *service) heads(ctx context.Context, e *execution) ([]string, error) {
	heads := make([]string, len(e.checkouts))
	for i, checkout := range e.checkouts {
		if e.row.Metadata.Request.CommitPolicy == models.CommitPolicyNoCommits {
			if err := checkout.VerifyNoCommits(ctx); err != nil {
				return nil, fmt.Errorf("%w: %w", erp.IssueCommitPolicy, err)
			}
		}
		head, err := checkout.Head(ctx)
		if err != nil {
			return nil, err
		}
		heads[i] = head
	}
	return heads, nil
}

func changedSince(ctx context.Context, checkouts []workspace.Checkout, trees []string) (string, error) {
	var changed []string
	for i, checkout := range checkouts {
		if i >= len(trees) || trees[i] == "" {
			continue
		}
		files, err := checkout.ChangedSince(ctx, trees[i])
		if err != nil {
			return "", fmt.Errorf("inspect %s: %w", checkout.Repository.Name, err)
		}
		if len(files) == 0 {
			continue
		}
		names := strings.Join(files[:min(len(files), maxRecoveryFiles)], ", ")
		if more := len(files) - maxRecoveryFiles; more > 0 {
			names += fmt.Sprintf(" and %d more", more)
		}
		changed = append(changed, checkout.Repository.Name+": "+names)
	}
	return strings.Join(changed, "; "), nil
}

func (s *service) capture(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Workflow.capture").WithValues("issue_id", e.row.IssueID)
	snapshots := make([]workspace.Snapshot, len(e.checkouts))
	paths := make([]string, len(e.checkouts))
	unchanged := make([]bool, len(e.checkouts))
	s.mu.Lock()
	recorded := slices.Clone(e.row.Metadata.Trees)
	hasSnapshot := make([]bool, len(e.checkouts))
	for i := range hasSnapshot {
		hasSnapshot[i] = i < len(e.row.Metadata.Repositories) && e.row.Metadata.Repositories[i].SnapshotCommit != ""
	}
	s.mu.Unlock()
	for i, checkout := range e.checkouts {
		if e.row.Metadata.Request.CommitPolicy == models.CommitPolicyNoCommits {
			if err := checkout.VerifyNoCommits(ctx); err != nil {
				return fmt.Errorf("%w: %w", erp.IssueCommitPolicy, err)
			}
		}
		if i < len(recorded) && recorded[i] != "" && hasSnapshot[i] {
			tree, err := checkout.Tree(ctx)
			if err != nil {
				logger.Error(err, "workspace.Tree", "repository", checkout.Repository.Name)
				return fmt.Errorf("inspect %s: %w", checkout.Repository.Name, err)
			}
			if tree == recorded[i] {
				unchanged[i] = true
				continue
			}
		}
		snapshot, err := checkout.Capture(ctx, "Antra snapshot: "+e.issue.Key+" "+e.row.Metadata.Request.Title)
		if err != nil {
			logger.Error(err, "workspace.Capture", "repository", checkout.Repository.Name)
			return fmt.Errorf("capture change in %s: %w", checkout.Repository.Name, err)
		}
		snapshots[i] = snapshot
		if !snapshot.Changed() {
			continue
		}
		paths[i] = filepath.Join(s.evidenceDir, strconv.FormatInt(e.row.ID, 10)+"-"+snapshot.Commit+".patch")
		if err := writePatch(paths[i], snapshot.Patch); err != nil {
			logger.Error(err, "writePatch", "path", paths[i])
			return fmt.Errorf("write patch evidence: %w", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.row.Metadata.Trees = make([]string, len(snapshots))
	for i, snapshot := range snapshots {
		if unchanged[i] {
			e.row.Metadata.Trees[i] = recorded[i]
			continue
		}
		e.row.Metadata.Trees[i] = snapshot.Tree
		state := &e.row.Metadata.Repositories[i]
		state.SnapshotCommit, state.PatchPath = snapshot.Commit, paths[i]
		state.Files = filesOf(snapshot.Files)
		state.PatchChecksum, state.PatchTruncated = snapshot.PatchSHA256, len(snapshot.Patch) > maxPatchPreview
		if !snapshot.Changed() {
			state.PatchChecksum = ""
		}
	}
	return s.persistLocked(e)
}

func filesOf(files []workspace.File) []models.ExecutionFile {
	out := make([]models.ExecutionFile, 0, len(files))
	for _, file := range files {
		out = append(out, models.ExecutionFile{Path: file.Path, Status: file.Status, Added: file.Added, Deleted: file.Deleted})
	}
	return out
}
