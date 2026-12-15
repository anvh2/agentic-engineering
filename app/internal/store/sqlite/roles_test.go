package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func TestRolesRefuseNamesThatDifferOnlyInCase(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	if _, err := db.SaveRole(ctx, models.Role{Name: "Developer", Status: models.RoleStatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveRole(ctx, models.Role{Name: "developer", Status: models.RoleStatusActive}); !errors.Is(err, store.ErrRoleNameTaken) {
		t.Fatalf("a name that differs only in case = %v", err)
	}
	other, err := db.SaveRole(ctx, models.Role{Name: "Reviewer", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SaveRole(ctx, models.Role{ID: other, Name: "DEVELOPER", Status: models.RoleStatusActive}); !errors.Is(err, store.ErrRoleNameTaken) {
		t.Fatalf("renaming onto another role = %v", err)
	}
	if _, err := db.SaveRole(ctx, models.Role{ID: 404, Name: "Ghost", Status: models.RoleStatusActive}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("saving a missing role = %v", err)
	}
}

func TestRoleSkillExclusionsAreReplacedPerRoleAndHarness(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	developer, err := db.SaveRole(ctx, models.Role{Name: "Developer", Instructions: "build", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := db.SaveRole(ctx, models.Role{Name: "Reviewer", Instructions: "review", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	for _, save := range []struct {
		role    int64
		harness models.Harness
		names   []string
	}{
		{developer, models.HarnessClaude, []string{"zeta", "alpha"}},
		{developer, models.HarnessCodex, []string{"beta"}},
		{reviewer, models.HarnessClaude, []string{"gamma"}},
	} {
		if err := db.SaveRoleSkillExclusions(ctx, save.role, save.harness, save.names); err != nil {
			t.Fatal(err)
		}
	}
	read := func(role int64, harness models.Harness) []string {
		saved, err := db.Role(ctx, role)
		if err != nil {
			t.Fatal(err)
		}
		return saved.Metadata.SkillExclusions[harness]
	}
	if got := read(developer, models.HarnessClaude); !slices.Equal(got, []string{"zeta", "alpha"}) {
		t.Fatalf("developer/claude = %v", got)
	}
	if err := db.SaveRoleSkillExclusions(ctx, developer, models.HarnessClaude, []string{"b", "a", "a"}); err != nil {
		t.Fatal(err)
	}
	if got := read(developer, models.HarnessClaude); !slices.Equal(got, []string{"b", "a"}) {
		t.Fatalf("replaced set = %v", got)
	}
	if got := read(developer, models.HarnessCodex); !slices.Equal(got, []string{"beta"}) {
		t.Fatalf("another harness changed: %v", got)
	}
	if got := read(reviewer, models.HarnessClaude); !slices.Equal(got, []string{"gamma"}) {
		t.Fatalf("another role changed: %v", got)
	}
	if err := db.SaveRoleSkillExclusions(ctx, developer, models.HarnessClaude, nil); err != nil {
		t.Fatal(err)
	}
	if got := read(developer, models.HarnessClaude); len(got) != 0 {
		t.Fatalf("cleared set = %v", got)
	}
	if err := db.SaveRoleSkillExclusions(ctx, 404, models.HarnessClaude, []string{"x"}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a missing role = %v", err)
	}
}

func TestRoleSyncAddsUpdatesRetiresAndReportsConflicts(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	source := models.KnowledgeSource{Root: "/knowledge"}
	from := api.RoleSource{ID: "src", Version: "1", Revision: "r1"}
	custom, err := db.SaveRole(ctx, models.Role{Name: "Architect", Instructions: "mine", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	first := []api.RoleDefinition{
		{StableID: "dev", Name: "Developer", Instructions: "build", Checksum: "c1"},
		{StableID: "rev", Name: "Reviewer", Instructions: "review", Checksum: "c2"},
		{StableID: "arc", Name: "architect", Instructions: "theirs", Checksum: "c3"},
	}
	result, err := db.SaveKnowledgeSourceAndRoles(ctx, source, from, first)
	if err != nil || result.Added != 2 || !slices.Equal(result.Conflicts, []string{"architect"}) {
		t.Fatalf("first sync = %+v, %v", result, err)
	}
	if kept, _ := db.Role(ctx, custom); kept.Instructions != "mine" || kept.Metadata.Import != nil {
		t.Fatalf("a custom role was overwritten: %+v", kept)
	}
	roles, _ := db.Roles(ctx)
	var developerID int64
	for _, role := range roles {
		if role.Name == "Developer" {
			developerID = role.ID
		}
	}
	agent := seedAgent(t, db, "dev")
	agent.RoleID = developerID
	if _, err := db.SaveAgent(ctx, agent); err != nil {
		t.Fatal(err)
	}

	next := api.RoleSource{ID: "src", Version: "2", Revision: "r2"}
	second := []api.RoleDefinition{{StableID: "dev", Name: "Developer", Instructions: "build better", Checksum: "c9"}}
	result, err = db.SaveKnowledgeSourceAndRoles(ctx, source, next, second)
	if err != nil || result.Updated != 1 || result.Removed != 1 || result.Deactivated != 0 || result.Added != 0 {
		t.Fatalf("second sync = %+v, %v", result, err)
	}
	updated, _ := db.Role(ctx, developerID)
	if updated.Instructions != "build better" || updated.Metadata.Import.Version != "2" || updated.Metadata.Import.Checksum != "c9" {
		t.Fatalf("updated role = %+v", updated)
	}

	result, err = db.SaveKnowledgeSourceAndRoles(ctx, source, next, second)
	if err != nil || result.Unchanged != 1 || result.Updated != 0 {
		t.Fatalf("replayed sync = %+v, %v", result, err)
	}
	result, err = db.SaveKnowledgeSourceAndRoles(ctx, source, next, nil)
	if err != nil || result.Deactivated != 1 || result.Removed != 0 {
		t.Fatalf("a role in use must be deactivated, not deleted: %+v, %v", result, err)
	}
	if retired, _ := db.Role(ctx, developerID); retired.Status != models.RoleStatusInactive {
		t.Fatalf("retired role = %+v", retired)
	}
}
