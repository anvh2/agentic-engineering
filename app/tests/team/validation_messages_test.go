package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configsvc "github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// Each rejected field answers with its own public message (F07).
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
	registry := team.NewRegistry(storage.NewStore(db), logr.Discard())
	valid := func() teammodel.Profile {
		return teammodel.Profile{
			ID:       uuid.NewString(),
			Name:     "Dev",
			Username: "dev",
			Role:     "Developer",
			Harness:  teammodel.HarnessClaude,
		}
	}
	if err := registry.Save(ctx, []teammodel.Profile{valid()}); err != nil {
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
		change func(*teammodel.Profile)
		want   erp.Code
	}{
		{"empty name", func(p *teammodel.Profile) { p.Name = " " }, erp.AgentNameInvalid},
		{"bad username", func(p *teammodel.Profile) { p.Username = "Bad Name" }, erp.AgentUsernameInvalid},
		{"no role", func(p *teammodel.Profile) { p.Role = "" }, erp.AgentRoleRequired},
		{"bad harness", func(p *teammodel.Profile) { p.Harness = "Other" }, erp.AgentHarnessInvalid},
		{"taken username", func(*teammodel.Profile) {}, erp.AgentUsernameTaken},
	} {
		profile := valid()
		tc.change(&profile)
		check(tc.name, registry.Save(ctx, []teammodel.Profile{profile}), tc.want)
	}

	configured := configsvc.New(storage.NewStore(db), logr.Discard())
	settings, err := configured.DesktopSettings(ctx, configuration.DesktopSettings{}, false)
	if err != nil {
		t.Fatal(err)
	}
	save := func(change func(*configuration.DesktopSettings)) error {
		next := settings
		next.Currency = configuration.CurrencyUSD
		change(&next)
		_, err := configured.DesktopSettings(ctx, next, true)
		return err
	}
	check("negative budget", save(func(s *configuration.DesktopSettings) { s.BudgetCents = -1 }), erp.BudgetInvalid)
	check("unknown enforcement", save(func(s *configuration.DesktopSettings) { s.BudgetEnforcement = "OTHER" }), erp.SettingInvalid)
	_, err = configured.HarnessPaths(ctx, map[string]string{teammodel.HarnessClaude: "relative"})
	check("relative harness path", err, erp.HarnessPathInvalid)
}
