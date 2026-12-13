//go:build duckdbintegration

package duckdb_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
)

func reopen(t *testing.T, path string) (*duckdb.Store, func()) {
	t.Helper()
	db, err := duckdb.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := duckdb.ApplyMigrations(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	store, err := duckdb.New(db)
	if err != nil {
		t.Fatal(err)
	}
	return store, func() { _ = db.Close() }
}

func TestCrashLeavesRunningTraceThatReconcilesAsInterrupted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	store, closeStore := reopen(t, path)
	recorder, err := tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Crash",
	}
	attempt := recorder.Begin(attemptInfo)
	done := attempt.Start(attempt.Root(), "PREPARATION", "execution.prepare", observability.SourceAeRuntime, "", nil)
	done.End(observability.SpanStatusSucceeded, nil)
	attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil) // never ends
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	closeStore() // simulates the process dying without finalizing
	crashed := time.Now()
	time.Sleep(1500 * time.Millisecond) // downtime that is not execution time

	store, closeStore = reopen(t, path)
	defer closeStore()
	recorder, err = tracing.New(store, tracing.Config{})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = recorder.Close(context.Background()) }()
	running, err := store.GetTrace(t.Context(), "e", 1)
	if err != nil || running.Summary.Finalized {
		t.Fatalf("a crashed attempt must still be readable as unfinalized: %v %+v", err, running.Summary)
	}
	resolve := func(observability.Trace) (observability.TraceStatus, bool) {
		return observability.TraceStatusInterrupted, true
	}
	for i, want := range []int{1, 0} { // the second pass finds nothing: idempotent
		n, err := recorder.Reconcile(t.Context(), store, resolve)
		if err != nil || n != want {
			t.Fatalf("reconcile %d: n=%d err=%v", i, n, err)
		}
	}
	got, err := store.GetTrace(t.Context(), "e", 1)
	if err != nil || !got.Summary.Finalized || got.Summary.Trace.Status != observability.TraceStatusInterrupted {
		t.Fatalf("trace not finalized: %v %+v", err, got.Summary)
	}
	ended := got.Summary.Trace.EndedAt
	if ended == nil || ended.After(crashed.Add(time.Second)) || ended.Before(got.Summary.Trace.StartedAt) {
		t.Fatalf("a crashed attempt ends where its record stops (crashed %s), not when it was noticed: %v", crashed.UTC(), ended)
	}
	byName := map[string]observability.SpanStatus{}
	for _, span := range got.Spans {
		byName[span.Name] = span.Status
	}
	if byName["agent.turn"] != observability.SpanStatusUnavailable || byName["execution.prepare"] != observability.SpanStatusSucceeded {
		t.Fatalf("open spans must read as unavailable, finished ones keep their outcome: %v", byName)
	}
	if s := recorder.Stats(); s.Failed != 0 || s.Dropped != 0 {
		t.Fatalf("reconcile lost telemetry: %+v", s)
	}
}

func TestReplayedTelemetryNeverDoubleCountsUsage(t *testing.T) {
	store, closeStore := reopen(t, filepath.Join(t.TempDir(), "observability.duckdb"))
	defer closeStore()
	recorder, err := tracing.New(store, tracing.Config{FlushInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	out := int64(10)
	attemptInfo := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Replay",
	}
	attempt := recorder.Begin(attemptInfo)
	model := attempt.Start(attempt.Root(), "MODEL", "model.usage", observability.SourceNativeHarness, "model:t1", nil)
	for i := 0; i < 3; i++ { // the same events delivered three times
		attempt.Usage(model, observability.SpanUsage{Provider: "CLAUDE", Model: "m", OutputTokens: &out})
		model.End(observability.SpanStatusSucceeded, nil)
		attempt.Start(attempt.Root(), "MODEL", "model.usage", observability.SourceNativeHarness, "model:t1", nil)
	}
	if err := recorder.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetTrace(t.Context(), "e", 1)
	if err != nil {
		t.Fatal(err)
	}
	u := got.Summary.Usage
	if u.Records != 1 || u.OutputTokens == nil || *u.OutputTokens != 10 || u.CacheReadTokens != nil || u.Simulated || len(got.Spans) != 2 {
		t.Fatalf("replay must not duplicate, and missing counters must stay unknown: %+v spans=%d", u, len(got.Spans))
	}
	if s := recorder.Stats(); s.Failed != 0 {
		t.Fatalf("an identical replay is a no-op, not a failure: %+v", s)
	}
}

func TestNewProcessContinuesAnAttemptWithoutCollisions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "observability.duckdb")
	info := tracing.AttemptInfo{
		ProjectUID:   "p",
		IssueUID:     "i",
		ExecutionUID: "e",
		Attempt:      1,
		Name:         "Resume",
	}
	turn := func(recorder *tracing.Recorder) {
		attempt := recorder.Begin(info)
		snap := attempt.Agent("agent-1", "Developer", "CLAUDE")
		span := attempt.Start(attempt.Root(), "AGENT", "agent.turn", observability.SourceAeRuntime, "turn:1", nil)
		attempt.Turn(span, snap, "turn:1", "IMPLEMENTING", observability.TurnStatusSucceeded, time.Now())
		span.End(observability.SpanStatusSucceeded, nil)
		if err := recorder.Flush(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 2; i++ { // the second pass is a new process after a restart
		store, closeStore := reopen(t, path)
		recorder, err := tracing.New(store, tracing.Config{})
		if err != nil {
			t.Fatal(err)
		}
		turn(recorder)
		if s := recorder.Stats(); s.Failed != 0 || s.Dropped != 0 {
			t.Fatalf("pass %d lost telemetry: %+v", i, s)
		}
		_ = recorder.Close(t.Context())
		closeStore()
	}
	store, closeStore := reopen(t, path)
	defer closeStore()
	got, err := store.GetTrace(t.Context(), "e", 1)
	if err != nil {
		t.Fatal(err)
	}
	roots := 0
	for _, span := range got.Spans {
		if span.ParentUID == "" {
			roots++
		}
	}
	if roots != 1 || len(got.Turns) != 2 || got.Turns[0].Ordinal != 1 || got.Turns[1].Ordinal != 2 || len(got.Agents) != 1 {
		t.Fatalf("continued attempt must keep one root, one agent and increasing ordinals: roots=%d turns=%+v agents=%d", roots, got.Turns, len(got.Agents))
	}
}
