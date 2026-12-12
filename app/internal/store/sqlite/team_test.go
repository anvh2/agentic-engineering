package sqlite

import (
	"path/filepath"
	"testing"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

func reopenTeam(t *testing.T, path string, db *Coordination) *Coordination {
	t.Helper()
	if db != nil {
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	next, err := OpenCoordination(t.Context(), path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = next.Close() })
	return next
}

// Effort is stored, survives a restart, can be changed and can be cleared back
// to the native default without touching the rest of the profile.
func TestTeamEffortSurvivesReopenAndUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "team.sqlite")
	db := reopenTeam(t, path, nil)
	profile := team.Profile{ID: "00000000-0000-4000-8000-000000000001", Name: "Developer", Username: "developer",
		Role: "Developer", Harness: "Claude", Model: "claude-haiku-4-5", Effort: "high", Languages: []string{"go"}}
	read := func() team.Profile {
		t.Helper()
		got, err := db.TeamAgents(t.Context())
		if err != nil || len(got) != 1 {
			t.Fatalf("team: %+v %v", got, err)
		}
		return got[0]
	}
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
	db = reopenTeam(t, path, db)
	if got := read(); got.Effort != "high" || got.Model != "claude-haiku-4-5" || len(got.Languages) != 1 {
		t.Fatalf("reopened profile: %+v", got)
	}
	profile.Effort = "low"
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.Effort != "low" {
		t.Fatalf("updated effort: %q", got.Effort)
	}
	profile.Effort = ""
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
	db = reopenTeam(t, path, db)
	if got := read(); got.Effort != "" || got.Model != "claude-haiku-4-5" {
		t.Fatalf("cleared effort: %+v", got)
	}
}

// A configuration written before effort existed, or with a non-text value,
// reads as the native default instead of failing the Team.
func TestTeamEffortToleratesOlderConfigurations(t *testing.T) {
	db := reopenTeam(t, filepath.Join(t.TempDir(), "team.sqlite"), nil)
	profile := team.Profile{ID: "00000000-0000-4000-8000-000000000002", Name: "Reviewer", Username: "reviewer", Role: "Reviewer", Harness: "Codex"}
	if err := db.SaveTeamAgents(t.Context(), []team.Profile{profile}, false); err != nil {
		t.Fatal(err)
	}
	for _, configuration := range []string{`{"id":"x"}`, `{"effort":3}`, `[]`} {
		if _, err := db.db.ExecContext(t.Context(), `UPDATE agents SET configuration = ? WHERE uid = ?`, configuration, profile.ID); err != nil {
			t.Fatal(err)
		}
		got, err := db.TeamAgents(t.Context())
		if err != nil || len(got) != 1 || got[0].Effort != "" {
			t.Fatalf("configuration %s: %+v %v", configuration, got, err)
		}
	}
}
