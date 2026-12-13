package workflow

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	collmodel "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// review runs the independent reviewer on the captured snapshot.
func (s *Service) review(ctx context.Context, e *execution) error {
	s.mu.Lock()
	commits := make([]string, len(e.view.Repositories))
	for i, r := range e.view.Repositories {
		commits[i] = r.SnapshotCommit
	}
	trees := slices.Clone(e.trees)
	answering := e.verdict == collmodel.VerdictApproved
	previous := slices.Clone(e.lastReviewed)
	// The content the reviewer rejected last, resubmitted unchanged: the
	// assignee disputed the findings, added evidence, or did nothing.
	var rejected *rejection
	if e.rejection != nil && slices.Equal(e.rejection.Trees, trees) && !answering {
		rejected = e.rejection
	}
	lastRejection := e.rejection
	s.mu.Unlock()
	// A review that was cut short, or the Director, can leave other content than
	// the assignee handed off. It is never reviewed as the assignee's work.
	changed, err := changedSince(ctx, e.checkouts, trees)
	if err != nil {
		return err
	}
	if changed != "" {
		s.mu.Lock()
		defer s.mu.Unlock()
		e.submitted, e.verdict, e.view.ApprovedReview = false, "", ""
		s.recordLocked(e, "review", "Runtime", "The worktree changed after the handoff, so it returns to "+e.assignee.profile.Name+" before a review. "+changed)
		return s.persistLocked(e)
	}
	// The assignee's answer to the last request for changes. A dispute in it is
	// what the reviewer must weigh; it is read once, before the review turn.
	var dispute []string
	if lastRejection != nil && !answering {
		var err error
		if _, dispute, err = s.assigneeHandoff(ctx, e.view.ObjectiveID, e.assignee.profile.Username, lastRejection.Message); err != nil {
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
		var err error
		if findings, err = s.reviewFindings(ctx, e); err != nil {
			return err
		}
	}
	purpose, phase := purposeReview, workflowapi.PhaseReviewing
	prompt, continued := reviewPrompt(e, commits)+reviewDelta(changes, findings), reReviewPrompt(e, changes)
	if answering {
		purpose, phase, prompt, continued = purposeRespond, workflowapi.PhaseResponding, respondPrompt, ""
	}
	var note string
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
	verdict, err := s.reviewTurn(ctx, e, phase, purpose, prompt, continued)
	if err != nil {
		return err
	}
	if !answering {
		s.mu.Lock()
		e.lastReviewed = commits
		s.mu.Unlock()
	}
	// A review that ends without a verdict fails; the Director's Retry continues
	// the reviewer's session. A reminder turn is not spent on it.
	if verdict == nil && !answering {
		return fmt.Errorf("%w: %s", erp.IssueReviewMissing, e.reviewer.profile.Name)
	}
	if err := s.verifyReviewed(ctx, e, trees, commits, heads); err != nil {
		return err
	}
	if verdict == nil {
		return nil
	}
	var deliveries []workspace.Delivery
	if verdict.Verdict == collmodel.VerdictApproved {
		deliveries = s.assessDelivery(ctx, e)
	}
	var lastMessage int64
	if verdict.Verdict == collmodel.VerdictChangesRequested {
		if lastMessage, err = s.lastMessage(ctx, e); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.view.ReviewRounds++
	e.verdict = verdict.Verdict
	if verdict.Verdict == collmodel.VerdictApproved {
		e.view.ApprovedReview = verdict.ID
		e.rejection = nil
		e.recordDelivery(deliveries)
		s.recordLocked(e, "review", e.reviewer.profile.Name, "Approved the submitted change")
		return s.persistLocked(e)
	}
	e.submitted, e.view.ApprovedReview = false, ""
	current := rejection{Trees: trees, Message: lastMessage, Runs: len(e.view.Runs)}
	if rejected != nil {
		current.Escalated = repeatedRejection(len(dispute) > 0)
	}
	if current.Escalated != "" {
		current.Since, current.Evidence = rejected.Message, assigneeEvidence(e.view, rejected.Runs)
		e.rejection = &current
		e.trace.Root().Event("review.escalated", map[string]string{
			"classification": current.Escalated,
			"rounds_used":    strconv.Itoa(e.view.ReviewRounds), "evidence": "REVIEWER_REPORTED",
		})
		s.recordLocked(e, "review", e.reviewer.profile.Name, escalationText(current))
		err := errors.Join(erp.IssueReviewUnresolved, s.persistLocked(e))
		if current.Escalated == EscalationDisputed {
			// A disagreement only the Director can settle. An unchanged
			// resubmission without a dispute is no progress: a failure.
			return escalation{err}
		}
		return err
	}
	e.rejection = &current
	s.recordLocked(e, "review", e.reviewer.profile.Name, "Requested changes")
	if err := s.persistLocked(e); err != nil {
		return err
	}
	if e.view.ReviewRounds >= s.maxRounds {
		return fmt.Errorf("%w after %d rounds", erp.IssueReviewRounds, e.view.ReviewRounds)
	}
	return nil
}

// reviewTurn runs one reviewer turn and returns the verdict that turn
// recorded, or nil when it recorded none.
func (s *Service) reviewTurn(ctx context.Context, e *execution, phase workflowapi.Phase, purpose, prompt, continued string) (*collaborationapi.Review, error) {
	report, err := s.turn(ctx, e, &e.reviewer, phase, purpose, prompt, continued)
	if err != nil {
		return nil, err
	}
	reviews, err := s.mailbox.ListReviews(ctx, e.view.ObjectiveID)
	if err != nil {

		return nil, err
	}
	for _, review := range slices.Backward(reviews) {
		if review.TurnID == report.TurnID {
			return &review, nil
		}
	}
	return nil, nil
}

// verifyUnchanged refuses a verdict or acceptance when the worktrees no longer
// hold the captured content.
func (s *Service) verifyUnchanged(ctx context.Context, e *execution, trees []string) error {
	logger := s.log.WithName("Service.verifyUnchanged").WithValues("issue_id", e.request.IssueID)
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

// verifyReviewed refuses the verdict of a review during which the worktrees
// changed, whoever changed them. Nothing is reset or deleted: the Developer
// decides about the changed files on a retry, and the result is reviewed as a
// new snapshot.
func (s *Service) verifyReviewed(ctx context.Context, e *execution, trees, commits, heads []string) error {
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
	s.mu.Lock()
	defer s.mu.Unlock()
	e.submitted, e.verdict, e.view.ApprovedReview = false, "", ""
	s.recordLocked(e, "review", "Runtime", fmt.Sprintf("Verdict discarded. The snapshot under review was %s. %s", strings.Join(commits, ", "), err))
	return err
}

func (s *Service) heads(ctx context.Context, e *execution) ([]string, error) {
	heads := make([]string, len(e.checkouts))
	for i, checkout := range e.checkouts {
		if e.request.CommitPolicy == workmodel.NoCommits {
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

// changedSince names the files that differ from the captured trees, per
// repository, or is empty when every worktree still holds what was captured.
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

func (s *Service) lastMessage(ctx context.Context, e *execution) (int64, error) {
	var last int64
	for {
		messages, err := s.mailbox.ListMessages(ctx, e.view.ObjectiveID, last, 0)
		if err != nil {

			return 0, err
		}
		if len(messages) == 0 {
			return last, nil
		}
		last = messages[len(messages)-1].Seq
	}
}

// capture records the assignee's actual change in every linked repository.
func (s *Service) capture(ctx context.Context, e *execution) error {
	logger := s.log.WithName("Service.capture").WithValues("issue_id", e.request.IssueID)
	snapshots := make([]workspace.Snapshot, len(e.checkouts))
	paths := make([]string, len(e.checkouts))
	// A snapshot commit records a tree at one moment, so capturing the same tree
	// again would name a different commit that no reviewer has seen. A turn that
	// changed nothing, such as an answer to the Director, keeps the snapshot the
	// reviewer approved.
	unchanged := make([]bool, len(e.checkouts))
	s.mu.Lock()
	recorded := slices.Clone(e.trees)
	hasSnapshot := make([]bool, len(e.checkouts))
	for i := range hasSnapshot {
		hasSnapshot[i] = i < len(e.view.Repositories) && e.view.Repositories[i].SnapshotCommit != ""
	}
	s.mu.Unlock()
	for i, checkout := range e.checkouts {
		if e.request.CommitPolicy == workmodel.NoCommits {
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
		snapshot, err := checkout.Capture(ctx, "Agentic Engineering snapshot: "+e.request.IssueKey+" "+e.request.Title)
		if err != nil {
			logger.Error(err, "workspace.Capture", "repository", checkout.Repository.Name)
			return fmt.Errorf("capture change in %s: %w", checkout.Repository.Name, err)
		}
		snapshots[i] = snapshot
		if !snapshot.Changed() {
			continue
		}
		paths[i] = filepath.Join(s.evidenceDir, e.view.ObjectiveID+"-"+snapshot.Commit+".patch")
		if err := writePatch(paths[i], snapshot.Patch); err != nil {
			logger.Error(err, "os.WriteFile", "path", paths[i])
			return fmt.Errorf("write patch evidence: %w", err)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e.trees = make([]string, len(snapshots))
	for i, snapshot := range snapshots {
		if unchanged[i] {
			e.trees[i] = recorded[i]
			continue
		}
		e.trees[i] = snapshot.Tree
		state := &e.view.Repositories[i]
		state.SnapshotCommit, state.Files, state.PatchPath = snapshot.Commit, snapshot.Files, paths[i]
		state.Patch, state.PatchSHA256, state.PatchTruncated = snapshot.Patch, snapshot.PatchSHA256, false
		if len(state.Patch) > maxPatchPreview {
			state.Patch, state.PatchTruncated = strings.ToValidUTF8(state.Patch[:maxPatchPreview], ""), true
		}
		if !snapshot.Changed() {
			state.PatchSHA256 = ""
		}
	}
	return s.persistLocked(e)
}
