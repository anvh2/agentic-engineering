package sqlite

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func TestRoleSkillExclusionsAreReplacedPerRoleAndHarness(t *testing.T) {
	ctx := context.Background()
	store, err := OpenStore(ctx, filepath.Join(t.TempDir(), "roles.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SaveRoles(ctx, map[string]string{"Developer": "build", "Reviewer": "review", "Empty": "none"}); err != nil {
		t.Fatal(err)
	}
	for _, save := range []struct {
		role, harness string
		names         []string
	}{
		{"Developer", "CLAUDE", []string{"zeta", "alpha"}},
		{"Developer", "CODEX", []string{"beta"}},
		{"Reviewer", "CLAUDE", []string{"gamma"}},
	} {
		if err := store.SaveRoleSkillExclusions(ctx, save.role, save.harness, save.names); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		role, harness string
		want          []string
	}{
		{"Developer", "CLAUDE", []string{"alpha", "zeta"}},
		{"Developer", "CODEX", []string{"beta"}},
		{"Reviewer", "CLAUDE", []string{"gamma"}},
		{"Reviewer", "CODEX", []string{}},
		{"Empty", "CLAUDE", []string{}},
	} {
		got, err := store.RoleSkillExclusions(ctx, tc.role, tc.harness)
		if err != nil || !slices.Equal(got, tc.want) || got == nil {
			t.Errorf("%s/%s = %v, %v; want %v", tc.role, tc.harness, got, err, tc.want)
		}
	}
	if err := store.SaveRoleSkillExclusions(ctx, "Developer", "CLAUDE", []string{"b", "a", "a"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.RoleSkillExclusions(ctx, "Developer", "CLAUDE"); !slices.Equal(got, []string{"a", "b"}) {
		t.Fatalf("replaced set = %v", got)
	}
	if got, _ := store.RoleSkillExclusions(ctx, "Developer", "CODEX"); !slices.Equal(got, []string{"beta"}) {
		t.Fatalf("other harness changed: %v", got)
	}
	if err := store.SaveRoleSkillExclusions(ctx, "Developer", "CLAUDE", nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.RoleSkillExclusions(ctx, "Developer", "CLAUDE"); len(got) != 0 {
		t.Fatalf("cleared set = %v", got)
	}
	if err := store.SaveRoleSkillExclusions(ctx, "Missing", "CLAUDE", []string{"x"}); err == nil {
		t.Fatal("saved exclusions for a missing role")
	}
}
