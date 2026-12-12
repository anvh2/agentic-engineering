package delivery

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func repositories(ids ...string) []Repository {
	result := make([]Repository, 0, len(ids))
	for _, id := range ids {
		repository := Repository{
			ID:             id,
			Name:           id,
			Path:           "/work/" + id,
			BaseCommit:     "base-" + id,
			SnapshotCommit: "snap-" + id,
			PatchSHA256:    "sha-" + id,
			TargetBranch:   "main",
			DeliveryBranch: "delivery/" + id,
		}
		result = append(result, repository)
	}
	return result
}

// D-05: a project declaration is checked at save time by the rules delivery
// applies later.
func TestValidateDependencies(t *testing.T) {
	linked := []string{"lib", "api", "web"}
	edge := func(up, down string) Dependency { return Dependency{Upstream: up, Downstream: down} }
	if err := ValidateDependencies([]Dependency{edge("lib", "api"), edge("api", "web")}, linked); err != nil {
		t.Fatalf("a valid chain was refused: %v", err)
	}
	if err := ValidateDependencies(nil, linked); err != nil {
		t.Fatalf("no dependencies was refused: %v", err)
	}
	for name, c := range map[string]struct {
		declared []Dependency
		want     string
	}{
		"cycle":   {[]Dependency{edge("lib", "api"), edge("api", "lib")}, "cycle through api, lib"},
		"unknown": {[]Dependency{edge("lib", "ghost")}, "repository ghost, which is not linked"},
		"self":    {[]Dependency{edge("lib", "lib")}, "cannot depend on itself"},
		"twice":   {[]Dependency{edge("lib", "api"), edge("lib", "api")}, "more than once"},
	} {
		err := ValidateDependencies(c.declared, linked)
		if !errors.Is(err, ErrInvalidPlan) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
	}
}

func TestBuildPlanStages(t *testing.T) {
	linked := []string{"api", "lib", "web", "tools"}
	declared := []Dependency{
		{Upstream: "lib", Downstream: "api"},
		{Upstream: "api", Downstream: "web"},
	}
	plan, err := BuildPlan(PullRequests, "DLV-01: fixture", repositories("web", "api", "lib", "tools"), linked, declared)
	if err != nil {
		t.Fatalf("BuildPlan() error = %v", err)
	}
	want := [][]string{{"lib", "tools"}, {"api"}, {"web"}}
	if !slices.EqualFunc(plan.Stages, want, slices.Equal[[]string]) {
		t.Fatalf("Stages = %v, want %v", plan.Stages, want)
	}
	if plan.Stage("api") != 1 || plan.Stage("missing") != -1 {
		t.Fatalf("Stage() = %d, %d", plan.Stage("api"), plan.Stage("missing"))
	}
}

func TestBuildPlanIndependentRepositoriesShareAStage(t *testing.T) {
	plan, err := BuildPlan(LocalCommits, "DLV-01: fixture", repositories("b", "a", "c"), []string{"a", "b", "c"}, nil)
	if err != nil {
		t.Fatalf("BuildPlan() error = %v", err)
	}
	if len(plan.Stages) != 1 || !slices.Equal(plan.Stages[0], []string{"a", "b", "c"}) {
		t.Fatalf("independent repositories must deliver together: %v", plan.Stages)
	}
}

