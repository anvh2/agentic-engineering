package delivery

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// open runs a pull request delivery to the point where its draft is open.
func (b *bed) open(dependencies ...delivery.Dependency) delivery.RepositoryDelivery {
	b.t.Helper()
	b.accept(delivery.PullRequests, true, dependencies...)
	b.drive()
	return b.repo(b.order[len(b.order)-1])
}

// ready lets the provider report a passing head and runs a due check.
func (b *bed) ready(id string) {
	b.t.Helper()
	repository := b.repo(id)
	b.provider.observe(repository.DeliveryBranch, remote.CIPassed, remote.Satisfied, remote.Satisfied)
	b.clock.Advance(2 * time.Minute)
	b.drive()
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

func TestPullRequestFlowMergesOnlyTheExactReviewedHeadAfterSeparateAuthorization(t *testing.T) {
	b := newBed(t, "api")
	before := b.checkoutState("api")
	repository := b.open()
	if repository.Status != delivery.PROpen || repository.PullRequest.Number != 1 || repository.PullRequest.Head != repository.DeliveryCommit {
		t.Fatalf("api = %+v", repository)
	}
	if got := git(t, b.repos["api"].remote, "rev-parse", "refs/heads/"+repository.DeliveryBranch); got != repository.DeliveryCommit {
		t.Fatalf("remote branch = %s, want the reviewed delivery commit %s", got, repository.DeliveryCommit)
	}
	if !b.provider.pull(repository.DeliveryBranch).Draft || len(b.provider.merges) != 0 {
		t.Fatal("the pull request must be an unmerged draft until the merge is authorized")
	}

	// Checks still running: nothing is ready, and nothing noisy is recorded.
	b.clock.Advance(2 * time.Minute)
	b.drive()
	b.clock.Advance(2 * time.Minute)
	b.drive()
	if got := b.repo("api"); got.Status != delivery.PROpen || got.CI != remote.CIPending {
		t.Fatalf("api = %+v", got)
	}
	checks := 0
	for _, event := range b.events() {
		if event.Kind == "CHECKED" {
			checks++
		}
	}
	if checks != 1 {
		t.Fatalf("an unchanged poll was recorded %d times", checks)
	}

	b.ready("api")
	ready := b.repo("api")
	if ready.Status != delivery.ReadyToMerge || ready.CI != remote.CIPassed || ready.Approvals != remote.Satisfied || ready.Protection != remote.Satisfied {
		t.Fatalf("api = %+v", ready)
	}
	if len(b.provider.merges) != 0 {
		t.Fatal("a pull request was merged without separate authorization")
	}
	for _, head := range []string{"", "deadbeef", strings.Repeat("a", 40), b.repos["api"].reviewed.Snapshot} {
		if err := b.service.Merge(b.ctx, issueUID, ready.Path, head); !errors.Is(err, erp.DeliveryNotMergeable) {
			t.Fatalf("Merge(%q) = %v, want a refusal", head, err)
		}
	}
	if len(b.provider.merges) != 0 || b.repo("api").Status != delivery.ReadyToMerge {
		t.Fatal("a refused merge changed something")
	}

	if err := b.service.Merge(b.ctx, issueUID, ready.Path, ready.PullRequest.Head); err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	done := b.repo("api")
	if done.Status != delivery.Completed || done.MergedCommit == "" || done.MergeAuthorizedHead != ready.DeliveryCommit {
		t.Fatalf("api = %+v", done)
	}
	if len(b.provider.merges) != 1 || b.provider.merges[0] != ready.DeliveryCommit || b.provider.ready != 1 {
		t.Fatalf("merges = %v, marked ready %d times", b.provider.merges, b.provider.ready)
	}
	if b.group().Status != delivery.GroupCompleted || b.issueStatus() != workmodel.Done {
		t.Fatalf("group %s, issue %s", b.group().Status, b.issueStatus())
	}
	if after := b.checkoutState("api"); after != before {
		t.Fatal("the original checkout changed")
	}
	authorized := false
	for _, event := range b.events() {
		authorized = authorized || (event.Kind == "MERGE_AUTHORIZED" && event.Actor == delivery.ActorDirector)
	}
	if !authorized {
		t.Fatal("the merge authorization is not in the audit trail")
	}
}

func TestMergeNeedsEveryRequirementOfTheExactHead(t *testing.T) {
	tests := []struct {
		name       string
		ci         string
		approvals  string
		protection string
		status     delivery.RepositoryStatus
	}{
		{
			name:       "checks failed",
			ci:         remote.CIFailed,
			approvals:  remote.Satisfied,
			protection: remote.Satisfied,
			status:     delivery.Blocked,
		},
		{
			name:       "no checks reported",
			ci:         remote.CINone,
			approvals:  remote.Satisfied,
			protection: remote.Satisfied,
			status:     delivery.PROpen,
		},
		{
			name:       "checks running",
			ci:         remote.CIPending,
			approvals:  remote.Satisfied,
			protection: remote.Satisfied,
			status:     delivery.PROpen,
		},
		{
			name:       "approvals missing",
			ci:         remote.CIPassed,
			approvals:  remote.Pending,
			protection: remote.Satisfied,
			status:     delivery.PROpen,
		},
		{
			name:       "changes requested",
			ci:         remote.CIPassed,
			approvals:  remote.ChangesRequested,
			protection: remote.Satisfied,
			status:     delivery.Blocked,
		},
		{
			name:       "branch protection",
			ci:         remote.CIPassed,
			approvals:  remote.Satisfied,
			protection: remote.Blocked,
			status:     delivery.Blocked,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			b := newBed(t, "api")
			repository := b.open()
			b.provider.observe(repository.DeliveryBranch, test.ci, test.approvals, test.protection)
			b.clock.Advance(2 * time.Minute)
			b.drive()
			got := b.repo("api")
			if got.Status != test.status {
				t.Fatalf("status = %s, want %s (%+v)", got.Status, test.status, got.Recovery)
			}
			if err := b.service.Merge(b.ctx, issueUID, got.Path, got.PullRequest.Head); !errors.Is(err, erp.DeliveryNotMergeable) {
				t.Fatalf("Merge() = %v, want a refusal", err)
			}
			if len(b.provider.merges) != 0 {
				t.Fatal("an unmet requirement did not stop the merge")
			}
		})
	}
}

