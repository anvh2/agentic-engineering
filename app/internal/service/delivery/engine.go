package delivery

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

var (
	userinfo = regexp.MustCompile(`(?i)\b(https?|ssh)://[^/@\s]+@`)
	tokens   = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	spaces   = regexp.MustCompile(`\s+`)
)

const maxFailureText = 300

type stepResult struct {
	moved bool
	again bool
}

func sanitize(err error) string {
	text := userinfo.ReplaceAllString(err.Error(), "$1://***@")
	text = tokens.ReplaceAllString(text, "***")
	text = strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	if len(text) > maxFailureText {
		text = strings.ToValidUTF8(text[:maxFailureText], "") + "…"
	}
	return text
}

func classify(err error) (models.RecoveryClass, string) {
	if errors.Is(err, workspace.ErrSnapshotChanged) || errors.Is(err, workspace.ErrUnsafeName) {
		return models.RecoveryClassReviewRequired, "The reviewed change is no longer what was reviewed. Run the issue again so the new change is reviewed."
	}
	if errors.Is(err, workspace.ErrBranchConflict) {
		return models.RecoveryClassRetryable, "Rename or delete the existing branch that holds other content, then retry."
	}
	return models.RecoveryClassRetryable, "Resolve the cause shown above, then retry."
}

func shortID(id string) string { return id[:min(12, len(id))] }

func reviewedOf(r models.DeliveryRepository) workspace.Reviewed {
	return reviewed(r.BaseCommit, r.SnapshotCommit, r.PatchChecksum)
}

func succeeded(r models.DeliveryRepository, kind models.DeliveryOperationKind) (models.DeliveryOperationData, bool) {
	state, ok := r.Metadata.Operations[kind]
	if !ok || state.Status != models.DeliveryOperationStatusSucceeded || state.Result == nil {
		return models.DeliveryOperationData{}, false
	}
	return *state.Result, true
}

func (s *service) Drive(ctx context.Context, deliveryID int64) error {
	logger := s.log.WithName("Delivery.Drive").WithValues("delivery_id", deliveryID)
	var issueID int64
	defer func() {
		if issueID != 0 {
			s.notify(issueID)
		}
	}()
	for range maxPasses {
		if err := ctx.Err(); err != nil {
			return err
		}
		delivery, err := s.store.Delivery(ctx, deliveryID)
		if err != nil {
			logger.Error(err, "Store.Delivery")
			return err
		}
		issueID = delivery.IssueID
		if delivery.Status == models.DeliveryStatusPlanned {
			return nil
		}
		if delivery.Status == models.DeliveryStatusCompleted {
			if hook := s.completedHook(); hook != nil {
				hook(delivery.IssueID, delivery.AttemptID, delivery.Policy)
			}
			return nil
		}
		moved, err := s.runRepositories(ctx, delivery)
		if err != nil {
			return err
		}
		if !moved {
			return nil
		}
	}
	return nil
}

func hasWork(r models.DeliveryRepository) bool {
	return r.Status == models.DeliveryRepositoryStatusPending || r.Status == models.DeliveryRepositoryStatusRunning
}

func (s *service) runRepositories(ctx context.Context, delivery api.Delivery) (bool, error) {
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		moved    bool
		firstErr error
	)
	slots := make(chan struct{}, s.parallelism)
	for _, repository := range delivery.Repositories {
		if !hasWork(repository) {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			progressed, err := s.advance(ctx, delivery.ID, repository.ID)
			mu.Lock()
			defer mu.Unlock()
			moved = moved || progressed
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}()
	}
	wg.Wait()
	return moved, firstErr
}

func (s *service) repository(ctx context.Context, deliveryID, repositoryID int64) (api.Delivery, models.DeliveryRepository, error) {
	logger := s.log.WithName("Delivery.repository").WithValues("delivery_id", deliveryID)
	delivery, err := s.store.Delivery(ctx, deliveryID)
	if err != nil {
		logger.Error(err, "Store.Delivery")
		return api.Delivery{}, models.DeliveryRepository{}, err
	}
	for _, repository := range delivery.Repositories {
		if repository.ID == repositoryID {
			return delivery, repository, nil
		}
	}
	return api.Delivery{}, models.DeliveryRepository{}, erp.DeliveryNotFound
}

func (s *service) advance(ctx context.Context, deliveryID, repositoryID int64) (bool, error) {
	unlock := s.lockRepository(repositoryID)
	defer unlock()
	moved := false
	for range 16 {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		delivery, repository, err := s.repository(ctx, deliveryID, repositoryID)
		if err != nil {
			return moved, err
		}
		result, err := s.step(ctx, delivery, repository)
		moved = moved || result.moved
		if err != nil {
			return moved, err
		}
		if !result.again {
			return moved, nil
		}
	}
	return moved, nil
}

