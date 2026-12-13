package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configsvc "github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

func TestEachInvalidAgentAndBudgetValueHasItsOwnMessage(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "team.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	registry := team.New(storage.NewStore(db), logr.Discard())
	role, err := registry.SaveRole(ctx, models.Role{Name: "Developer"})
	if err != nil {
		t.Fatal(err)
	}
	valid := func() models.Agent {
		return models.Agent{
			Name:     "Dev",
			Username: "dev",
			RoleID:   role.ID,
			Harness:  models.HarnessClaude,
		}
	}
	if _, err := registry.SaveAgent(ctx, valid()); err != nil {
		t.Fatal(err)
	}
	messages := map[string]string{}
	check := func(name string, err error, want erp.Code) {
		t.Helper()
		if !errors.Is(err, want) || erp.Public(err) != want {
			t.Fatalf("%s: got %v (public %q), want %q", name, err, erp.Public(err).Error(), want.Error())
		}
		if other, seen := messages[erp.Public(err).Error()]; seen {
			t.Fatalf("%s and %s share a message", name, other)
		}
		messages[erp.Public(err).Error()] = name
	}
	for _, tc := range []struct {
		name   string
		change func(*models.Agent)
		want   erp.Code
	}{
		{"empty name", func(p *models.Agent) { p.Name = " " }, erp.AgentNameInvalid},
		{"bad username", func(p *models.Agent) { p.Username = "Bad Name" }, erp.AgentUsernameInvalid},
		{"no role", func(p *models.Agent) { p.RoleID = 0 }, erp.AgentRoleRequired},
		{"bad harness", func(p *models.Agent) { p.Harness = "Other" }, erp.AgentHarnessInvalid},
		{"taken username", func(*models.Agent) {}, erp.AgentUsernameTaken},
	} {
		profile := valid()
		tc.change(&profile)
		_, err := registry.SaveAgent(ctx, profile)
		check(tc.name, err, tc.want)
	}

	configured := configsvc.New(storage.NewStore(db), logr.Discard())
	settings, err := configured.SaveDesktop(ctx, models.DesktopSettings{})
	if err != nil {
		t.Fatal(err)
	}
	save := func(change func(*models.DesktopSettings)) error {
		next := settings.Metadata.Desktop
		next.Currency = models.CurrencyUSD
		change(&next)
		_, err := configured.SaveDesktop(ctx, next)
		return err
	}
	check("negative budget", save(func(s *models.DesktopSettings) { s.BudgetCents = -1 }), erp.BudgetInvalid)
	check("unknown enforcement", save(func(s *models.DesktopSettings) { s.BudgetEnforcement = "OTHER" }), erp.SettingInvalid)
	_, err = configured.SaveHarnessPaths(ctx, map[models.Harness]string{models.HarnessClaude: "relative"})
	check("relative harness path", err, erp.HarnessPathInvalid)
}