func TestRequirementsAreCheckedAgainAtTheMomentOfMerging(t *testing.T) {
	b := newBed(t, "api")
	b.open()
	b.ready("api")
	ready := b.repo("api")
	// The checks regress after the last poll and before the click.
	b.provider.observe(ready.DeliveryBranch, remote.CIFailed, remote.Satisfied, remote.Satisfied)
	if err := b.service.Merge(b.ctx, issueUID, ready.Path, ready.PullRequest.Head); !errors.Is(err, erp.DeliveryNotMergeable) {
		t.Fatalf("Merge() = %v, want a refusal from the fresh read", err)
	}
	if len(b.provider.merges) != 0 {
		t.Fatal("a stale approval merged a failing head")
	}
}

func TestAHeadChangedAfterReviewNeedsANewReview(t *testing.T) {
	b := newBed(t, "api")
	repository := b.open()
	b.ready("api")
	other := strings.Repeat("c", 40)
	b.provider.pull(repository.DeliveryBranch).Head = other
	b.clock.Advance(2 * time.Minute)
	b.drive()
	got := b.repo("api")
	if got.Status != delivery.Blocked || got.Recovery.Class != delivery.RecoveryReviewRequired || got.Recovery.RetryAllowed() {
		t.Fatalf("api = %+v", got)
	}
	if !strings.Contains(got.Recovery.Reason, "head changed") {
		t.Fatalf("reason = %q", got.Recovery.Reason)
	}
	if err := b.service.Merge(b.ctx, issueUID, got.Path, other); !errors.Is(err, erp.DeliveryNotMergeable) {
		t.Fatalf("Merge() of a head nobody reviewed = %v", err)
	}
	if err := b.service.Retry(b.ctx, issueUID, got.Path, "1"); !errors.Is(err, erp.DeliveryRetryRefused) {
		t.Fatalf("Retry() = %v: changed content can never be retried", err)
	}
	if len(b.provider.merges) != 0 {
		t.Fatal("changed content was merged")
	}
}

func TestMergeFailureClearsTheAuthorizationAndRetryNeedsANewOne(t *testing.T) {
	b := newBed(t, "api")
	b.open()
	b.ready("api")
	ready := b.repo("api")
	b.provider.failMerge = errors.New("the provider refused the merge")
	if err := b.service.Merge(b.ctx, issueUID, ready.Path, ready.PullRequest.Head); !errors.Is(err, erp.DeliveryFailed) {
		t.Fatalf("Merge() = %v", err)
	}
	failed := b.repo("api")
	if failed.Status != delivery.Failed || failed.MergeAuthorizedHead != "" || !failed.Recovery.RetryAllowed() {
		t.Fatalf("api = %+v: a failed merge must clear the authorization", failed)
	}
	b.provider.failMerge = nil
	if err := b.service.Retry(b.ctx, issueUID, failed.Path, strconv.Itoa(failed.Recovery.Revision)); err != nil {
		t.Fatal(err)
	}
	b.waitFor("the retry to reach the pull request again", func() bool {
		got := b.repo("api").Status
		return got == delivery.PROpen || got == delivery.ReadyToMerge
	})
	b.ready("api")
	if len(b.provider.merges) != 0 || b.repo("api").Status != delivery.ReadyToMerge {
		t.Fatalf("a retry merged without a new authorization: merges %v, status %s", b.provider.merges, b.repo("api").Status)
	}
}

