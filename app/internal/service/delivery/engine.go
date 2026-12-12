package deliveries

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
)

// stepResult says what one step of a repository's state machine did.
type stepResult struct {
	// moved is true when the repository changed status or evidence.
	moved bool
	// again asks for the next step right away.
	again bool
}

var (
	userinfo = regexp.MustCompile(`(?i)\b(https?|ssh)://[^/@\s]+@`)
	tokens   = regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})\b`)
	spaces   = regexp.MustCompile(`\s+`)
)

const maxFailureText = 300

// sanitize turns an error into text safe to store and show: no credentials in
// URLs, no provider tokens, bounded length.
func sanitize(err error) string {
	text := userinfo.ReplaceAllString(err.Error(), "$1://***@")
	text = tokens.ReplaceAllString(text, "***")
	text = strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	if len(text) > maxFailureText {
		text = strings.ToValidUTF8(text[:maxFailureText], "") + "…"
	}
	return text
}

// classify decides whether a failed operation can be retried. Content that
// changed after review can never be retried safely.
func classify(err error) (delivery.RecoveryClass, string) {
	if errors.Is(err, workspace.ErrSnapshotChanged) || errors.Is(err, workspace.ErrUnsafeName) {
		return delivery.RecoveryReviewRequired, "The reviewed change is no longer what was reviewed. Run the issue again so the new change is reviewed."
	}
	if errors.Is(err, workspace.ErrBranchConflict) {
		return delivery.RecoveryRetryable, "Rename or delete the existing branch that holds other content, then retry."
	}
	return delivery.RecoveryRetryable, "Resolve the cause shown above, then retry."
}

func shortID(id string) string { return id[:min(12, len(id))] }

func reviewedOf(r delivery.RepositoryDelivery) workspace.Reviewed {
	return reviewed(r.BaseCommit, r.SnapshotCommit, r.PatchSHA256)
}

func pointer[T any](value T) *T { return &value }

// Drive runs delivery passes of a group until nothing more can progress
// without waiting for the remote, a gate or the Director. A failure of one
// repository is recorded on it and never stops its siblings.
func (s *Service) Drive(ctx context.Context, groupUID string) error {
	return s.pass(ctx, groupUID, false)
}

func (s *Service) pass(ctx context.Context, groupUID string, force bool) error {
	logger := s.log.WithName("Service.pass").WithValues("group", groupUID)
	issueUID := ""
	defer func() {
		if issueUID != "" {
			s.notify(issueUID)
		}
	}()
	for range maxPasses {
		if err := ctx.Err(); err != nil {
			return err
		}
		group, err := s.store.DeliveryGroup(ctx, groupUID)
		if err != nil {
			logger.Error(err, "Store.DeliveryGroup")
			return err
		}
		if s.isHeld(group.IssueUID) {
			return erp.IssueRecordUnreadable
		}
		issueUID = group.IssueUID
		gates, err := s.evaluateGates(ctx, group, force)
		if err != nil {
			return err
		}
		resumed, err := s.resumeWaiting(ctx, group)
		if err != nil {
			return err
		}
		if gates || resumed {
			if group, err = s.store.DeliveryGroup(ctx, groupUID); err != nil {
				logger.Error(err, "Store.DeliveryGroup")
				return err
			}
		}
		moved, err := s.runRepositories(ctx, group)
		if err != nil {
			return err
		}
		if !gates && !resumed && !moved {
			return nil
		}
	}
	return nil
}

// runRepositories advances every repository that has work, in parallel up to
// the configured bound. Dependency order is enforced by gates, not by a
// sequence here, so independent repositories never wait for each other.
func (s *Service) runRepositories(ctx context.Context, group delivery.Group) (bool, error) {
	var (
		wg       sync.WaitGroup
		mu       sync.Mutex
		moved    bool
		firstErr error
	)
	slots := make(chan struct{}, s.parallelism)
	for _, repository := range group.Repositories {
		if !s.hasWork(repository) {
			continue
		}
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			progressed, err := s.advance(ctx, group.UID, repository.UID)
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

// hasWork reports whether a repository can take a step now. Pull requests are
// read only when their scheduled check is due.
func (s *Service) hasWork(r delivery.RepositoryDelivery) bool {
	switch r.Status {
	case delivery.Pending, delivery.Preparing, delivery.Committing, delivery.Pushing, delivery.Merging:
		return true
	case delivery.PROpen, delivery.Verifying, delivery.ReadyToMerge:
		return s.due(r)
	default:
		return false
	}
}

func (s *Service) due(r delivery.RepositoryDelivery) bool {
	if r.NextCheckAt == "" {
		return true
	}
	at, err := time.Parse(time.RFC3339Nano, r.NextCheckAt)
	return err != nil || !at.After(s.now())
}

// advance takes steps of one repository until it waits. Its state machine is
// serialized by the repository's lock.
func (s *Service) advance(ctx context.Context, groupUID, repositoryUID string) (bool, error) {
	logger := s.log.WithName("Service.advance").WithValues("group", groupUID, "repository", repositoryUID)
	unlock := s.lockRepository(repositoryUID)
	defer unlock()
	moved := false
	for range 16 {
		if err := ctx.Err(); err != nil {
			return moved, err
		}
		group, err := s.store.DeliveryGroup(ctx, groupUID)
		if err != nil {
			logger.Error(err, "Store.DeliveryGroup")
			return moved, err
		}
		repository, ok := group.RepositoryByUID(repositoryUID)
		if !ok {
			return moved, erp.DeliveryNotFound
		}
		result, err := s.step(ctx, group, repository)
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

func (s *Service) step(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	switch r.Status {
	case delivery.Pending:
		return s.start(ctx, g, r)
	case delivery.Preparing:
		return s.export(ctx, g, r)
	case delivery.Committing:
		return s.commit(ctx, g, r)
	case delivery.Pushing:
		return s.publish(ctx, g, r)
	case delivery.PROpen, delivery.Verifying, delivery.ReadyToMerge:
		return s.verify(ctx, g, r)
	case delivery.Merging:
		return s.merge(ctx, g, r)
	default:
		return stepResult{}, nil
	}
}

// move writes one status change with its audit event.
func (s *Service) move(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, to delivery.RepositoryStatus, set delivery.Fields, event delivery.Event) (delivery.RepositoryDelivery, error) {
	logger := s.log.WithName("Service.move").WithValues("repository", r.Path, "from", r.Status, "to", to)
	updated, err := s.store.ChangeRepository(ctx, delivery.Change{UID: r.UID, From: r.Status, To: to, Set: set, Event: event})
	if err != nil {
		logger.Error(err, "Store.ChangeRepository")
		return r, err
	}
	s.notify(g.IssueUID)
	return updated, nil
}

func (s *Service) nextCheck(after time.Duration) *time.Time {
	return pointer(s.now().Add(after))
}

// fail records a failed repository. It preserves what completed elsewhere and
// clears any merge authorization: a retry needs a new one. A cancelled context
// is a shutdown, not a failure of the delivery.
func (s *Service) fail(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, class delivery.RecoveryClass, reason, next string) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	set := delivery.Fields{
		Recovery:            &delivery.Recovery{Class: class, Reason: reason, NextAction: next},
		MergeAuthorizedHead: pointer(""),
		NextCheckAt:         pointer(time.Time{}),
	}
	_, err := s.move(ctx, g, r, delivery.Failed, set, delivery.Event{Kind: "FAILED", Actor: delivery.ActorRuntime, Summary: reason})
	return stepResult{moved: true}, err
}

// block records a repository that cannot proceed until its blocker resolves.
func (s *Service) block(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, class delivery.RecoveryClass, reason, next string) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	set := delivery.Fields{
		Recovery:            &delivery.Recovery{Class: class, Reason: reason, NextAction: next},
		MergeAuthorizedHead: pointer(""),
		NextCheckAt:         pointer(time.Time{}),
	}
	_, err := s.move(ctx, g, r, delivery.Blocked, set, delivery.Event{Kind: "BLOCKED", Actor: delivery.ActorRuntime, Summary: reason})
	return stepResult{moved: true}, err
}

// failOperation closes an operation as failed and fails the repository.
func (s *Service) failOperation(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, kind delivery.OperationKind, cause error) (stepResult, error) {
	class, next := classify(cause)
	return s.refuseOperation(ctx, g, r, kind, delivery.Recovery{Class: class, Reason: sanitize(cause), NextAction: next})
}

// refuseOperation records a started operation as failed, with the recovery the
// Director is offered.
func (s *Service) refuseOperation(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, kind delivery.OperationKind, recovery delivery.Recovery) (stepResult, error) {
	if err := ctx.Err(); err != nil {
		return stepResult{}, err
	}
	logger := s.log.WithName("Service.refuseOperation").WithValues("repository", r.Path, "operation", kind)
	reason := fmt.Sprintf("%s failed: %s", strings.ToLower(strings.ReplaceAll(string(kind), "_", " ")), recovery.Reason)
	if err := s.store.FinishOperation(ctx, r.UID, kind, delivery.OperationFailed, nil, reason); err != nil {
		logger.Error(err, "Store.FinishOperation")
		return stepResult{}, err
	}
	return s.fail(ctx, g, r, recovery.Class, reason, recovery.NextAction)
}

func (s *Service) begin(ctx context.Context, r delivery.RepositoryDelivery, kind delivery.OperationKind, intent any) (delivery.Operation, error) {
	logger := s.log.WithName("Service.begin").WithValues("repository", r.Path, "operation", kind)
	data, err := json.Marshal(intent)
	if err != nil {
		logger.Error(err, "json.Marshal")
		return delivery.Operation{}, err
	}
	operation, err := s.store.StartOperation(ctx, r.UID, kind, data)
	if err != nil {
		logger.Error(err, "Store.StartOperation")
		return delivery.Operation{}, err
	}
	return operation, nil
}

func (s *Service) finish(ctx context.Context, r delivery.RepositoryDelivery, kind delivery.OperationKind, result any) error {
	logger := s.log.WithName("Service.finish").WithValues("repository", r.Path, "operation", kind)
	data, err := json.Marshal(result)
	if err != nil {
		logger.Error(err, "json.Marshal")
		return err
	}
	if err := s.store.FinishOperation(ctx, r.UID, kind, delivery.OperationSucceeded, data, ""); err != nil {
		logger.Error(err, "Store.FinishOperation")
		return err
	}
	return nil
}

// start begins a pending repository. Under a policy that publishes nothing
// remote, a repository waits until its upstream repositories were delivered:
// that is the deterministic stage order. A pull request delivery opens its
// pull requests at once, and its gates hold the merge instead.
func (s *Service) start(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	if !g.Policy.Remote() {
		waiting, failedUpstream := upstreamWait(r)
		if failedUpstream != "" {
			return s.block(ctx, g, r, delivery.RecoveryWaiting, "Upstream repository "+failedUpstream+" failed. This delivery resumes when it is delivered.", "Recover the upstream repository first.")
		}
		if waiting {
			return stepResult{}, nil
		}
	}
	switch g.Policy {
	case delivery.ExportPatches:
		_, err := s.move(ctx, g, r, delivery.Preparing, delivery.Fields{}, delivery.Event{Kind: "EXPORT_STARTED", Actor: delivery.ActorRuntime, Summary: "Exporting the reviewed patch."})
		return stepResult{moved: true, again: err == nil}, err
	case delivery.LocalCommits, delivery.PullRequests:
		_, err := s.move(ctx, g, r, delivery.Committing, delivery.Fields{}, delivery.Event{Kind: "COMMIT_STARTED", Actor: delivery.ActorRuntime, Summary: "Committing the reviewed change on " + r.DeliveryBranch + "."})
		return stepResult{moved: true, again: err == nil}, err
	default:
		return stepResult{}, nil
	}
}

// upstreamWait reports whether an upstream gate is still pending, and the path
// of an upstream whose delivery failed.
func upstreamWait(r delivery.RepositoryDelivery) (bool, string) {
	waiting := false
	for _, gate := range r.Gates {
		if gate.Kind != delivery.UpstreamMerge {
			continue
		}
		if gate.Status == delivery.GateBlocked {
			return true, gate.UpstreamPath
		}
		waiting = waiting || gate.Status != delivery.GatePassed
	}
	return waiting, ""
}

type exportIntent struct {
	Path string `json:"path"`
}

// export writes the verified patch. It is idempotent: an interrupted export is
// simply done again, and the file is checked against the reviewed digest.
func (s *Service) export(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	logger := s.log.WithName("Service.export").WithValues("repository", r.Path)
	destination := s.patchPath(g.UID, r)
	operation, err := s.begin(ctx, r, delivery.ExportPatch, exportIntent{Path: destination})
	if err != nil {
		return stepResult{}, err
	}
	if operation.Status != delivery.OperationSucceeded || s.git.VerifyPatchFile(destination, r.PatchSHA256) != nil {
		if err := s.git.ExportPatch(ctx, r.Path, reviewedOf(r), destination); err != nil {
			logger.Error(err, "Git.ExportPatch")
			return s.failOperation(ctx, g, r, delivery.ExportPatch, err)
		}
		if err := s.git.VerifyPatchFile(destination, r.PatchSHA256); err != nil {
			logger.Error(err, "Git.VerifyPatchFile")
			return s.failOperation(ctx, g, r, delivery.ExportPatch, err)
		}
	}
	if err := s.finish(ctx, r, delivery.ExportPatch, exportIntent{Path: destination}); err != nil {
		return stepResult{}, err
	}
	set := delivery.Fields{PatchPath: pointer(destination), Recovery: &delivery.Recovery{Class: delivery.RecoveryNone}}
	_, err = s.move(ctx, g, r, delivery.Completed, set, delivery.Event{Kind: "PATCH_EXPORTED", Actor: delivery.ActorRuntime, Summary: "Exported the reviewed patch to " + destination + "."})
	return stepResult{moved: true}, err
}

type commitIntent struct {
	Branch  string    `json:"branch"`
	At      time.Time `json:"at"`
	Message string    `json:"message"`
}

type commitResult struct {
	Commit string `json:"commit"`
}

// commit creates the delivery commit. Its time and message are fixed by the
// first start, so repeating it after an interruption yields the same commit.
func (s *Service) commit(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	logger := s.log.WithName("Service.commit").WithValues("repository", r.Path)
	message := fmt.Sprintf("%s\n\nDelivered by Agentic Engineering from the reviewed snapshot %s.\n", g.Plan.Subject, r.SnapshotCommit)
	operation, err := s.begin(ctx, r, delivery.Commit, commitIntent{Branch: r.DeliveryBranch, At: s.now().UTC().Truncate(time.Second), Message: message})
	if err != nil {
		return stepResult{}, err
	}
	var intent commitIntent
	if err := json.Unmarshal(operation.Intent, &intent); err != nil {
		logger.Error(err, "json.Unmarshal")
		return stepResult{}, err
	}
	commit, err := s.git.CommitBranch(ctx, r.Path, reviewedOf(r), intent.Branch, intent.Message, intent.At)
	if err != nil {
		logger.Error(err, "Git.CommitBranch")
		return s.failOperation(ctx, g, r, delivery.Commit, err)
	}
	if err := s.finish(ctx, r, delivery.Commit, commitResult{Commit: commit}); err != nil {
		return stepResult{}, err
	}
	set := delivery.Fields{DeliveryCommit: pointer(commit)}
	if g.Policy == delivery.LocalCommits {
		set.Recovery = &delivery.Recovery{Class: delivery.RecoveryNone}
		_, err = s.move(ctx, g, r, delivery.Completed, set, delivery.Event{Kind: "COMMITTED", Actor: delivery.ActorRuntime, Summary: "Committed the reviewed change on " + r.DeliveryBranch + " (" + shortID(commit) + ")."})
		return stepResult{moved: true}, err
	}
	_, err = s.move(ctx, g, r, delivery.Pushing, set, delivery.Event{Kind: "COMMITTED", Actor: delivery.ActorRuntime, Summary: "Committed the reviewed change on " + r.DeliveryBranch + " (" + shortID(commit) + ")."})
	return stepResult{moved: true, again: err == nil}, err
}

type pushIntent struct {
	Remote string `json:"remote"`
	Commit string `json:"commit"`
	Branch string `json:"branch"`
}

type pullRequestIntent struct {
	Base string `json:"base"`
	Head string `json:"head"`
}

// repositoryOf resolves a repository's remote and its provider repository.
func (s *Service) repositoryOf(ctx context.Context, r delivery.RepositoryDelivery) (workspace.Remote, remote.Repository, error) {
	logger := s.log.WithName("Service.repositoryOf").WithValues("repository", r.Path)
	origin, err := s.git.ResolveRemote(ctx, r.Path, r.TargetBranch)
	if err != nil {
		logger.Error(err, "Git.ResolveRemote")
		return workspace.Remote{}, remote.Repository{}, err
	}
	repository, err := remote.ParseRepository(origin.URL)
	if err != nil {
		logger.V(1).Info("the remote is not supported")
		return workspace.Remote{}, remote.Repository{}, err
	}
	return origin, repository, nil
}

// publish pushes the delivery branch and opens the draft pull request. Both
// steps reconcile with the remote before they act, so a repeat after a crash
// finds the branch and the pull request instead of making new ones.
func (s *Service) publish(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery) (stepResult, error) {
	logger := s.log.WithName("Service.publish").WithValues("repository", r.Path)
	if g.RemoteAuthorization != delivery.RemotePushAndDraftPR {
		return s.fail(ctx, g, r, delivery.RecoveryReviewRequired, "Remote delivery was not authorized for this acceptance.", "Accept the change again with remote delivery authorized.")
	}
	origin, repository, err := s.repositoryOf(ctx, r)
	if err != nil {
		return s.fail(ctx, g, r, delivery.RecoveryRetryable, "The repository has no usable GitHub remote: "+sanitize(err), "Configure a GitHub remote for the target branch, then retry.")
	}
	push, err := s.begin(ctx, r, delivery.Push, pushIntent{Remote: origin.Name, Commit: r.DeliveryCommit, Branch: r.DeliveryBranch})
	if err != nil {
		return stepResult{}, err
	}
	if push.Status != delivery.OperationSucceeded {
		head, err := s.git.RemoteRef(ctx, r.Path, origin, "refs/heads/"+r.DeliveryBranch)
		if err != nil {
			logger.Error(err, "Git.RemoteRef")
			return s.failOperation(ctx, g, r, delivery.Push, err)
		}
		if head != "" && head != r.DeliveryCommit {
			return s.failOperation(ctx, g, r, delivery.Push, workspace.ErrBranchConflict)
		}
		if head == "" {
			if err := s.git.Push(ctx, r.Path, origin, r.DeliveryCommit, r.DeliveryBranch); err != nil {
				logger.Error(err, "Git.Push")
				return s.failOperation(ctx, g, r, delivery.Push, err)
			}
		}
		if err := s.finish(ctx, r, delivery.Push, commitResult{Commit: r.DeliveryCommit}); err != nil {
			return stepResult{}, err
		}
	}
	return s.openPullRequest(ctx, g, r, repository)
}

func (s *Service) openPullRequest(ctx context.Context, g delivery.Group, r delivery.RepositoryDelivery, repository remote.Repository) (stepResult, error) {
	logger := s.log.WithName("Service.openPullRequest").WithValues("repository", r.Path)
	if _, err := s.begin(ctx, r, delivery.CreatePullRequest, pullRequestIntent{Base: r.TargetBranch, Head: r.DeliveryBranch}); err != nil {
		return stepResult{}, err
	}
	pr, found, err := s.provider.FindPullRequest(ctx, repository, r.DeliveryBranch)
	if err != nil {
		logger.Error(err, "Provider.FindPullRequest")
		return s.failOperation(ctx, g, r, delivery.CreatePullRequest, err)
	}
	if !found {
		pr, err = s.provider.CreateDraft(ctx, remote.CreateRequest{
			Repository: repository,
			Base:       r.TargetBranch,
			Head:       r.DeliveryBranch,
			Title:      g.Plan.Subject,
			Body:       "Delivered by Agentic Engineering from the reviewed snapshot " + r.SnapshotCommit + ".\n\nThis draft is merged only after separate authorization of its exact head.",
		})
		if err != nil {
			logger.Error(err, "Provider.CreateDraft")
			return s.failOperation(ctx, g, r, delivery.CreatePullRequest, err)
		}
	}
	if pr.State == remote.Closed {
		return s.block(ctx, g, r, delivery.RecoveryReviewRequired, fmt.Sprintf("Pull request #%d was closed without merging.", pr.Number), "Open a new delivery from a new review.")
	}
	if pr.Head != r.DeliveryCommit {
		return s.block(ctx, g, r, delivery.RecoveryReviewRequired, fmt.Sprintf("Pull request #%d has head %s, not the reviewed commit %s.", pr.Number, shortID(pr.Head), shortID(r.DeliveryCommit)), "The content changed after review. Run the issue again so it is reviewed.")
	}
	if err := s.finish(ctx, r, delivery.CreatePullRequest, pr.Number); err != nil {
		return stepResult{}, err
	}
	set := delivery.Fields{
		PullRequest: &delivery.PullRequestRecord{Number: pr.Number, URL: pr.URL, Head: pr.Head},
		CI:          pointer(delivery.Unknown),
		Approvals:   pointer(delivery.Unknown),
		Protection:  pointer(delivery.Unknown),
		NextCheckAt: pointer(s.now()),
		Recovery:    &delivery.Recovery{Class: delivery.RecoveryNone},
	}
	_, err = s.move(ctx, g, r, delivery.PROpen, set, delivery.Event{Kind: "PR_OPENED", Actor: delivery.ActorRuntime, Summary: fmt.Sprintf("Opened draft pull request #%d.", pr.Number)})
	return stepResult{moved: true, again: err == nil}, err
}
