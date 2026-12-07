package issues

import (
	"context"
	"errors"
	"testing"

	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
)

// The Director's opt-in is either honoured or declined with a named reason;
// it is never dropped silently.
func TestPersistentTurnNamesWhyAnOptInIsDeclined(t *testing.T) {
	on := func(context.Context) (model.DesktopSettings, error) {
		return model.DesktopSettings{PersistentSessions: model.PersistentSessionsOn}, nil
	}
	off := func(context.Context) (model.DesktopSettings, error) { return model.DesktopSettings{}, nil }
	broken := func(context.Context) (model.DesktopSettings, error) {
		return model.DesktopSettings{}, errors.New("locked")
	}
	for _, tc := range []struct {
		name     string
		settings func(context.Context) (model.DesktopSettings, error)
		harness  string
		cap      float64
		want     bool
		reason   string
	}{
		{"no settings store", nil, model.HarnessClaude, 0, false, ""},
		{"not opted in", off, model.HarnessClaude, 0, false, ""},
		{"claude", on, model.HarnessClaude, 0, true, ""},
		{"codex", on, model.HarnessCodex, 0, true, ""},
		{"budget cap", on, model.HarnessCodex, 1.5, false, persistentDeclinedBudgetCap},
		{"other harness", on, "Gemini", 0, false, persistentDeclinedHarness},
		{"unreadable settings", broken, model.HarnessClaude, 0, false, persistentDeclinedSettings},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{settings: tc.settings}
			got, reason := s.persistentTurn(t.Context(), tc.harness, tc.cap)
			if got != tc.want || reason != tc.reason {
				t.Fatalf("persistentTurn = %v, %q; want %v, %q", got, reason, tc.want, tc.reason)
			}
		})
	}
}
