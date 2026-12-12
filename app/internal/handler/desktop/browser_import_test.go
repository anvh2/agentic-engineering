package desktop

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// importBoard records what reached the issue service's one-time import.
type importBoard struct {
	IssueService
	imported []working.Issue
}

func (b *importBoard) ImportBoard(_ context.Context, records []working.Issue) ([]working.Issue, error) {
	b.imported = append(b.imported, records...)
	return b.imported, nil
}

// D-19: an explicit data directory starts empty. Records earlier builds kept
// in browser storage reach SQLite only for the default data directory.
func TestBrowserRecordsImportOnlyIntoTheDefaultDataDirectory(t *testing.T) {
	legacyIssue := working.Issue{ID: "AEP-01", Title: "[Refactor] Restructure harness_console"}
	legacyAgent := team.Profile{ID: "00000000-0000-4000-8000-000000000001", Name: "Alex", Username: "alex", Role: "Architect", Harness: team.HarnessClaude}
	for _, tc := range []struct {
		name          string
		browserImport bool
		wantIssues    int
		wantAgents    int
	}{
		{name: "explicit data directory", browserImport: false},
		{name: "default data directory", browserImport: true, wantIssues: 1, wantAgents: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session := &Session{}
			session.Set(t.Context())
			board := &importBoard{}
			registry := team.NewRegistry(teamStore(t), logr.Discard())
			runtime := NewIssueRuntime(session,
				func() (IssueService, error) { return board, nil },
				func() (*team.Registry, error) { return registry, nil },
				func(map[string]string) {}, tc.browserImport)
			if runtime.AcceptsBrowserImport() != tc.browserImport {
				t.Fatalf("AcceptsBrowserImport = %v, want %v", runtime.AcceptsBrowserImport(), tc.browserImport)
			}
			if _, err := runtime.ImportWorkingIssues([]working.Issue{legacyIssue}); err != nil {
				t.Fatal(err)
			}
			agents, err := runtime.ImportTeam([]team.Profile{legacyAgent})
			if err != nil {
				t.Fatal(err)
			}
			if len(board.imported) != tc.wantIssues || len(agents) != tc.wantAgents {
				t.Fatalf("imported %d issues and %d agents, want %d and %d", len(board.imported), len(agents), tc.wantIssues, tc.wantAgents)
			}
		})
	}
}

// teamStore is the SQLite Team store in a temporary database.
func teamStore(t *testing.T) *sqlite.Coordination {
	t.Helper()
	db, err := sqlite.OpenCoordination(t.Context(), filepath.Join(t.TempDir(), "team.sqlite"), sqlite.DefaultConfig())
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
