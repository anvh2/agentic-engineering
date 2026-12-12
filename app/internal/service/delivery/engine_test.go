package delivery

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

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

func TestDependenciesOrderTheDelivery(t *testing.T) {
	b := newBed(t, "lib", "api")
	dependency := delivery.Dependency{Upstream: "lib", Downstream: "api"}
	group := b.accept(delivery.LocalCommits, false, dependency)
	if group.Plan.Stage("lib") != 0 || group.Plan.Stage("api") != 1 {
		t.Fatalf("stages = %v", group.Plan.Stages)
	}
	b.drive()
	if b.repo("lib").Status != delivery.Completed || b.repo("api").Status != delivery.Completed {
		t.Fatalf("lib %s, api %s", b.repo("lib").Status, b.repo("api").Status)
	}
	var libDone, apiStart int64
	for _, event := range b.events() {
		switch {
		case event.Kind == "COMMITTED" && strings.HasSuffix(event.RepositoryPath, "/lib"):
			libDone = event.Seq
		case event.Kind == "COMMIT_STARTED" && strings.HasSuffix(event.RepositoryPath, "/api"):
			apiStart = event.Seq
		}
	}
	if libDone == 0 || apiStart == 0 || apiStart < libDone {
		t.Fatalf("api started (event %d) before lib was delivered (event %d)", apiStart, libDone)
	}
	if gate := b.repo("api").Gates[0]; gate.Status != delivery.GatePassed {
		t.Fatalf("gate = %+v", gate)
	}
}

func TestFailedUpstreamBlocksDownstreamAndRecoveryResumesIt(t *testing.T) {
	b := newBed(t, "lib", "api")
	b.accept(delivery.LocalCommits, false, delivery.Dependency{Upstream: "lib", Downstream: "api"})
	b.git.setFail("commit", "lib", errors.New("disk full"))
	b.drive()
	lib, api := b.repo("lib"), b.repo("api")
	if lib.Status != delivery.Failed || !lib.Recovery.RetryAllowed() || !strings.Contains(lib.Recovery.Reason, "disk full") {
		t.Fatalf("lib = %+v", lib)
	}
	if api.Status != delivery.Blocked || api.Recovery.Class != delivery.RecoveryWaiting || api.Recovery.RetryAllowed() {
		t.Fatalf("api = %+v", api)
	}
	if b.group().Status != delivery.GroupFailed || b.issueStatus() != workmodel.InReview {
		t.Fatalf("group %s, issue %s", b.group().Status, b.issueStatus())
	}
	if err := b.service.Retry(b.ctx, issueUID, api.Path, "1"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("a repository that waits for its upstream was retried directly: %v", err)
	}
	if err := b.service.Retry(b.ctx, issueUID, lib.Path, "7"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("a retry of a failure the Director did not review was accepted: %v", err)
	}
	b.git.setFail("commit", "lib", nil)
	if err := b.service.Retry(b.ctx, issueUID, lib.Path, "1"); err != nil {
		t.Fatal(err)
	}
	b.waitFor("the retried delivery to complete", func() bool { return b.group().Status == delivery.GroupCompleted })
	if b.issueStatus() != workmodel.Done {
		t.Fatalf("issue = %s", b.issueStatus())
	}
	if err := b.service.Retry(b.ctx, issueUID, lib.Path, "1"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("a retry of a completed delivery was accepted: %v", err)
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
