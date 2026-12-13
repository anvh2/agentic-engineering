package team

import (
	"errors"
	"path/filepath"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	model "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

func TestSaveRefusesUnsupportedEffortWithActionableError(t *testing.T) {
	registry := NewRegistry(teamStore(t), logr.Discard())
	profile := teamapi.Profile{
		ID:       "00000000-0000-4000-8000-000000000001",
		Name:     "Dev",
		Username: "dev",
		Role:     "Developer",
		Harness:  model.HarnessClaude,
	}
	for _, effort := range []string{"", "low", "high"} {
		profile.Effort = effort
		if err := registry.Save(t.Context(), []teamapi.Profile{profile}); err != nil {
			t.Fatalf("effort %q refused: %v", effort, err)
		}
	}
	profile.Effort = "xhigh"
	if err := registry.Save(t.Context(), []teamapi.Profile{profile}); !errors.Is(err, erp.AgentEffortUnsupported) {
		t.Fatalf("unsupported Claude effort: %v", err)
	}
	profile.Harness, profile.Effort = model.HarnessCodex, "xhigh"
	if err := registry.Save(t.Context(), []teamapi.Profile{profile}); err != nil {
		t.Fatalf("Codex model-advertised effort refused: %v", err)
	}
	saved, err := registry.List(t.Context())
	if err != nil || len(saved) != 1 || saved[0].Effort != "xhigh" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
}

// teamStore is the SQLite Team store in a temporary database.
func teamStore(t *testing.T) *sqlite.Store {
	t.Helper()
	db, err := sqlite.OpenStore(t.Context(), filepath.Join(t.TempDir(), "team.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return db
}
