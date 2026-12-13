package delivery

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

func (b *bed) waitFor(what string, condition func() bool) {
	b.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			b.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestKeepIsolatedAcceptsWithoutPublishing(t *testing.T) {
	b := newBed(t, "api", "web")
	before := b.checkoutState("api")
	group := b.accept(delivery.KeepIsolated, false)
	if group.Status != delivery.GroupCompleted || b.issueStatus() != workmodel.Done {
		t.Fatalf("group %s, issue %s: acceptance without publishing completes at once", group.Status, b.issueStatus())
	}
	b.drive()
	for _, id := range []string{"api", "web"} {
		repository := b.repo(id)
		if repository.Status != delivery.Completed || repository.PatchPath != "" || repository.DeliveryCommit != "" {
			t.Fatalf("%s = %+v", id, repository)
		}
	}
	if b.checkoutState("api") != before {
		t.Fatal("the original checkout changed")
	}
}

func TestExportPatchesWritesTheReviewedPatchAndLeavesTheCheckoutUntouched(t *testing.T) {
	b := newBed(t, "api", "web")
	before := map[string]string{"api": b.checkoutState("api"), "web": b.checkoutState("web")}
	group := b.accept(delivery.ExportPatches, false)
	if group.Status != delivery.GroupPending || b.issueStatus() != workmodel.InReview {
		t.Fatalf("group %s, issue %s: a patch export is not delivered by acceptance", group.Status, b.issueStatus())
	}
	b.drive()
	for _, id := range []string{"api", "web"} {
		repository := b.repo(id)
		if repository.Status != delivery.Completed || repository.PatchPath == "" {
			t.Fatalf("%s = %+v", id, repository)
		}
		data, err := os.ReadFile(repository.PatchPath)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != b.repos[id].reviewed.PatchSHA256 {
			t.Fatalf("%s: the exported patch is not the reviewed patch", id)
		}
		if after := b.checkoutState(id); after != before[id] {
			t.Fatalf("%s: the original checkout changed:\n%s\n--- after ---\n%s", id, before[id], after)
		}
	}
	b.service.mu.Lock()
	retained := len(b.service.locks)
	b.service.mu.Unlock()
	if retained != 0 {
		t.Fatalf("completed patch export retained %d repository locks", retained)
	}
	if b.issueStatus() != workmodel.Done {
		t.Fatalf("issue = %s, want DONE once every patch is exported", b.issueStatus())
	}
}

func TestLocalCommitsCreateDedicatedBranchesWithoutTouchingTheCheckout(t *testing.T) {
	b := newBed(t, "api")
	before := b.checkoutState("api")
	b.accept(delivery.LocalCommits, false)
	b.drive()
	repository := b.repo("api")
	if repository.Status != delivery.Completed || repository.DeliveryCommit == "" || !strings.HasPrefix(repository.DeliveryBranch, "delivery/dlv-01-a1-api") {
		t.Fatalf("api = %+v", repository)
	}
	dir := b.repos["api"].dir
	if got := git(t, dir, "rev-parse", "refs/heads/"+repository.DeliveryBranch); got != repository.DeliveryCommit {
		t.Fatalf("branch = %s, want %s", got, repository.DeliveryCommit)
	}
	if git(t, dir, "rev-parse", repository.DeliveryCommit+"^") != b.repos["api"].reviewed.Base ||
		git(t, dir, "rev-parse", repository.DeliveryCommit+"^{tree}") != git(t, dir, "rev-parse", b.repos["api"].reviewed.Snapshot+"^{tree}") {
		t.Fatal("the delivery commit is not the reviewed content on the reviewed base")
	}
	if after := b.checkoutState("api"); after != before {
		t.Fatalf("the original checkout changed:\n%s\n--- after ---\n%s", before, after)
	}
	if out := git(t, b.repos["api"].remote, "for-each-ref", "refs/heads/delivery"); out != "" {
		t.Fatalf("a local delivery published a branch: %s", out)
	}
	if b.provider.creates != 0 {
		t.Fatal("a local delivery opened a pull request")
	}
}

func TestPrepareRefusesChangedContentAndStalePlans(t *testing.T) {
	b := newBed(t, "api")
	in := b.input(1)
	preview, err := b.service.Preview(b.ctx, in, delivery.LocalCommits)
	if err != nil || len(preview.Blockers) != 0 {
		t.Fatalf("Preview() = %+v, %v", preview, err)
	}
	if err := b.service.Prepare(b.ctx, in, deliveryapi.Choice{Policy: delivery.LocalCommits, PlanRevision: "not-the-reviewed-plan"}); !errors.Is(err, erp.DeliveryPlanChanged) {
		t.Fatalf("a plan the Director did not review was accepted: %v", err)
	}
	if err := b.service.Prepare(b.ctx, in, deliveryapi.Choice{Policy: "FORCE_PUSH", PlanRevision: preview.Revision}); !errors.Is(err, erp.DeliveryInvalid) {
		t.Fatalf("an unknown policy was accepted: %v", err)
	}
	tampered := b.input(1)
	tampered.Repositories[0].PatchSHA256 = strings.Repeat("0", 64)
	view, err := b.service.Preview(b.ctx, tampered, delivery.LocalCommits)
	if err != nil || len(view.Blockers) != 1 || !strings.Contains(view.Blockers[0], "reviewed snapshot changed") {
		t.Fatalf("Preview() of changed content = %+v, %v", view, err)
	}
	if err := b.service.Prepare(b.ctx, tampered, deliveryapi.Choice{Policy: delivery.LocalCommits, PlanRevision: view.Revision}); !errors.Is(err, erp.DeliveryInvalid) {
		t.Fatalf("changed reviewed content was accepted for delivery: %v", err)
	}
	if _, err := b.db.IssueDelivery(b.ctx, issueUID, 0); err == nil {
		t.Fatal("a refused acceptance left a delivery behind")
	}
}

func TestChangedSnapshotFailsOnlyItsRepositoryAndNeedsANewReview(t *testing.T) {
	b := newBed(t, "api", "web")
	b.accept(delivery.LocalCommits, false)
	b.git.setFail("commit", "api", workspace.ErrSnapshotChanged)
	b.drive()
	api, web := b.repo("api"), b.repo("web")
	if api.Status != delivery.Failed || api.Recovery.Class != delivery.RecoveryReviewRequired || api.Recovery.RetryAllowed() {
		t.Fatalf("api = %+v", api)
	}
	if web.Status != delivery.Completed || web.DeliveryCommit == "" {
		t.Fatalf("a failure in one repository stopped its sibling: %+v", web)
	}
	if got := b.group().Status; got != delivery.PartialSuccess || b.issueStatus() != workmodel.InReview {
		t.Fatalf("group %s, issue %s: partial success must not complete the issue", got, b.issueStatus())
	}
	if err := b.service.Retry(b.ctx, issueUID, api.Path, "1"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("content that changed after review was retried: %v", err)
	}
}

func TestIndependentRepositoriesDeliverInParallel(t *testing.T) {
	b := newBed(t, "api", "web", "tools")
	b.git.barrier = newBarrier(3)
	b.accept(delivery.LocalCommits, false)
	b.drive()
	for _, id := range []string{"api", "web", "tools"} {
		if got := b.repo(id).Status; got != delivery.Completed {
			t.Fatalf("%s = %s: independent repositories must be delivered together", id, got)
		}
	}
}

func TestPullRequestsNeedExplicitRemoteAuthorization(t *testing.T) {
	b := newBed(t, "api")
	in := b.input(1)
	preview, err := b.service.Preview(b.ctx, in, delivery.PullRequests)
	if err != nil || len(preview.Blockers) != 0 {
		t.Fatalf("Preview() = %+v, %v", preview, err)
	}
	err = b.service.Prepare(b.ctx, in, deliveryapi.Choice{Policy: delivery.PullRequests, PlanRevision: preview.Revision})
	if !errors.Is(err, erp.DeliveryNotAuthorized) {
		t.Fatalf("Prepare() without remote authorization = %v", err)
	}
	if _, err := b.db.IssueDelivery(b.ctx, issueUID, 0); err == nil {
		t.Fatal("a refused acceptance left a delivery behind")
	}
	if git(t, b.repos["api"].remote, "for-each-ref", "refs/heads/delivery") != "" || b.provider.creates != 0 {
		t.Fatal("something remote happened without authorization")
	}
}

// The delivery ends at the draft pull request: the repository is complete, the
// issue is done, and nothing polls or merges. GitHub owns review and merge.
func TestPullRequestDeliveryEndsAtTheDraftPullRequest(t *testing.T) {
	b := newBed(t, "api", "web")
	before := b.checkoutState("api")
	b.accept(delivery.PullRequests, true)
	b.drive()
	for _, id := range []string{"api", "web"} {
		repository := b.repo(id)
		if repository.Status != delivery.Completed || repository.PullRequest.Number == 0 || repository.PullRequest.Head != repository.DeliveryCommit {
			t.Fatalf("%s = %+v", id, repository)
		}
		if got := git(t, b.repos[id].remote, "rev-parse", "refs/heads/"+repository.DeliveryBranch); got != repository.DeliveryCommit {
			t.Fatalf("%s: remote branch = %s, want the reviewed delivery commit %s", id, got, repository.DeliveryCommit)
		}
		if !b.provider.byBranch[repository.DeliveryBranch].Draft {
			t.Fatalf("%s: the pull request must stay a draft", id)
		}
	}
	if b.group().Status != delivery.GroupCompleted || b.issueStatus() != workmodel.Done {
		t.Fatalf("group %s, issue %s", b.group().Status, b.issueStatus())
	}
	opened := 0
	for _, event := range b.events() {
		if event.Kind == "PR_OPENED" && event.Actor == delivery.ActorRuntime {
			opened++
		}
	}
	if opened != 2 {
		t.Fatalf("PR_OPENED recorded %d times", opened)
	}
	if after := b.checkoutState("api"); after != before {
		t.Fatal("the original checkout changed")
	}
	// A later pass has nothing to do: no polling, no second push or pull request.
	b.clock.Advance(time.Hour)
	b.drive()
	if b.provider.creates != 2 || b.git.pushes["api"] != 1 || b.git.pushes["web"] != 1 {
		t.Fatalf("pull requests %d, pushes %v: a completed delivery was repeated", b.provider.creates, b.git.pushes)
	}
}

func TestAPushFailureIsRetryableWithoutRedoingTheCommit(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.PullRequests, true)
	b.git.setFail("push", "api", errors.New("remote: the network dropped"))
	b.drive()
	failed := b.repo("api")
	if failed.Status != delivery.Failed || !failed.Recovery.RetryAllowed() || failed.DeliveryCommit == "" {
		t.Fatalf("api = %+v", failed)
	}
	if b.provider.creates != 0 || b.issueStatus() != workmodel.InReview {
		t.Fatalf("pull requests %d, issue %s: a failed push must open nothing", b.provider.creates, b.issueStatus())
	}
	if err := b.service.Retry(b.ctx, issueUID, failed.Path, "7"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("a retry of a failure the Director did not review was accepted: %v", err)
	}
	b.git.setFail("push", "api", nil)
	if err := b.service.Retry(b.ctx, issueUID, failed.Path, strconv.Itoa(failed.Recovery.Revision)); err != nil {
		t.Fatal(err)
	}
	b.waitFor("the retried delivery to complete", func() bool { return b.group().Status == delivery.GroupCompleted })
	done := b.repo("api")
	if done.Status != delivery.Completed || done.DeliveryCommit != failed.DeliveryCommit || done.PullRequest.Number != 1 {
		t.Fatalf("api = %+v", done)
	}
	if b.issueStatus() != workmodel.Done {
		t.Fatalf("issue = %s", b.issueStatus())
	}
	if err := b.service.Retry(b.ctx, issueUID, failed.Path, "1"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("a retry of a completed delivery was accepted: %v", err)
	}
}

