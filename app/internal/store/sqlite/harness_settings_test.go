package sqlite

import (
	"context"
	"maps"
	"path/filepath"
	"testing"
)

func TestHarnessPathsSurviveReopenAndImportNeverOverwrites(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	open := func() *Coordination {
		t.Helper()
		db, err := OpenCoordination(ctx, path, DefaultConfig())
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open()
	if err := db.SaveHarnessPaths(ctx, map[string]string{"Claude": "/opt/claude", "Codex": ""}, false); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveHarnessPaths(ctx, map[string]string{"Claude": "/legacy/claude", "Codex": "/legacy/codex"}, true); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveHarnessPaths(ctx, map[string]string{"Other": "/x"}, false); err == nil {
		t.Fatal("an unknown harness must be rejected")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	got, err := db.HarnessPaths(ctx)
	if err != nil || !maps.Equal(got, map[string]string{"Claude": "/opt/claude", "Codex": ""}) {
		t.Fatalf("paths = %v, %v", got, err)
	}
}
