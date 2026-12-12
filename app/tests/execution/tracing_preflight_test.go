//go:build duckdbintegration

package execution_test

import (
	"path/filepath"
	"strings"
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A failed preflight reaches the Tracer through the real DuckDB path with the
// failed phase, the specific code, the requirement, the repository and the
// remedy, and the earlier steps stay green.
func TestFailedPreflightIsTracedWithItsCauseInDuckDB(t *testing.T) {
	fakeToolchain(t)
	store, closeStore := openTraceStore(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, execfixture.Options{Tracer: recorder})
	p := f.AddProject(t, "GOO", nil, map[string]string{"app/go.mod": "module example.com/x\n\ngo 1.26.11\n"})
	f.StartIssue(t, p.IssueID, false)
	f.WaitIssue(t, p.IssueID, workflowapi.PhaseFailed)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if s := recorder.Stats(); s.Dropped != 0 || s.Failed != 0 {
		t.Fatalf("telemetry lost: %+v", s)
	}

	traces, err := store.ListTraces(t.Context(), p.IssueID, 10)
	if err != nil || len(traces) != 1 {
		t.Fatalf("traces: %v %+v", err, traces)
	}
	detail, err := store.GetTrace(t.Context(), traces[0].Trace.ExecutionUID, 1)
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[string]observability.SpanStatus{}
	var failed observability.Span
	for _, span := range detail.Spans {
		statuses[span.Name] = span.Status
		if span.Name == "environment.preflight" {
			failed = span
		}
	}
	for _, name := range []string{"context.build", "workspace.bind"} {
		if statuses[name] != observability.SpanStatusSucceeded {
			t.Errorf("%s = %s, want succeeded", name, statuses[name])
		}
	}
	if failed.Status != observability.SpanStatusFailed {
		t.Fatalf("environment.preflight = %q, want failed", failed.Status)
	}
	for key, want := range map[string]string{
		"error_code": "PREFLIGHT_GO_TOOLCHAIN_UNAVAILABLE", "failed_phase": "environment.preflight",
		"requirement": "go.toolchain", "repository": "GOO-a",
	} {
		if got := failed.Attributes[key]; got != want {
			t.Errorf("attribute %s = %q, want %q", key, got, want)
		}
	}
	var events []string
	for _, event := range detail.Events {
		if event.SpanUID == failed.UID {
			events = append(events, event.Name)
		}
	}
	text := strings.Join(events, "\n")
	if !strings.Contains(text, "Failure: go.mod requires Go 1.26.11") || !strings.Contains(text, "Remediation: Cache the toolchain") {
		t.Fatalf("the failed span lacks its message and remedy: %q", text)
	}
	if strings.Contains(text, f.Dir) {
		t.Fatalf("a local path reached telemetry: %q", text)
	}
}