func TestACrashAfterPushNeitherPushesNorOpensTwice(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.PullRequests, true)
	b.git.crash["push:api"] = true
	if err := b.service.Drive(b.service.ctx, b.group().UID); err == nil {
		t.Fatal("a crash was reported as success")
	}
	if got := b.repo("api"); got.Status != delivery.Pushing {
		t.Fatalf("api = %+v: the interrupted push must stay resumable", got)
	}
	b.restart()
	b.drive()
	repository := b.repo("api")
	if repository.Status != delivery.Completed || b.provider.creates != 1 {
		t.Fatalf("api = %+v, pull requests created %d", repository, b.provider.creates)
	}
	if b.git.pushes["api"] != 1 {
		t.Fatalf("pushed %d times: a restart must find the branch already published", b.git.pushes["api"])
	}
}

func TestACrashAfterPullRequestCreationFindsItAgain(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.PullRequests, true)
	b.provider.crashNew = b.git.cancel
	if err := b.service.Drive(b.service.ctx, b.group().UID); err == nil {
		t.Fatal("a crash was reported as success")
	}
	b.restart()
	b.drive()
	repository := b.repo("api")
	if repository.Status != delivery.Completed || repository.PullRequest.Number != 1 || b.provider.creates != 1 {
		t.Fatalf("api = %+v, pull requests created %d: a second one was opened", repository, b.provider.creates)
	}
	if pending, _ := b.db.PendingOperations(b.ctx); len(pending) != 0 {
		t.Fatalf("operations left unresolved: %+v", pending)
	}
}

