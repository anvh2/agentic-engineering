package cmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestObservabilityLifecycle(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		runtime, err := startObservability(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.store == nil {
			_ = runtime.close(t.Context())
			t.Fatal("missing observability store")
		}
		if err := runtime.close(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "observability.duckdb")); err != nil {
		t.Fatal(err)
	}
}

func TestObservabilityUnavailable(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "observability.duckdb"), 0o700); err != nil {
		t.Fatal(err)
	}
	runtime, err := startObservability(t.Context(), dir)
	if err == nil || runtime != nil {
		t.Fatal("expected unavailable observability store")
	}
	if err := runtime.close(t.Context()); err != nil {
		t.Fatal(err)
	}
}
