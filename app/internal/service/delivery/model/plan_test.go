package delivery

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func repositories(ids ...string) []PlanRepository {
	result := make([]PlanRepository, 0, len(ids))
	for _, id := range ids {
		repository := PlanRepository{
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

func TestBuildPlanOrdersRepositoriesByPathAndBindsARevision(t *testing.T) {
	linked := []string{"a", "b", "c"}
	plan, err := BuildPlan(LocalCommits, " ABC-1: Subject ", repositories("c", "a", "b"), linked)
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(plan.Repositories))
	for _, repository := range plan.Repositories {
		paths = append(paths, repository.Path)
	}
	if !slices.Equal(paths, []string{"/work/a", "/work/b", "/work/c"}) || plan.Subject != "ABC-1: Subject" {
		t.Fatalf("plan = %+v", plan)
	}
	again, err := BuildPlan(LocalCommits, "ABC-1: Subject", repositories("b", "c", "a"), linked)
	if err != nil || again.Revision != plan.Revision || !plan.Matches(again.Revision) || plan.Matches("") {
		t.Fatalf("the revision depends on the order the repositories arrived in: %q %q, %v", plan.Revision, again.Revision, err)
	}
	other, err := BuildPlan(PullRequests, "ABC-1: Subject", repositories("a", "b", "c"), linked)
	if err != nil || other.Revision == plan.Revision {
		t.Fatalf("a different policy kept the revision: %v", err)
	}
}

func TestBuildPlanRefusesWhatCannotBeDelivered(t *testing.T) {
	tests := map[string]struct {
		policy  Policy
		changed []PlanRepository
		linked  []string
		want    string
	}{
		"unknown policy":     {Policy("MERGE_IT"), repositories("a"), []string{"a"}, "unknown policy"},
		"not linked":         {LocalCommits, repositories("a", "ghost"), []string{"a"}, "not linked to the project"},
		"duplicate":          {LocalCommits, append(repositories("a"), repositories("a")...), []string{"a"}, "unique IDs and paths"},
		"missing path":       {LocalCommits, []PlanRepository{{ID: "a"}}, []string{"a"}, "unique IDs and paths"},
		"missing identifier": {LocalCommits, []PlanRepository{{Path: "/work/a"}}, []string{"a"}, "unique IDs and paths"},
	}
	for name, c := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := BuildPlan(c.policy, "subject", c.changed, c.linked)
			if !errors.Is(err, ErrInvalidPlan) || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("BuildPlan() error = %v, want %q", err, c.want)
			}
		})
	}
}