// A pull request whose head is not the reviewed commit, or that was closed, is
// never credited to this delivery; the content needs a new review.
func TestAPullRequestThatIsNotTheReviewedCommitIsNotDelivered(t *testing.T) {
	for name, tamper := range map[string]func(pr *remote.PullRequest){
		"another head": func(pr *remote.PullRequest) { pr.Head = strings.Repeat("c", 40) },
		"closed":       func(pr *remote.PullRequest) { pr.State = remote.Closed },
	} {
		t.Run(name, func(t *testing.T) {
			b := newBed(t, "api")
			b.accept(delivery.PullRequests, true)
			b.git.crash["push:api"] = true
			if err := b.service.Drive(b.service.ctx, b.group().UID); err == nil {
				t.Fatal("a crash was reported as success")
			}
			branch := b.repo("api").DeliveryBranch
			pr, err := b.provider.CreateDraft(b.ctx, remote.CreateRequest{Head: branch, Base: "main"})
			if err != nil {
				t.Fatal(err)
			}
			tamper(&pr)
			b.provider.byBranch[branch] = pr
			b.restart()
			b.drive()
			got := b.repo("api")
			if got.Status != delivery.Blocked || got.Recovery.Class != delivery.RecoveryReviewRequired || got.Recovery.RetryAllowed() {
				t.Fatalf("api = %+v", got)
			}
			if got.PullRequest.Number != 0 || b.issueStatus() != workmodel.InReview {
				t.Fatalf("pull request %+v, issue %s: foreign content was credited", got.PullRequest, b.issueStatus())
			}
		})
	}
}

