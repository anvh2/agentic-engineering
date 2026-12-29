package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

// QA-011: an earlier database that could not be upgraded is set aside when
// the store opens; the Owner is told once where it is, and the environment
// health keeps listing it.
func TestTheOwnerIsToldOnceAboutADatabaseSetAside(t *testing.T) {
	app := newTestApplication(t, readyRuntime)
	path := filepath.Join(app.data, collaborationDatabase)
	// As the store leaves it after refusing to upgrade a version 43 database
	// (internal/store/sqlite migrate tests cover that step).
	if err := os.WriteFile(path+".legacy-v43-20261201T000000Z", []byte("legacy"), 0o600); err != nil {
		t.Fatal(err)
	}
	report := `{"fromVersion":43,"setAsideAt":"2026-12-01T00:00:00Z","legacyFile":"x","reason":"orphan rows"}`
	if err := os.WriteFile(path+".legacy-v43-20261201T000000Z.report.json", []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}

	var told []string
	app.notify = func(_ context.Context, message string) error {
		told = append(told, message)
		return nil
	}
	app.tellSetAside(context.Background())
	app.tellSetAside(context.Background())
	if len(told) != 1 {
		t.Fatalf("the Owner was told %d times; want once", len(told))
	}
	for _, want := range []string{"schema 43", "Nothing was deleted", path + ".legacy-v43-20261201T000000Z"} {
		if !strings.Contains(told[0], want) {
			t.Fatalf("notice %q does not say %q", told[0], want)
		}
	}
	checks := app.setAsideChecks()
	if len(checks) != 1 || checks[0].State != "SET_ASIDE" || !strings.Contains(checks[0].Detail, path+".legacy-v43-") {
		t.Fatalf("environment health = %+v", checks)
	}
	if found, err := sqlite.SetAsideDatabases(path); err != nil || len(found) != 1 || !found[0].Notified {
		t.Fatalf("set aside after the notice = %+v, %v", found, err)
	}
}
