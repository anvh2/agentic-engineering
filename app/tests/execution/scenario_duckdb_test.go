//go:build duckdbintegration

package execution_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer"
	tracerapi "github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// TestRound2ContextEvidenceSurvivesRealDuckDBWithoutPromptText runs the review
// and revision scenario with the real telemetry store and reads it back through
// the Tracer service, as the UI does.
func TestRound2ContextEvidenceSurvivesRealDuckDBWithoutPromptText(t *testing.T) {
	db, err := duckdb.Open(t.Context(), filepath.Join(t.TempDir(), "observability.duckdb"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := duckdb.ApplyMigrations(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	recorder, err := tracing.New(store, tracing.Config{FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(t.Context()) }()

	f, run := runScenario(t, "round2-revision", execfixture.Options{Description: testCriteria, Tracer: recorder}, workflowapi.PhaseInReview)
	requireNoViolations(t, run)
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatalf("every fragment of a healthy run must be persisted: %v", err)
	}

	view, err := tracer.New(store, f.Service).WithHealth(func(uid string) (tracerapi.Persistence, bool) {
		h, known := recorder.Health(uid)
		return tracerapi.Persistence{
			Dropped:   h.Dropped,
			Failed:    h.Failed,
			Abandoned: h.Abandoned,
			Pending:   h.Pending,
		}, known
	}, nil).GetExecutionTrace(t.Context(), f.IssueID, 0)
	if err != nil || !view.Available || view.Attempt == nil {
		t.Fatalf("persisted telemetry must be readable: %v %+v", err, view)
	}
	attempt := view.Attempt
	if attempt.Completeness.Status != tracerapi.CompletenessComplete {
		t.Fatalf("a fully persisted trace is complete: %+v", attempt.Completeness)
	}

	// Usage is the sum of what each turn reported, however its harness reports
	// (per invocation or session-cumulative), and it is labelled simulated.
	tot := attempt.Totals
	if tot.UncachedInputTokens == nil || *tot.UncachedInputTokens != 1910 || tot.CacheReadTokens == nil || *tot.CacheReadTokens != 2300 ||
		tot.OutputTokens == nil || *tot.OutputTokens != 540 || !tot.Simulated {
		t.Fatalf("usage totals must equal the fixture's per-turn figures and be simulated: %+v", tot)
	}
	records := run.Records()
	var injected, reused int
	prompts := map[string][]int64{}
	for _, item := range attempt.Context {
		switch {
		case item.Kind == "BOOTSTRAP" && item.Action == "INJECTED":
			injected++
		case item.Kind == "BOOTSTRAP" && item.Action == "REUSED": // reused, never counted as injected
			reused++
		case item.Kind == "PROMPT":
			if item.Bytes == nil || *item.Bytes <= 0 {
				t.Fatalf("prompt component %q has no measured size", item.Key)
			}
			prompts[item.Key] = append(prompts[item.Key], *item.Bytes)
		}
	}
	newSessions, resumed := 0, 0
	for _, rec := range records {
		if rec.NewSession {
			newSessions++
		} else {
			resumed++
		}
	}
	if injected != newSessions || reused != resumed || injected == 0 || reused == 0 {
		t.Fatalf("bootstrap must be injected once per new session (%d) and reused on resume (%d): injected=%d reused=%d", newSessions, resumed, injected, reused)
	}
	if len(prompts) == 0 {
		t.Fatal("per-prompt components must be persisted")
	}

	fingerprints := map[string]bool{}
	for _, span := range attempt.Spans {
		if fp := span.Attributes["context_fingerprint"]; fp != "" {
			fingerprints[fp] = true
		}
	}
	if len(fingerprints) < 2 {
		t.Fatalf("turns with different context must carry different fingerprints: %v", fingerprints)
	}

	// Privacy: measured metadata is stored, never the prompt or instruction text.
	stored := strings.Builder{}
	for _, span := range attempt.Spans {
		for k, v := range span.Attributes {
			stored.WriteString(k + "=" + v + "\n")
		}
	}
	for _, item := range attempt.Context {
		stored.WriteString(item.Key + item.Reason + "\n")
	}
	for _, rec := range records {
		for _, line := range strings.Split(rec.Prompt, "\n") {
			if line = strings.TrimSpace(line); len(line) > 40 && strings.Contains(stored.String(), line) {
				t.Fatalf("prompt text must not be persisted: %q", line)
			}
		}
	}
}