func TestFailuresAreSanitizedAndRetryableWithoutRedoingCompletedWork(t *testing.T) {
	b := newBed(t, "api", "web")
	b.accept(delivery.ExportPatches, false)
	secret := errors.New("write failed for https://user:ghp_abcdefghijklmnopqrstuvwxyz0123@github.com/org/api.git token ghp_abcdefghijklmnopqrstuvwxyz0123")
	b.git.setFail("export", "api", secret)
	b.drive()
	api := b.repo("api")
	if api.Status != delivery.Failed || strings.Contains(api.Recovery.Reason, "ghp_") || strings.Contains(api.Recovery.Reason, "user:") {
		t.Fatalf("api = %+v: a credential reached the stored reason", api)
	}
	for _, event := range b.events() {
		if strings.Contains(event.Summary, "ghp_") {
			t.Fatalf("a credential reached the audit trail: %q", event.Summary)
		}
	}
	web := b.repo("web")
	patch, err := os.Stat(web.PatchPath)
	if err != nil || b.group().Status != delivery.PartialSuccess {
		t.Fatalf("web = %+v, %v; group %s", web, err, b.group().Status)
	}
	b.git.setFail("export", "api", nil)
	if err := b.service.Retry(b.ctx, issueUID, api.Path, "1"); err != nil {
		t.Fatal(err)
	}
	b.waitFor("the retry to complete", func() bool { return b.group().Status == delivery.GroupCompleted })
	again, err := os.Stat(web.PatchPath)
	if err != nil || !again.ModTime().Equal(patch.ModTime()) {
		t.Fatalf("a completed repository was delivered again: %v", err)
	}
}

func TestRestartAfterACommitCrashReconcilesWithoutDuplicates(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.LocalCommits, false)
	b.git.crash["commit:api"] = true
	if err := b.service.Drive(b.service.ctx, b.group().UID); err == nil {
		t.Fatal("a crash was reported as success")
	}
	if got := b.repo("api"); got.Status != delivery.Committing || got.DeliveryCommit != "" {
		t.Fatalf("after the crash api = %+v: the interrupted step must stay resumable", got)
	}
	pending, err := b.db.PendingOperations(b.ctx)
	if err != nil || len(pending) != 1 || pending[0].Kind != delivery.Commit {
		t.Fatalf("PendingOperations() = %+v, %v", pending, err)
	}
	branch := b.repo("api").DeliveryBranch
	crashed := git(t, b.repos["api"].dir, "rev-parse", "refs/heads/"+branch)
	b.restart()
	b.drive()
	repository := b.repo("api")
	if repository.Status != delivery.Completed || repository.DeliveryCommit != crashed {
		t.Fatalf("api = %+v, want the commit created before the crash (%s)", repository, crashed)
	}
	if out := git(t, b.repos["api"].dir, "for-each-ref", "refs/heads/delivery"); strings.Count(out, "\n") != 0 {
		t.Fatalf("a restart created another branch: %s", out)
	}
	committed := 0
	for _, event := range b.events() {
		if event.Kind == "COMMITTED" {
			committed++
		}
	}
	if committed != 1 {
		t.Fatalf("the commit was recorded %d times", committed)
	}
	if pending, _ := b.db.PendingOperations(b.ctx); len(pending) != 0 {
		t.Fatalf("operations left unresolved: %+v", pending)
	}
}

func TestNotificationsAnnounceDeliveryChanges(t *testing.T) {
	b := newBed(t, "api")
	b.accept(delivery.LocalCommits, false)
	b.drive()
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.notified) == 0 || b.notified[0] != issueUID {
		t.Fatalf("notified = %v", b.notified)
	}
}