func (s *service) step(ctx context.Context, d api.Delivery, r models.DeliveryRepository) (stepResult, error) {
	if r.Status == models.DeliveryRepositoryStatusPending {
		return s.start(ctx, d, r)
	}
	if r.Status != models.DeliveryRepositoryStatusRunning {
		return stepResult{}, nil
	}
	if d.Policy == models.DeliveryPolicyExportPatches {
		return s.export(ctx, d, r)
	}
	if _, committed := succeeded(r, models.DeliveryOperationKindCommit); committed && d.Policy == models.DeliveryPolicyPullRequests {
		return s.publish(ctx, d, r)
	}
	return s.commit(ctx, d, r)
}

func (s *service) move(ctx context.Context, d api.Delivery, r models.DeliveryRepository, to models.DeliveryRepositoryStatus, recovery *models.DeliveryRecovery, kind models.DeliveryEventKind, summary string) error {
	logger := s.log.WithName("Delivery.move").WithValues("repository_id", r.ID, "from", r.Status, "to", to)
	change := api.Change{
		ID:       r.ID,
		From:     r.Status,
		To:       to,
		Recovery: recovery,
		Event:    &models.DeliveryEvent{Kind: kind, Actor: models.ActorRuntime, Summary: summary},
	}
	if _, err := s.store.ChangeRepository(ctx, change); err != nil {
		logger.Error(err, "Store.ChangeRepository")
		return err
	}
	s.notify(d.IssueID)
	return nil
}

func recovered() *models.DeliveryRecovery {
	return &models.DeliveryRecovery{Class: models.RecoveryClassNone}
}

func (s *service) fail(ctx context.Context, d api.Delivery, r models.DeliveryRepository, class models.RecoveryClass, reason, next string) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	recovery := &models.DeliveryRecovery{Class: class, FailureReason: reason, NextAction: next}
	err := s.move(ctx, d, r, models.DeliveryRepositoryStatusFailed, recovery, models.DeliveryEventKindFailed, reason)
	return stepResult{moved: true}, err
}

func (s *service) block(ctx context.Context, d api.Delivery, r models.DeliveryRepository, class models.RecoveryClass, reason, next string) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	recovery := &models.DeliveryRecovery{Class: class, FailureReason: reason, NextAction: next}
	err := s.move(ctx, d, r, models.DeliveryRepositoryStatusBlocked, recovery, models.DeliveryEventKindBlocked, reason)
	return stepResult{moved: true}, err
}

func (s *service) failOperation(ctx context.Context, d api.Delivery, r models.DeliveryRepository, kind models.DeliveryOperationKind, cause error) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	logger := s.log.WithName("Delivery.failOperation").WithValues("repository_id", r.ID, "operation", kind)
	class, next := classify(cause)
	reason := fmt.Sprintf("%s failed: %s", strings.ToLower(strings.ReplaceAll(string(kind), "_", " ")), sanitize(cause))
	if err := s.store.FinishOperation(ctx, r.ID, kind, models.DeliveryOperationStatusFailed, nil, reason); err != nil {
		logger.Error(err, "Store.FinishOperation")
		return stepResult{}, err
	}
	return s.fail(ctx, d, r, class, reason, next)
}

// blockOperation closes the started operation as FAILED before blocking the
// repository, so the ledger never keeps a PENDING entry for a delivery that
// stopped.
func (s *service) blockOperation(ctx context.Context, d api.Delivery, r models.DeliveryRepository, kind models.DeliveryOperationKind, reason, next string) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	if err := s.store.FinishOperation(ctx, r.ID, kind, models.DeliveryOperationStatusFailed, nil, reason); err != nil {
		s.log.WithName("Delivery.blockOperation").Error(err, "Store.FinishOperation", "repository_id", r.ID, "operation", kind)
		return stepResult{}, err
	}
	return s.block(ctx, d, r, models.RecoveryClassReviewRequired, reason, next)
}

func (s *service) begin(ctx context.Context, r models.DeliveryRepository, kind models.DeliveryOperationKind, intent models.DeliveryOperationData) (api.Operation, error) {
	operation, err := s.store.StartOperation(ctx, r.ID, kind, intent)
	if err != nil {
		s.log.WithName("Delivery.begin").Error(err, "Store.StartOperation", "repository_id", r.ID, "operation", kind)
		return api.Operation{}, err
	}
	return operation, nil
}