func TestBuildPlanRejects(t *testing.T) {
	linked := []string{"a", "b", "c"}
	tests := []struct {
		name     string
		policy   Policy
		changed  []Repository
		declared []Dependency
	}{
		{name: "unknown policy", policy: "SHIP_IT", changed: repositories("a")},
		{
			name:     "cycle",
			policy:   PullRequests,
			changed:  repositories("a", "b"),
			declared: []Dependency{{Upstream: "a", Downstream: "b"}, {Upstream: "b", Downstream: "a"}},
		},
		{
			name:     "longer cycle",
			policy:   PullRequests,
			changed:  repositories("a"),
			declared: []Dependency{{Upstream: "a", Downstream: "b"}, {Upstream: "b", Downstream: "c"}, {Upstream: "c", Downstream: "a"}},
		},
		{
			name:     "self dependency",
			policy:   PullRequests,
			changed:  repositories("a"),
			declared: []Dependency{{Upstream: "a", Downstream: "a"}},
		},
		{
			name:     "unknown upstream",
			policy:   PullRequests,
			changed:  repositories("a"),
			declared: []Dependency{{Upstream: "zzz", Downstream: "a"}},
		},
		{
			name:     "unknown downstream",
			policy:   PullRequests,
			changed:  repositories("a"),
			declared: []Dependency{{Upstream: "a", Downstream: "zzz"}},
		},
		{
			name:     "duplicate",
			policy:   PullRequests,
			changed:  repositories("a", "b"),
			declared: []Dependency{{Upstream: "a", Downstream: "b"}, {Upstream: "a", Downstream: "b"}},
		},
		{name: "unlinked repository", policy: PullRequests, changed: repositories("outsider")},
		{
			name:    "duplicate repository",
			policy:  PullRequests,
			changed: append(repositories("a"), repositories("a")...),
		},
		{
			name:     "unknown gate kind",
			policy:   PullRequests,
			changed:  repositories("a", "b"),
			declared: []Dependency{{Upstream: "a", Downstream: "b", Kinds: []GateKind{"WISHFUL"}}},
		},
		{
			name:     "package gate without version",
			policy:   PullRequests,
			changed:  repositories("a", "b"),
			declared: []Dependency{{Upstream: "a", Downstream: "b", Kinds: []GateKind{PackagePublished}, Module: "example.com/a"}},
		},
		{
			name:    "option injection",
			policy:  PullRequests,
			changed: repositories("a", "b"),
			declared: []Dependency{{
				Upstream:   "a",
				Downstream: "b",
				Kinds:      []GateKind{VersionAvailable},
				Module:     "--output=x",
				Version:    "v1.0.0",
			}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := BuildPlan(test.policy, "DLV-01: fixture", test.changed, linked, test.declared)
			if !errors.Is(err, ErrInvalidPlan) {
				t.Fatalf("BuildPlan() error = %v, want ErrInvalidPlan", err)
			}
		})
	}
}

func TestBuildPlanCycleThroughUnchangedRepositoryIsStillRejected(t *testing.T) {
	declared := []Dependency{{Upstream: "a", Downstream: "b"}, {Upstream: "b", Downstream: "a"}}
	if _, err := BuildPlan(PullRequests, "DLV-01: fixture", repositories("c"), []string{"a", "b", "c"}, declared); !errors.Is(err, ErrInvalidPlan) {
		t.Fatalf("a broken project declaration must not depend on what one attempt changed: %v", err)
	}
}

func TestBuildPlanDropsDependenciesOnUnchangedRepositories(t *testing.T) {
	declared := []Dependency{{Upstream: "lib", Downstream: "api"}}
	plan, err := BuildPlan(PullRequests, "DLV-01: fixture", repositories("api"), []string{"lib", "api"}, declared)
	if err != nil {
		t.Fatalf("BuildPlan() error = %v", err)
	}
	if len(plan.Dependencies) != 0 || len(plan.Stages) != 1 {
		t.Fatalf("an unchanged upstream has nothing to deliver: %+v", plan)
	}
}

func TestDependencyNormalize(t *testing.T) {
	dependency := Dependency{
		Upstream:   "lib",
		Downstream: "api",
		Kinds:      []GateKind{VersionAvailable, PackagePublished, VersionAvailable},
		Module:     "example.com/lib",
		Version:    "v1.2.3",
	}
	got, err := dependency.Normalize()
	if err != nil {
		t.Fatalf("Normalize() error = %v", err)
	}
	if want := []GateKind{UpstreamMerge, PackagePublished, VersionAvailable}; !slices.Equal(got.Kinds, want) {
		t.Fatalf("Kinds = %v, want %v", got.Kinds, want)
	}
}

func TestPlanRevisionBindsReviewedContent(t *testing.T) {
	linked := []string{"a", "b"}
	build := func(mutate func([]Repository)) Plan {
		changed := repositories("a", "b")
		mutate(changed)
		plan, err := BuildPlan(PullRequests, "DLV-01: fixture", changed, linked, nil)
		if err != nil {
			t.Fatalf("BuildPlan() error = %v", err)
		}
		return plan
	}
	base := build(func([]Repository) {})
	if again := build(func([]Repository) {}); !again.Matches(base.Revision) {
		t.Fatal("equal input must give an equal revision")
	}
	for name, mutate := range map[string]func([]Repository){
		"snapshot": func(r []Repository) { r[0].SnapshotCommit = "other" },
		"patch":    func(r []Repository) { r[1].PatchSHA256 = "other" },
		"base":     func(r []Repository) { r[0].BaseCommit = "other" },
		"target":   func(r []Repository) { r[0].TargetBranch = "release" },
		"branch":   func(r []Repository) { r[1].DeliveryBranch = "delivery/other" },
	} {
		if build(mutate).Matches(base.Revision) {
			t.Errorf("changing the %s did not change the revision the Director reviewed", name)
		}
	}
	if base.Matches("") {
		t.Fatal("an empty revision must never match")
	}
}
