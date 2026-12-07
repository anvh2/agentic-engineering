package cmd

import (
	"github.com/go-logr/logr"
	"os"
	"path/filepath"
	"testing"
)

func TestObservabilityLifecycle(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 2; i++ {
		runtime, err := startObservability(t.Context(), dir, logr.Discard())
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
	runtime, err := startObservability(t.Context(), dir, logr.Discard())
	if err == nil || runtime == nil {
		t.Fatal("an unavailable store must be reported with a runtime that can still describe itself")
	}
	if p := runtime.pipeline(); p.State != pipelineUnavailable || len(p.Reasons) != 1 || runtime.tracer() != nil || runtime.reader() != nil {
		t.Fatalf("unavailable observability must be visible and inert: %+v", p)
	}
	if targets := runtime.targets(); targets.Claude != nil || targets.Codex != nil {
		t.Fatal("no telemetry credential may be offered without a receiver")
	}
	if err := runtime.close(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestObservabilityPipelineStartsReceiverAndReportsHonestly(t *testing.T) {
	runtime, err := startObservability(t.Context(), t.TempDir(), logr.Discard())
	if err != nil {
		t.Fatal(err)
	}
	p := runtime.pipeline()
	if p.State != pipelineActive || p.Providers["CLAUDE"] != "ENABLED" || p.Providers["CODEX"] != "NOT_CONFIGURED" {
		t.Fatalf("a started pipeline is active and says which providers feed it: %+v", p)
	}
	targets := runtime.targets()
	if targets.Claude == nil || targets.Claude.Endpoint == "" || len(targets.Claude.Token) != 64 || targets.Codex != nil {
		t.Fatalf("only Claude is offered the loopback receiver: %+v", targets)
	}
	if _, err := targets.Claude.Environment(); err != nil {
		t.Fatalf("the offered target must satisfy the adapter's own validation: %v", err)
	}
	runtime.telemetryDegraded("CODEX", "cleanup_failed")
	if p := runtime.pipeline(); p.State != pipelineDegraded || len(p.Reasons) != 1 || p.Reasons[0] != "CODEX_cleanup_failed" {
		t.Fatalf("a degraded turn must surface as stable reason identifiers: %+v", p)
	}
	if err := runtime.close(t.Context()); err != nil {
		t.Fatal(err)
	}
}