func (s *service) finish(ctx context.Context, r models.DeliveryRepository, kind models.DeliveryOperationKind, result models.DeliveryOperationData) error {
	err := s.store.FinishOperation(ctx, r.ID, kind, models.DeliveryOperationStatusSucceeded, &result, "")
	if err != nil {
		s.log.WithName("Delivery.finish").Error(err, "Store.FinishOperation", "repository_id", r.ID, "operation", kind)
		return err
	}
	return nil
}

func (s *service) start(ctx context.Context, d api.Delivery, r models.DeliveryRepository) (stepResult, error) {
	kind, summary := models.DeliveryEventKindCommitStarted, "Committing the reviewed change on "+r.DeliveryBranch+"."
	if d.Policy == models.DeliveryPolicyExportPatches {
		kind, summary = models.DeliveryEventKindExportStarted, "Exporting the reviewed patch."
	}
	if d.Policy == models.DeliveryPolicyKeepIsolated {
		return stepResult{}, nil
	}
	err := s.move(ctx, d, r, models.DeliveryRepositoryStatusRunning, nil, kind, summary)
	return stepResult{moved: true, again: err == nil}, err
}

func (s *service) export(ctx context.Context, d api.Delivery, r models.DeliveryRepository) (stepResult, error) {
	logger := s.log.WithName("Delivery.export").WithValues("repository_id", r.ID)
	destination := s.patchPath(d.ID, r)
	operation, err := s.begin(ctx, r, models.DeliveryOperationKindExportPatch, models.DeliveryOperationData{Path: destination})
	if err != nil {
		return stepResult{}, err
	}
	if operation.Status != models.DeliveryOperationStatusSucceeded || s.git.VerifyPatchFile(destination, r.PatchChecksum) != nil {
		if err := s.git.ExportPatch(ctx, r.Path, reviewedOf(r), destination); err != nil {
			logger.Error(err, "Git.ExportPatch")
			return s.failOperation(ctx, d, r, models.DeliveryOperationKindExportPatch, err)
		}
		if err := s.git.VerifyPatchFile(destination, r.PatchChecksum); err != nil {
			logger.Error(err, "Git.VerifyPatchFile")
			return s.failOperation(ctx, d, r, models.DeliveryOperationKindExportPatch, err)
		}
	}
	if err := s.finish(ctx, r, models.DeliveryOperationKindExportPatch, models.DeliveryOperationData{Path: destination}); err != nil {
		return stepResult{}, err
	}
	err = s.move(ctx, d, r, models.DeliveryRepositoryStatusCompleted, recovered(), models.DeliveryEventKindPatchExported,
		"Exported the reviewed patch to "+destination+".")
	return stepResult{moved: true}, err
}

func (s *service) commit(ctx context.Context, d api.Delivery, r models.DeliveryRepository) (stepResult, error) {
	logger := s.log.WithName("Delivery.commit").WithValues("repository_id", r.ID)
	intent := models.DeliveryOperationData{
		Branch:  r.DeliveryBranch,
		At:      s.now().UTC().Truncate(time.Second),
		Message: fmt.Sprintf("%s\n\nDelivered by Antra from the reviewed snapshot %s.\n", d.Subject, r.SnapshotCommit),
	}
	operation, err := s.begin(ctx, r, models.DeliveryOperationKindCommit, intent)
	if err != nil {
		return stepResult{}, err
	}
	commit, err := s.git.CommitBranch(ctx, r.Path, reviewedOf(r), operation.Intent.Branch, operation.Intent.Message, operation.Intent.At)
	if err != nil {
		logger.Error(err, "Git.CommitBranch")
		return s.failOperation(ctx, d, r, models.DeliveryOperationKindCommit, err)
	}
	if err := s.finish(ctx, r, models.DeliveryOperationKindCommit, models.DeliveryOperationData{Commit: commit}); err != nil {
		return stepResult{}, err
	}
	summary := "Committed the reviewed change on " + r.DeliveryBranch + " (" + shortID(commit) + ")."
	if d.Policy == models.DeliveryPolicyLocalCommits {
		err = s.move(ctx, d, r, models.DeliveryRepositoryStatusCompleted, recovered(), models.DeliveryEventKindCommitted, summary)
		return stepResult{moved: true}, err
	}
	err = s.move(ctx, d, r, models.DeliveryRepositoryStatusRunning, nil, models.DeliveryEventKindCommitted, summary)
	return stepResult{moved: true, again: err == nil}, err
}

