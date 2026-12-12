package deliveries

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

var libDependency = delivery.Dependency{
	Upstream:   "lib",
	Downstream: "api",
	Kinds:      []delivery.GateKind{delivery.PackagePublished, delivery.VersionAvailable},
	Module:     "example.com/lib",
	Version:    "v1.2.3",
}

// gate returns api's gate of the kind.
func (b *bed) gate(kind delivery.GateKind) delivery.Gate {
	b.t.Helper()
	for _, gate := range b.repo("api").Gates {
		if gate.Kind == kind {
			return gate
		}
	}
	b.t.Fatalf("api has no %s gate", kind)
	return delivery.Gate{}
}

const released = "example.com/lib@v1.2.3"

// publish tags the upstream release on its remote, as a release does.
func (b *bed) publish(id string) {
	b.t.Helper()
	dir := b.repos[id].dir
	git(b.t, dir, "tag", "v1.2.3", b.repos[id].reviewed.Base)
	git(b.t, dir, "push", "--quiet", "origin", "v1.2.3")
}

// unpublish deletes the release tag from the remote.
func (b *bed) unpublish(id string) {
	b.t.Helper()
	git(b.t, b.repos[id].dir, "push", "--quiet", "origin", ":refs/tags/v1.2.3")
}

func (b *bed) mergeRepository(id string) {
	b.t.Helper()
	b.ready(id)
	repository := b.repo(id)
	if err := b.service.Merge(b.ctx, issueUID, repository.Path, repository.PullRequest.Head); err != nil {
		b.t.Fatalf("Merge(%s) error = %v", id, err)
	}
}

func TestUpstreamMergePackagePublicationAndVersionAvailabilityAreSeparateGates(t *testing.T) {
	b := newBed(t, "lib", "api")
	b.open(libDependency)
	for _, kind := range []delivery.GateKind{delivery.UpstreamMerge, delivery.PackagePublished, delivery.VersionAvailable} {
		if got := b.gate(kind).Status; got != delivery.GatePending {
			t.Fatalf("%s = %s before anything happened", kind, got)
		}
	}
	if b.repo("lib").Status != delivery.PROpen || b.repo("api").Status != delivery.PROpen {
		t.Fatalf("lib %s, api %s: pull requests open together; gates hold only the merge", b.repo("lib").Status, b.repo("api").Status)
	}

	// api's own checks pass, but its gates do not: it must not become ready.
	b.ready("api")
	if got := b.repo("api").Status; got != delivery.PROpen {
		t.Fatalf("api = %s: a repository with open gates cannot be ready to merge", got)
	}
	api := b.repo("api")
	if err := b.service.Merge(b.ctx, issueUID, api.Path, api.PullRequest.Head); !errors.Is(err, erp.DeliveryNotMergeable) {
		t.Fatalf("Merge() with open gates = %v", err)
	}

	// 1. The upstream merges. Only the merge gate passes.
	b.mergeRepository("lib")
	b.drive()
	if got := b.gate(delivery.UpstreamMerge).Status; got != delivery.GatePassed {
		t.Fatalf("upstream merge gate = %s", got)
	}
	if got := b.gate(delivery.PackagePublished).Status; got != delivery.GatePending || b.gate(delivery.PackagePublished).Detail == "" {
		t.Fatalf("package gate = %+v: a merge is not a release", b.gate(delivery.PackagePublished))
	}
	if got := b.gate(delivery.VersionAvailable).Status; got != delivery.GatePending {
		t.Fatalf("availability gate = %s", got)
	}

	// 2. The release is published. The version is still not resolvable downstream.
	b.publish("lib")
	b.clock.Advance(2 * time.Minute)
	b.drive()
	if b.gate(delivery.PackagePublished).Status != delivery.GatePassed || b.gate(delivery.VersionAvailable).Status != delivery.GatePending {
		t.Fatalf("gates = %+v", b.repo("api").Gates)
	}
	if got := b.repo("api").Status; got != delivery.PROpen {
		t.Fatalf("api = %s: published is not available", got)
	}

	// 3. The version becomes available to api. Now it can be authorized.
	b.registry.set(map[string]bool{released: true})
	b.ready("api")
	if got := b.repo("api").Status; got != delivery.ReadyToMerge {
		t.Fatalf("api = %s after every gate passed", got)
	}
	api = b.repo("api")
	if err := b.service.Merge(b.ctx, issueUID, api.Path, api.PullRequest.Head); err != nil {
		t.Fatalf("Merge() error = %v", err)
	}
	if b.group().Status != delivery.GroupCompleted || b.issueStatus() != workmodel.Done {
		t.Fatalf("group %s, issue %s", b.group().Status, b.issueStatus())
	}
}

