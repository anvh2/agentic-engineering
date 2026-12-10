package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// Role skill preferences survive a restart: what Save stores is what a fresh
// registry on the same database reads back, per role and harness, and an
// empty save restores native defaults.
func TestRoleSkillPreferencesPersistAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "preferences.db")
	open := func() (*team.Registry, func()) {
		db, err := storage.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		return team.NewRegistry(storage.NewCoordination(db), logr.Discard()), func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	registry, closeDB := open()
	if _, err := registry.Roles(ctx, map[string]string{"Developer": "Builds", "Reviewer": "Reviews"}, false); err != nil {
		t.Fatal(err)
	}
	if err := registry.SaveRoleSkillPreferences(ctx, "Developer", "CLAUDE", []string{"ui-ux-pro-max", "comfy", "comfy"}); err != nil {
		t.Fatal(err)
	}
	closeDB()

	registry, closeDB = open()
	defer closeDB()
	read := func(role, harness string) []string {
		t.Helper()
		names, err := registry.RoleSkillPreferences(ctx, role, harness)
		if err != nil {
			t.Fatalf("%s/%s: %v", role, harness, err)
		}
		return names
	}
	if got := read("Developer", "CLAUDE"); !slices.Equal(got, []string{"comfy", "ui-ux-pro-max"}) {
		t.Fatalf("reloaded %v", got)
	}
	if len(read("Developer", "CODEX")) != 0 || len(read("Reviewer", "CLAUDE")) != 0 {
		t.Fatal("preferences leaked to another harness or role")
	}
	if err := registry.SaveRoleSkillPreferences(ctx, "Developer", "CLAUDE", nil); err != nil {
		t.Fatal(err)
	}
	if got := read("Developer", "CLAUDE"); len(got) != 0 {
		t.Fatalf("an empty save must restore native defaults: %v", got)
	}
}

// Invalid input is refused on save; a profile role that preferences cannot be
// stored for reads as having none, so its turns inherit native defaults
// instead of failing.
func TestRoleSkillPreferencesValidation(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "preferences.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	registry := team.NewRegistry(storage.NewCoordination(db), logr.Discard())
	if _, err := registry.Roles(ctx, map[string]string{"Developer": "Builds"}, false); err != nil {
		t.Fatal(err)
	}
	for name, save := range map[string]func() error{
		"unknown harness": func() error { return registry.SaveRoleSkillPreferences(ctx, "Developer", "GEMINI", nil) },
		"path skill":      func() error { return registry.SaveRoleSkillPreferences(ctx, "Developer", "CLAUDE", []string{"../x"}) },
		"padded role": func() error {
			return registry.SaveRoleSkillPreferences(ctx, " Developer ", "CLAUDE", []string{"comfy"})
		},
	} {
		if err := save(); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := registry.SaveRoleSkillPreferences(ctx, "Unknown", "CLAUDE", []string{"comfy"}); err == nil {
		t.Error("preferences saved for a role that does not exist")
	}
	if _, err := registry.RoleSkillPreferences(ctx, "Developer", "GEMINI"); !errors.Is(err, erp.IssueInvalid) {
		t.Errorf("unknown harness read: %v", err)
	}
	for _, role := range []string{" Developer ", strings.Repeat("r", 129)} {
		if names, err := registry.RoleSkillPreferences(ctx, role, "CLAUDE"); err != nil || names != nil {
			t.Errorf("role %q: %v, %v", role, names, err)
		}
	}
}

// Codex cannot enforce a skill exclusion, so a Codex save may keep or remove
// exclusions that were saved before the restriction, but never create one.
// The saved set stays readable so the owner can see and clear it, and Claude
// preferences are unaffected.
func TestCodexExclusionsCanOnlyBeRemoved(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "preferences.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	store := storage.NewCoordination(db)
	registry := team.NewRegistry(store, logr.Discard())
	if _, err := registry.Roles(ctx, map[string]string{"Reviewer": "Reviews", "Developer": "Builds"}, false); err != nil {
		t.Fatal(err)
	}
	// Exclusions saved before Codex Exclude was disabled: written to the store
	// directly because the service no longer creates them.
	if err := store.SaveRoleSkillExclusions(ctx, "Reviewer", "CODEX", []string{"comfy", "comfy-build", "ui-ux-pro-max"}); err != nil {
		t.Fatal(err)
	}
	if err := registry.SaveRoleSkillPreferences(ctx, "Reviewer", "CLAUDE", []string{"comfy"}); err != nil {
		t.Fatalf("Claude preferences must be unaffected: %v", err)
	}
	read := func(role, harness string) []string {
		t.Helper()
		names, err := registry.RoleSkillPreferences(ctx, role, harness)
		if err != nil {
			t.Fatal(err)
		}
		return names
	}
	if got := read("Reviewer", "CODEX"); !slices.Equal(got, []string{"comfy", "comfy-build", "ui-ux-pro-max"}) {
		t.Fatalf("saved Codex exclusions must stay visible: %v", got)
	}

	// A new exclusion is refused, alone or alongside kept ones, and nothing changes.
	for name, names := range map[string][]string{
		"new on top of saved":  {"comfy", "comfy-build", "ui-ux-pro-max", "find-skills"},
		"new replacing saved":  {"find-skills"},
		"new for another role": nil,
	} {
		role := "Reviewer"
		if name == "new for another role" {
			role, names = "Developer", []string{"comfy"}
		}
		if err := registry.SaveRoleSkillPreferences(ctx, role, "CODEX", names); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := read("Reviewer", "CODEX"); len(got) != 3 {
		t.Fatalf("a refused save changed the stored set: %v", got)
	}
	if got := read("Developer", "CODEX"); len(got) != 0 {
		t.Fatalf("a refused save created exclusions: %v", got)
	}

	// Removing one, keeping the rest, then clearing all, each persisted.
	if err := registry.SaveRoleSkillPreferences(ctx, "Reviewer", "CODEX", []string{"comfy", "ui-ux-pro-max"}); err != nil {
		t.Fatal(err)
	}
	if got := read("Reviewer", "CODEX"); !slices.Equal(got, []string{"comfy", "ui-ux-pro-max"}) {
		t.Fatalf("after removing one: %v", got)
	}
	if err := registry.SaveRoleSkillPreferences(ctx, "Reviewer", "CODEX", nil); err != nil {
		t.Fatal(err)
	}
	if got := read("Reviewer", "CODEX"); len(got) != 0 {
		t.Fatalf("after clearing all: %v", got)
	}
	// Once cleared it can no longer be recreated.
	if err := registry.SaveRoleSkillPreferences(ctx, "Reviewer", "CODEX", []string{"comfy"}); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("a cleared exclusion was recreated: %v", err)
	}
	if got := read("Reviewer", "CLAUDE"); !slices.Equal(got, []string{"comfy"}) {
		t.Fatalf("Claude preferences changed: %v", got)
	}
}
