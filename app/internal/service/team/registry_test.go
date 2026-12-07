package team

import (
	"errors"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/memory"
)

func TestSaveRefusesUnsupportedEffortWithActionableError(t *testing.T) {
	registry := NewRegistry(memory.NewAgents(), logr.Discard())
	profile := Profile{ID: "00000000-0000-4000-8000-000000000001", Name: "Dev", Username: "dev", Role: "Developer", Harness: HarnessClaude}
	for _, effort := range []string{"", "low", "high"} {
		profile.Effort = effort
		if err := registry.Save(t.Context(), []Profile{profile}); err != nil {
			t.Fatalf("effort %q refused: %v", effort, err)
		}
	}
	profile.Effort = "xhigh"
	if err := registry.Save(t.Context(), []Profile{profile}); !errors.Is(err, erp.AgentEffortUnsupported) {
		t.Fatalf("unsupported Claude effort: %v", err)
	}
	profile.Harness, profile.Effort = HarnessCodex, "xhigh"
	if err := registry.Save(t.Context(), []Profile{profile}); err != nil {
		t.Fatalf("Codex model-advertised effort refused: %v", err)
	}
	saved, err := registry.List(t.Context())
	if err != nil || len(saved) != 1 || saved[0].Effort != "xhigh" {
		t.Fatalf("saved: %+v %v", saved, err)
	}
}
