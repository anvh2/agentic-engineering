package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVerifyBaselineRequiresPinnedCleanApplication(t *testing.T) {
	dir := t.TempDir()
	if err := initFixtureRepository(t.Context(), dir, "guard"); err != nil {
		t.Fatal(err)
	}
	if err := verifyBaseline(t.Context(), dir, baselineCommit); err == nil || !strings.Contains(err.Error(), "refusing to label results baseline at") {
		t.Fatalf("foreign HEAD must be refused, got %v", err)
	}
	fixtureHead := testGit(t, dir, "rev-parse", "--verify", "HEAD")
	if err := os.MkdirAll(filepath.Join(dir, "app", "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	put := func(path string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte("package test\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("app/tests/fixture.go")
	if err := verifyBaseline(t.Context(), dir, fixtureHead); err != nil {
		t.Fatalf("test fixture additions must be accepted: %v", err)
	}
	put("app/production.go")
	if err := verifyBaseline(t.Context(), dir, fixtureHead); err == nil || !strings.Contains(err.Error(), "application changes outside app/tests") {
		t.Fatalf("dirty application must be refused, got %v", err)
	}
}