func (s *service) publish(ctx context.Context, d api.Delivery, r models.DeliveryRepository) (stepResult, error) {
	logger := s.log.WithName("Delivery.publish").WithValues("repository_id", r.ID)
	if !d.RemoteAuthorized {
		return s.fail(ctx, d, r, models.RecoveryClassReviewRequired, "Remote delivery was not authorized for this acceptance.", "Accept the change again with remote delivery authorized.")
	}
	committed, _ := succeeded(r, models.DeliveryOperationKindCommit)
	origin, err := s.git.ResolveRemote(ctx, r.Path, r.TargetBranch)
	var repository remote.Repository
	if err == nil {
		repository, err = remote.ParseRepository(origin.URL)
	}
	if err != nil {
		logger.Error(err, "Git.ResolveRemote")
		return s.fail(ctx, d, r, models.RecoveryClassRetryable, "The repository has no usable GitHub remote: "+sanitize(err), "Configure a GitHub remote for the target branch, then retry.")
	}
	intent := models.DeliveryOperationData{Remote: origin.Name, Commit: committed.Commit, Branch: r.DeliveryBranch}
	push, err := s.begin(ctx, r, models.DeliveryOperationKindPush, intent)
	if err != nil {
		return stepResult{}, err
	}
	if push.Status != models.DeliveryOperationStatusSucceeded {
		head, err := s.git.RemoteRef(ctx, r.Path, origin, "refs/heads/"+r.DeliveryBranch)
		if err != nil {
			logger.Error(err, "Git.RemoteRef")
			return s.failOperation(ctx, d, r, models.DeliveryOperationKindPush, err)
		}
		if head != "" && head != committed.Commit {
			return s.failOperation(ctx, d, r, models.DeliveryOperationKindPush, workspace.ErrBranchConflict)
		}
		if head == "" {
			if err := s.git.Push(ctx, r.Path, origin, committed.Commit, r.DeliveryBranch); err != nil {
				logger.Error(err, "Git.Push")
				return s.failOperation(ctx, d, r, models.DeliveryOperationKindPush, err)
			}
		}
		if err := s.finish(ctx, r, models.DeliveryOperationKindPush, models.DeliveryOperationData{Commit: committed.Commit}); err != nil {
			return stepResult{}, err
		}
	}
	return s.openPullRequest(ctx, d, r, repository, committed.Commit)
}

func (s *service) openPullRequest(ctx context.Context, d api.Delivery, r models.DeliveryRepository, repository remote.Repository, commit string) (stepResult, error) {
	logger := s.log.WithName("Delivery.openPullRequest").WithValues("repository_id", r.ID)
	intent := models.DeliveryOperationData{Base: r.TargetBranch, Head: r.DeliveryBranch}
	if _, err := s.begin(ctx, r, models.DeliveryOperationKindCreatePullRequest, intent); err != nil {
		return stepResult{}, err
	}
	pr, found, err := s.provider.FindPullRequest(ctx, repository, r.DeliveryBranch)
	if err != nil {
		logger.Error(err, "Provider.FindPullRequest")
		return s.failOperation(ctx, d, r, models.DeliveryOperationKindCreatePullRequest, err)
	}
	if !found {
		pr, err = s.provider.CreateDraft(ctx, remote.CreateRequest{
			Repository: repository,
			Base:       r.TargetBranch,
			Head:       r.DeliveryBranch,
			Title:      d.Subject,
			Body:       "Delivered by Antra from the reviewed snapshot " + r.SnapshotCommit + ".\n\nThis is a draft. Review, checks and merge happen on GitHub.",
		})
		if err != nil {
			logger.Error(err, "Provider.CreateDraft")
			return s.failOperation(ctx, d, r, models.DeliveryOperationKindCreatePullRequest, err)
		}
	}
	if pr.State == remote.Closed {
		return s.blockOperation(ctx, d, r, models.DeliveryOperationKindCreatePullRequest, fmt.Sprintf("Pull request #%d was closed without merging.", pr.Number), "Open a new delivery from a new review.")
	}
	if pr.Head != commit {
		return s.blockOperation(ctx, d, r, models.DeliveryOperationKindCreatePullRequest, fmt.Sprintf("Pull request #%d has head %s, not the reviewed commit %s.", pr.Number, shortID(pr.Head), shortID(commit)), "The content changed after review. Run the issue again so it is reviewed.")
	}
	result := models.DeliveryOperationData{Number: pr.Number, URL: pr.URL, Head: pr.Head}
	if err := s.finish(ctx, r, models.DeliveryOperationKindCreatePullRequest, result); err != nil {
		return stepResult{}, err
	}
	err = s.move(ctx, d, r, models.DeliveryRepositoryStatusCompleted, recovered(), models.DeliveryEventKindPROpened,
		fmt.Sprintf("Opened draft pull request #%d: %s", pr.Number, pr.URL))
	return stepResult{moved: true}, err
}
