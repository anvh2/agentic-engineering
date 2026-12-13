package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

func saveRole(t *testing.T, service team.Service, name string) models.Role {
	t.Helper()
	role, err := service.SaveRole(context.Background(), models.Role{Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return role
}

func roleExclusions(t *testing.T, store *storage.Store, roleID int64, harness models.Harness) []string {
	t.Helper()
	role, err := store.Role(context.Background(), roleID)
	if err != nil {
		t.Fatal(err)
	}
	return role.Metadata.SkillExclusions[harness]
}

func TestRoleSkillPreferencesPersistAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "preferences.db")
	open := func() (*storage.Store, team.Service, func()) {
		db, err := storage.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		store := storage.NewStore(db)
		return store, team.New(store, logr.Discard()), func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		}
	}
	store, service, closeDB := open()
	developer := saveRole(t, service, "Developer")
	reviewer := saveRole(t, service, "Reviewer")
	if err := service.SaveRoleSkillExclusions(ctx, developer.ID, models.HarnessClaude, []string{"ui-ux-pro-max", "comfy", "comfy"}); err != nil {
		t.Fatal(err)
	}
	closeDB()

	store, service, closeDB = open()
	defer closeDB()
	if got := roleExclusions(t, store, developer.ID, models.HarnessClaude); !slices.Equal(got, []string{"ui-ux-pro-max", "comfy"}) {
		t.Fatalf("reloaded %v", got)
	}
	if len(roleExclusions(t, store, developer.ID, models.HarnessCodex)) != 0 || len(roleExclusions(t, store, reviewer.ID, models.HarnessClaude)) != 0 {
		t.Fatal("preferences leaked to another harness or role")
	}
	if err := service.SaveRoleSkillExclusions(ctx, developer.ID, models.HarnessClaude, nil); err != nil {
		t.Fatal(err)
	}
	if got := roleExclusions(t, store, developer.ID, models.HarnessClaude); len(got) != 0 {
		t.Fatalf("an empty save must restore native defaults: %v", got)
	}
}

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
	service := team.New(storage.NewStore(db), logr.Discard())
	developer := saveRole(t, service, "Developer")
	for name, save := range map[string]func() error{
		"unknown harness": func() error {
			return service.SaveRoleSkillExclusions(ctx, developer.ID, models.Harness("GEMINI"), nil)
		},
		"path skill": func() error {
			return service.SaveRoleSkillExclusions(ctx, developer.ID, models.HarnessClaude, []string{"../x"})
		},
		"missing role": func() error {
			return service.SaveRoleSkillExclusions(ctx, 0, models.HarnessClaude, []string{"comfy"})
		},
	} {
		if err := save(); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := service.SaveRoleSkillExclusions(ctx, 404, models.HarnessClaude, []string{"comfy"}); !errors.Is(err, erp.NotFound) {
		t.Errorf("unknown role: %v", err)
	}
}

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
	store := storage.NewStore(db)
	service := team.New(store, logr.Discard())
	reviewer := saveRole(t, service, "Reviewer")
	developer := saveRole(t, service, "Developer")
	if err := store.SaveRoleSkillExclusions(ctx, reviewer.ID, models.HarnessCodex, []string{"comfy", "comfy-build", "ui-ux-pro-max"}); err != nil {
		t.Fatal(err)
	}
	if err := service.SaveRoleSkillExclusions(ctx, reviewer.ID, models.HarnessClaude, []string{"comfy"}); err != nil {
		t.Fatalf("Claude preferences must be unaffected: %v", err)
	}
	if got := roleExclusions(t, store, reviewer.ID, models.HarnessCodex); !slices.Equal(got, []string{"comfy", "comfy-build", "ui-ux-pro-max"}) {
		t.Fatalf("saved Codex exclusions must stay visible: %v", got)
	}

	for name, tc := range map[string]struct {
		roleID int64
		names  []string
	}{
		"new on top of saved":  {reviewer.ID, []string{"comfy", "comfy-build", "ui-ux-pro-max", "find-skills"}},
		"new replacing saved":  {reviewer.ID, []string{"find-skills"}},
		"new for another role": {developer.ID, []string{"comfy"}},
	} {
		if err := service.SaveRoleSkillExclusions(ctx, tc.roleID, models.HarnessCodex, tc.names); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := roleExclusions(t, store, reviewer.ID, models.HarnessCodex); len(got) != 3 {
		t.Fatalf("a refused save changed the stored set: %v", got)
	}
	if got := roleExclusions(t, store, developer.ID, models.HarnessCodex); len(got) != 0 {
		t.Fatalf("a refused save created exclusions: %v", got)
	}

	if err := service.SaveRoleSkillExclusions(ctx, reviewer.ID, models.HarnessCodex, []string{"comfy", "ui-ux-pro-max"}); err != nil {
		t.Fatal(err)
	}
	if got := roleExclusions(t, store, reviewer.ID, models.HarnessCodex); !slices.Equal(got, []string{"comfy", "ui-ux-pro-max"}) {
		t.Fatalf("after removing one: %v", got)
	}
	if err := service.SaveRoleSkillExclusions(ctx, reviewer.ID, models.HarnessCodex, nil); err != nil {
		t.Fatal(err)
	}
	if got := roleExclusions(t, store, reviewer.ID, models.HarnessCodex); len(got) != 0 {
		t.Fatalf("after clearing all: %v", got)
	}
	if err := service.SaveRoleSkillExclusions(ctx, reviewer.ID, models.HarnessCodex, []string{"comfy"}); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("a cleared exclusion was recreated: %v", err)
	}
	if got := roleExclusions(t, store, reviewer.ID, models.HarnessClaude); !slices.Equal(got, []string{"comfy"}) {
		t.Fatalf("Claude preferences changed: %v", got)
	}
}
