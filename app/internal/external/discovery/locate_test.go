package discovery

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLocateFindsExecutableOnPATHAndRejectsMissing(t *testing.T) {
	dir := t.TempDir()
	tool := filepath.Join(dir, "antra-locate-fixture")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	got, err := Locate("antra-locate-fixture")
	if err != nil || got != tool {
		t.Fatalf("Locate = %q, %v", got, err)
	}
	if _, err := Locate("antra-locate-missing"); err == nil {
		t.Fatal("a missing executable must be an error")
	}
}