func TestProviderOutageIsNotADeliveryFailure(t *testing.T) {
	b := newBed(t, "api")
	b.open()
	b.provider.unreach = true
	b.clock.Advance(2 * time.Minute)
	b.drive()
	if got := b.repo("api"); got.Status != delivery.PROpen {
		t.Fatalf("api = %+v: an unreachable provider is not a failure", got)
	}
	b.provider.unreach = false
	b.ready("api")
	if got := b.repo("api").Status; got != delivery.ReadyToMerge {
		t.Fatalf("status = %s after the provider returned", got)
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
	if repository.Status != delivery.PROpen || b.provider.creates != 1 {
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
	if repository.Status != delivery.PROpen || repository.PullRequest.Number != 1 || b.provider.creates != 1 {
		t.Fatalf("api = %+v, pull requests created %d: a second one was opened", repository, b.provider.creates)
	}
}

func TestACrashMidMergeResumesFromTheProvidersState(t *testing.T) {
	b := newBed(t, "api")
	b.open()
	b.ready("api")
	ready := b.repo("api")
	b.provider.afterMerge = b.git.cancel
	if err := b.service.Merge(b.service.ctx, issueUID, ready.Path, ready.PullRequest.Head); err == nil {
		t.Fatal("a crash was reported as success")
	}
	if got := b.repo("api"); got.Status != delivery.Merging || got.MergeAuthorizedHead != ready.DeliveryCommit {
		t.Fatalf("api = %+v: the merge in flight must stay resumable", got)
	}
	b.restart()
	b.drive()
	done := b.repo("api")
	if done.Status != delivery.Completed || done.MergedCommit == "" || len(b.provider.merges) != 1 {
		t.Fatalf("api = %+v, merges %v: the merge must not be repeated", done, b.provider.merges)
	}
	if b.issueStatus() != workmodel.Done {
		t.Fatalf("issue = %s", b.issueStatus())
	}
}

func TestAPullRequestMergedOutsideTheAppCompletesTheDelivery(t *testing.T) {
	b := newBed(t, "api")
	repository := b.open()
	b.provider.pull(repository.DeliveryBranch).State = remote.Merged
	b.provider.pull(repository.DeliveryBranch).MergeCommit = "merged-elsewhere"
	b.clock.Advance(2 * time.Minute)
	b.drive()
	if got := b.repo("api"); got.Status != delivery.Completed || got.MergedCommit != "merged-elsewhere" {
		t.Fatalf("api = %+v", got)
	}
}

func TestMergedProviderHeadMustMatchTheDelivery(t *testing.T) {
	for _, phase := range []string{"poll", "resume"} {
		t.Run(phase, func(t *testing.T) {
			b := newBed(t, "api")
			r := b.open()
			if phase == "resume" {
				b.ready("api")
				r = b.repo("api")
				// Persist the point after authorization and before a provider result.
				if _, err := b.db.ChangeRepository(b.ctx, delivery.Change{
					UID:  r.UID,
					From: delivery.ReadyToMerge,
					To:   delivery.Merging,
					Set:  delivery.Fields{MergeAuthorizedHead: &r.DeliveryCommit},
				}); err != nil {
					t.Fatal(err)
				}
				b.restart()
			}
			pr := b.provider.pull(r.DeliveryBranch)
			pr.Head, pr.State, pr.MergeCommit = strings.Repeat("c", 40), remote.Merged, "merged-elsewhere"
			b.clock.Advance(2 * time.Minute)
			b.drive()
			got := b.repo("api")
			wantStatus := delivery.Blocked
			if phase == "resume" {
				wantStatus = delivery.Failed
			}
			if got.Status != wantStatus || got.Recovery.Class != delivery.RecoveryReviewRequired || b.issueStatus() != workmodel.InReview {
				t.Fatalf("observed a different merged head: repository %s, recovery %s, issue %s", got.Status, got.Recovery.Class, b.issueStatus())
			}
			if got.MergedCommit != "" || got.MergeAuthorizedHead != "" || len(b.provider.merges) != 0 {
				t.Fatal("a different merged head was credited to this delivery")
			}
		})
	}
}

// The Director approved delivery to one branch. A pull request retargeted on
// the provider is neither merged nor credited while it points elsewhere.
func TestARetargetedPullRequestIsNotDelivered(t *testing.T) {
	retarget := func(b *bed, state remote.State) {
		pr := b.provider.pull(b.repo("api").DeliveryBranch)
		pr.BaseBranch, pr.State = "experimental", state
		if state == remote.Merged {
			pr.MergeCommit = "merged-elsewhere"
		}
	}
	undelivered := func(t *testing.T, b *bed, class delivery.RecoveryClass) {
		t.Helper()
		got := b.repo("api")
		if got.Status != delivery.Blocked && got.Status != delivery.Failed || got.Recovery.Class != class {
			t.Fatalf("repository = %s, recovery = %+v", got.Status, got.Recovery)
		}
		if got.MergedCommit != "" || len(b.provider.merges) != 0 || b.issueStatus() != workmodel.InReview {
			t.Fatalf("credited a merge into another branch: %q, merges %v, issue %s", got.MergedCommit, b.provider.merges, b.issueStatus())
		}
	}
	t.Run("merged elsewhere", func(t *testing.T) {
		b := newBed(t, "api")
		b.open()
		retarget(b, remote.Merged)
		b.clock.Advance(2 * time.Minute)
		b.drive()
		undelivered(t, b, delivery.RecoveryReviewRequired)
	})
	t.Run("open, then restored", func(t *testing.T) {
		b := newBed(t, "api")
		b.open()
		b.ready("api")
		retarget(b, remote.Open)
		b.clock.Advance(2 * time.Minute)
		b.drive()
		undelivered(t, b, delivery.RecoveryRetryable)
		r := b.repo("api")
		b.provider.pull(r.DeliveryBranch).BaseBranch = r.TargetBranch
		if err := b.service.Retry(b.ctx, issueUID, r.Path, strconv.Itoa(r.Recovery.Revision)); err != nil {
			t.Fatal(err)
		}
		b.drive()
		if got := b.repo("api"); got.Status != delivery.ReadyToMerge {
			t.Fatalf("after the target was restored: %s, %+v", got.Status, got.Recovery)
		}
	})
	t.Run("between the check and the authorization", func(t *testing.T) {
		b := newBed(t, "api")
		b.open()
		b.ready("api")
		retarget(b, remote.Open)
		r := b.repo("api")
		if err := b.service.Merge(b.ctx, issueUID, r.Path, r.DeliveryCommit); !errors.Is(err, erp.DeliveryNotMergeable) {
			t.Fatalf("Merge = %v, want it refused", err)
		}
		if len(b.provider.merges) != 0 {
			t.Fatalf("merged into another branch: %v", b.provider.merges)
		}
	})
	t.Run("between the authorization and the merge", func(t *testing.T) {
		b := newBed(t, "api")
		b.open()
		b.ready("api")
		r := b.repo("api")
		if _, err := b.db.ChangeRepository(b.ctx, delivery.Change{
			UID:  r.UID,
			From: delivery.ReadyToMerge,
			To:   delivery.Merging,
			Set:  delivery.Fields{MergeAuthorizedHead: &r.DeliveryCommit},
		}); err != nil {
			t.Fatal(err)
		}
		b.restart()
		retarget(b, remote.Open)
		b.drive()
		undelivered(t, b, delivery.RecoveryRetryable)
	})
	// GitHub can hold a merge to a head but not to a target branch, so this one
	// cannot be prevented. It must not count as the approved delivery.
	t.Run("while the provider merges", func(t *testing.T) {
		b := newBed(t, "api")
		b.open()
		b.ready("api")
		b.provider.retargetTo = "experimental"
		r := b.repo("api")
		if err := b.service.Merge(b.ctx, issueUID, r.Path, r.DeliveryCommit); err != nil && !errors.Is(err, erp.DeliveryFailed) {
			t.Fatal(err)
		}
		b.drive()
		if len(b.provider.merges) != 1 {
			t.Fatalf("merges = %v, want the one that raced", b.provider.merges)
		}
		got := b.repo("api")
		if got.Status != delivery.Failed || got.Recovery.Class != delivery.RecoveryReviewRequired || !strings.Contains(got.Recovery.Reason, "experimental") {
			t.Fatalf("repository = %s, recovery = %+v", got.Status, got.Recovery)
		}
		if got.MergedCommit != "" || b.issueStatus() != workmodel.InReview {
			t.Fatalf("credited a merge into another branch: %q, issue %s", got.MergedCommit, b.issueStatus())
		}
	})
}