func TestGatesNeverRewriteReviewedSourceOrVersions(t *testing.T) {
	b := newBed(t, "lib", "api")
	b.open(libDependency)
	before := b.checkoutState("api")
	reviewed := b.repos["api"].reviewed
	b.mergeRepository("lib")
	b.publish("lib")
	b.registry.set(map[string]bool{released: true})
	b.ready("api")
	api := b.repo("api")
	if api.SnapshotCommit != reviewed.Snapshot || api.PatchSHA256 != reviewed.PatchSHA256 || api.BaseCommit != reviewed.Base {
		t.Fatalf("api = %+v: the reviewed identity moved", api)
	}
	if api.DeliveryCommit != git(t, b.repos["api"].dir, "rev-parse", "refs/heads/"+api.DeliveryBranch) ||
		git(t, b.repos["api"].dir, "rev-parse", api.DeliveryCommit+"^{tree}") != git(t, b.repos["api"].dir, "rev-parse", reviewed.Snapshot+"^{tree}") {
		t.Fatal("the delivery content differs from the reviewed content")
	}
	if b.checkoutState("api") != before {
		t.Fatal("the original checkout changed")
	}
}

func TestAPassedGateNeverRegresses(t *testing.T) {
	b := newBed(t, "lib", "api")
	b.open(libDependency)
	b.mergeRepository("lib")
	b.publish("lib")
	b.clock.Advance(2 * time.Minute)
	b.drive()
	b.unpublish("lib") // the tag later disappears
	b.clock.Advance(2 * time.Minute)
	b.drive()
	if got := b.gate(delivery.PackagePublished).Status; got != delivery.GatePassed {
		t.Fatalf("a passed gate went back to %s", got)
	}
}

func TestPackageGatesDoNotApplyWithoutRemoteDelivery(t *testing.T) {
	b := newBed(t, "lib", "api")
	b.accept(delivery.LocalCommits, false, libDependency)
	b.drive()
	api := b.repo("api")
	if api.Status != delivery.Completed {
		t.Fatalf("api = %+v", api)
	}
	if b.gate(delivery.PackagePublished).Status != delivery.GateNotRequired || b.gate(delivery.VersionAvailable).Status != delivery.GateNotRequired {
		t.Fatalf("gates = %+v: a local delivery publishes no package", api.Gates)
	}
	if b.registry.calls != 0 {
		t.Fatal("the registry was asked about a delivery that publishes nothing")
	}
}

func TestAFailedUpstreamBlocksTheDownstreamGateUntilItRecovers(t *testing.T) {
	b := newBed(t, "lib", "api")
	b.accept(delivery.PullRequests, true, libDependency)
	b.git.setFail("push", "lib", errors.New("remote rejected the push"))
	b.drive()
	if lib := b.repo("lib"); lib.Status != delivery.Failed || !lib.Recovery.RetryAllowed() {
		t.Fatalf("lib = %+v", lib)
	}
	if b.repo("api").Status != delivery.PROpen {
		t.Fatalf("api = %s: an independent step of the downstream still proceeds", b.repo("api").Status)
	}
	if got := b.gate(delivery.UpstreamMerge).Status; got != delivery.GateBlocked {
		t.Fatalf("upstream merge gate = %s, want BLOCKED while its upstream failed", got)
	}
	b.ready("api")
	if got := b.repo("api").Status; got == delivery.ReadyToMerge {
		t.Fatal("a repository became ready while its upstream failed")
	}
	b.git.setFail("push", "lib", nil)
	lib := b.repo("lib")
	if err := b.service.Retry(b.ctx, issueUID, lib.Path, strconv.Itoa(lib.Recovery.Revision)); err != nil {
		t.Fatal(err)
	}
	b.waitFor("lib to reopen its pull request", func() bool { return b.repo("lib").Status == delivery.PROpen })
	b.drive()
	if got := b.gate(delivery.UpstreamMerge).Status; got != delivery.GatePending {
		t.Fatalf("upstream merge gate = %s after the upstream recovered", got)
	}
}
