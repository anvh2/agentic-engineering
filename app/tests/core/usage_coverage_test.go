package core_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

// #125 regression tests. The usage values are what the Claude stream produces
// for the reduced AEP-07 fixtures in internal/external/agent/testdata (verified
// there by the TestAEP07* replays); core decides what each turn is charged.

type storedUsage struct {
	input, read, write, output *int64
	cost                       *float64
	coverage                   string
}

func (f *fixture) stored(turnID, model string) storedUsage {
	f.t.Helper()
	var u storedUsage
	if err := f.db.QueryRow(`SELECT uncached_input, cache_read, cache_write, output, cost_usd_estimate, coverage
		FROM usage_records WHERE turn_id = ? AND model = ?`, turnID, model).
		Scan(&u.input, &u.read, &u.write, &u.output, &u.cost, &u.coverage); err != nil {
		f.t.Fatalf("usage of %s/%s: %v", turnID, model, err)
	}
	return u
}

// finish ends the participant's current turn with the given usage and begins
// the next turn of the same session.
func (f *fixture) finish(lease runtimeapi.TurnLease, result agent.TurnResult, next bool) runtimeapi.TurnLease {
	f.t.Helper()
	return f.finishAs(f.claude, lease, result, next)
}

// finishAs is finish for the turn of another participant.
func (f *fixture) finishAs(participant string, lease runtimeapi.TurnLease, result agent.TurnResult, next bool) runtimeapi.TurnLease {
	f.t.Helper()
	ctx := context.Background()
	result.NativeSessionID = lease.NativeSessionID
	if err := f.svc.FinishTurn(ctx, lease.TurnID, runtimeapi.TurnOutcome{Result: result}); err != nil {
		f.t.Fatal(err)
	}
	if !next {
		return runtimeapi.TurnLease{}
	}
	following, err := f.svc.BeginTurn(ctx, participant, runtimeapi.TriggerHuman, "continue", "", agent.Binary{})
	if err != nil || following.SessionID != lease.SessionID {
		f.t.Fatalf("the session must continue: %v", err)
	}
	return following
}

func i64(v int64) *int64         { return &v }
func f64(v float64) *float64     { return &v }
func eqI(p *int64, v int64) bool { return p != nil && *p == v }

func sessionTotal(model string, in, read, write, out int64, cost float64, turn *agent.TurnTokens) agent.Usage {
	return agent.Usage{
		Provider:             agent.Claude,
		Model:                model,
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        i64(in),
		CacheRead:            i64(read),
		CacheWrite:           i64(write),
		Output:               i64(out),
		CostUSDEstimate:      f64(cost),
		SessionCumulative:    true,
		Turn:                 turn,
		Raw:                  json.RawMessage(`{}`),
	}
}

// AEP-07 attempts 15–17 (Claude Code 2.1.332): the first turn of the session
// reports its own counters; every later turn reports the session total beside
// its own proven tokens, as a resumed Claude process still may. The earlier rows of the session are the
// baseline, so each turn is charged exactly its own tokens and the cost
// difference, and the session's costs add up to the last reported total.
func TestClaudeSessionTotalsAreChargedPerTurn(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.claude)
	const model = "claude-sonnet-5-5"
	first := agent.Usage{
		Provider:             agent.Claude,
		Model:                model,
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        i64(116),
		CacheRead:            i64(3_834_032),
		CacheWrite:           i64(100_739),
		Output:               i64(29_269),
		CostUSDEstimate:      f64(1.0792812),
		Raw:                  json.RawMessage(`{}`),
	}
	turns := []string{lease.TurnID}
	lease = f.finish(lease, agent.TurnResult{Usage: []agent.Usage{first}}, true)
	reports := []agent.Usage{
		sessionTotal(model, 130, 4_602_490, 115_206, 33_759, 1.258923, &agent.TurnTokens{UncachedInput: 14, CacheRead: 768_458, CacheWrite: 14_467, Output: 4_490}),
		sessionTotal(model, 138, 4_952_458, 120_947, 35_684, 1.3361498, &agent.TurnTokens{UncachedInput: 8, CacheRead: 349_968, CacheWrite: 5_741, Output: 1_925}),
		sessionTotal(model, 168, 6_778_409, 255_037, 39_381, 2.0921349, &agent.TurnTokens{UncachedInput: 30, CacheRead: 1_825_951, CacheWrite: 134_090, Output: 3_697}),
	}
	for n, report := range reports {
		turns = append(turns, lease.TurnID)
		lease = f.finish(lease, agent.TurnResult{Usage: []agent.Usage{report}}, n < len(reports)-1)
	}
	wantCost := []float64{1.0792812, 1.258923 - 1.0792812, 1.3361498 - 1.258923, 2.0921349 - 1.3361498}
	var total float64
	for n, turn := range turns {
		u := f.stored(turn, model)
		if u.coverage != "COMPLETE" || u.cost == nil || math.Abs(*u.cost-wantCost[n]) > 1e-9 {
			t.Fatalf("turn %d: coverage %s cost %v, want COMPLETE $%f", n+1, u.coverage, u.cost, wantCost[n])
		}
		total += *u.cost
		if n == 0 {
			continue
		}
		want := reports[n-1].Turn
		if !eqI(u.input, want.UncachedInput) || !eqI(u.read, want.CacheRead) || !eqI(u.write, want.CacheWrite) || !eqI(u.output, want.Output) {
			t.Fatalf("turn %d stored its share wrong: %+v, want %+v", n+1, u, want)
		}
	}
	if math.Abs(total-2.0921349) > 1e-9 {
		t.Fatalf("session cost %f, want the last reported total 2.0921349", total)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 0 || spend.UnreportedRecords != 0 {
		t.Fatalf("every turn is fully measured: %+v %v", spend, err)
	}
}

// AEP-07 attempt 14 (Claude Code 2.1.59), all three developer turns, each in a
// process started for it. The adapter passes each invocation's report as the
// turn's own (TestAEP07CompactedTurnOfAFreshProcessIsChargedInFull), the
// compacted revise turn included. Every turn is stored COMPLETE with its
// models' costs, which add up to the three reported totals, and no turn is
// left unmeasured.
func TestFreshClaudeInvocationsAreChargedInFull(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.claude)
	const main, aux = "claude-sonnet-4-6", "claude-haiku-4-5-20251001"
	own := func(model string, in, read, write, out int64, cost float64) agent.Usage {
		return agent.Usage{
			Provider:             agent.Claude,
			Model:                model,
			NormalizationVersion: agent.NormalizationVersion,
			UncachedInput:        i64(in),
			CacheRead:            i64(read),
			CacheWrite:           i64(write),
			Output:               i64(out),
			CostUSDEstimate:      f64(cost),
			Raw:                  json.RawMessage(`{}`),
		}
	}
	reports := [][]agent.Usage{
		{own(aux, 20_871, 0, 12_832, 1_880, 0.046311), own(main, 86, 7_462_419, 143_025, 38_729, 5.59377075)},
		{own(aux, 1_463, 0, 0, 128, 0.002103), own(main, 45, 3_140_846, 360_493, 23_492, 4.41102925)},
		{own(aux, 8_379, 0, 0, 759, 0.012174), own(main, 30, 1_974_240, 85_505, 15_021, 1.89720125)},
	}
	var turns []string
	for n, report := range reports {
		turns = append(turns, lease.TurnID)
		lease = f.finish(lease, agent.TurnResult{Usage: report}, n < len(reports)-1)
	}
	var total float64
	for n, turn := range turns {
		for _, want := range reports[n] {
			u := f.stored(turn, want.Model)
			if u.coverage != "COMPLETE" || u.cost == nil || math.Abs(*u.cost-*want.CostUSDEstimate) > 1e-9 ||
				!eqI(u.input, *want.UncachedInput) || !eqI(u.write, *want.CacheWrite) || !eqI(u.output, *want.Output) {
				t.Fatalf("turn %d %s: %+v cost=%v, want the invocation's report, COMPLETE", n+1, want.Model, u, u.cost)
			}
			total += *u.cost
		}
	}
	if math.Abs(total-(5.64008175+4.41313225+1.90937525)) > 1e-9 {
		t.Fatalf("session cost %f, want the sum of the three reported totals", total)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 0 || spend.UnreportedRecords != 0 {
		t.Fatalf("every turn is fully measured: %+v %v", spend, err)
	}
}

// A report of totals that cannot be attributed: the a14 revise figures as the
// adapter passes them when the process had run earlier turns, or the Claude
// Code version has no recorded invocation semantics. modelUsage is larger than
// the proven requests, yet it is not the session total either (it is smaller
// than the earlier turn's report). The proven tokens are stored, the rest is
// unattributed: the row is PARTIAL with unknown cost, the auxiliary model's
// ambiguous counters stay unknown, and the turn counts as incompletely measured.
func TestCompactedClaudeTurnStoresProvenTokensAsPartial(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.claude)
	const main, aux = "claude-sonnet-4-6", "claude-haiku-4-5-20251001"
	implement := []agent.Usage{
		{
			Provider:             agent.Claude,
			Model:                aux,
			NormalizationVersion: agent.NormalizationVersion,
			UncachedInput:        i64(20_871),
			CacheRead:            i64(0),
			CacheWrite:           i64(12_832),
			Output:               i64(1_880),
			CostUSDEstimate:      f64(0.046311),
			Raw:                  json.RawMessage(`{}`),
		},
		{
			Provider:             agent.Claude,
			Model:                main,
			NormalizationVersion: agent.NormalizationVersion,
			UncachedInput:        i64(86),
			CacheRead:            i64(7_462_419),
			CacheWrite:           i64(143_025),
			Output:               i64(38_729),
			CostUSDEstimate:      f64(5.59377075),
			Raw:                  json.RawMessage(`{}`),
		},
	}
	lease = f.finish(lease, agent.TurnResult{Usage: implement}, true)
	revise := lease.TurnID
	proven := &agent.TurnTokens{UncachedInput: 42, CacheRead: 3_140_846, CacheWrite: 211_093, Output: 18_056}
	f.finish(lease, agent.TurnResult{
		Usage: []agent.Usage{
			sessionTotal(aux, 1_463, 0, 0, 128, 0.002103, nil),
			sessionTotal(main, 45, 3_140_846, 360_493, 23_492, 4.41102925, proven),
		},
	}, false)

	u := f.stored(revise, main)
	if u.coverage != "PARTIAL" || u.cost != nil || !eqI(u.input, 42) || !eqI(u.read, 3_140_846) || !eqI(u.write, 211_093) || !eqI(u.output, 18_056) {
		t.Fatalf("main model: %+v cost=%v, want proven tokens, unknown cost, PARTIAL", u, u.cost)
	}
	a := f.stored(revise, aux)
	if a.coverage != "PARTIAL" || a.cost != nil || a.input != nil || a.output != nil {
		t.Fatalf("auxiliary model: %+v, want unknown counters, PARTIAL", a)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 1 {
		t.Fatalf("the compacted turn is not fully measured: %+v %v", spend, err)
	}
}

// An interrupted turn keeps the usage its stream proved, marked PARTIAL, with
// unknown output and cost, and is reported as incompletely measured.
func TestInterruptedTurnKeepsPartialUsage(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.claude)
	partial := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-sonnet-4-6",
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        i64(62),
		CacheRead:            i64(4_709_885),
		CacheWrite:           i64(175_885),
		Partial:              true,
		Raw:                  json.RawMessage(`null`),
	}
	f.finish(lease, agent.TurnResult{Usage: []agent.Usage{partial}, Interrupted: true}, false)
	u := f.stored(lease.TurnID, "claude-sonnet-4-6")
	if u.coverage != "PARTIAL" || !eqI(u.read, 4_709_885) || u.output != nil || u.cost != nil {
		t.Fatalf("interrupted turn: %+v cost=%v", u, u.cost)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 1 || spend.UnreportedRecords != 1 {
		t.Fatalf("partial usage must not count as a measured turn: %+v %v", spend, err)
	}
}

func TestFailedTurnKeepsPartialUsage(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.claude)
	partial := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-sonnet-4-6",
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        i64(5),
		CacheRead:            i64(300),
		CacheWrite:           i64(30),
		Partial:              true,
		Raw:                  json.RawMessage(`null`),
	}
	f.finish(lease, agent.TurnResult{Usage: []agent.Usage{partial}, ExitCode: 3}, false)
	u := f.stored(lease.TurnID, "claude-sonnet-4-6")
	if u.coverage != "PARTIAL" || !eqI(u.input, 5) || !eqI(u.read, 300) || !eqI(u.write, 30) || u.output != nil || u.cost != nil {
		t.Fatalf("failed turn must retain only its observed input lower bound: %+v", u)
	}
	var state string
	if err := f.db.QueryRow(`SELECT state FROM execution_turns WHERE id = ?`, lease.TurnID).Scan(&state); err != nil || state != "FAILED" {
		t.Fatalf("turn state = %q, err = %v; want FAILED", state, err)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 1 || spend.UnreportedRecords != 1 {
		t.Fatalf("partial crash usage must not satisfy budget coverage: %+v %v", spend, err)
	}
}

// A stream lost mid-turn reaches core as an error beside the adapter's result
// (the runner passes both): its observed usage is stored the same way, for
// Claude and Codex alike.
func TestLostStreamKeepsPartialUsage(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.claude)
	partial := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-sonnet-4-6",
		NormalizationVersion: agent.NormalizationVersion,
		UncachedInput:        i64(5),
		CacheRead:            i64(300),
		CacheWrite:           i64(30),
		Partial:              true,
		Raw:                  json.RawMessage(`null`),
	}
	outcome := runtimeapi.TurnOutcome{
		Result:   agent.TurnResult{Usage: []agent.Usage{partial}, ExitCode: 3, NativeSessionID: lease.NativeSessionID},
		StartErr: errors.New("native stream lost"),
	}
	if err := f.svc.FinishTurn(context.Background(), lease.TurnID, outcome); err != nil {
		t.Fatal(err)
	}
	if u := f.stored(lease.TurnID, "claude-sonnet-4-6"); u.coverage != "PARTIAL" || !eqI(u.read, 300) || u.output != nil || u.cost != nil {
		t.Fatalf("lost session must retain only its observed input lower bound: %+v", u)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 1 {
		t.Fatalf("partial usage must not satisfy budget coverage: %+v %v", spend, err)
	}
}

// A host application crash leaves the turn RUNNING with its usage only in
// memory. Recovery marks it INTERRUPTED with no usage row: it counts as
// unmeasured (never as free), so a HARD budget stops on it.
func TestHostCrashLeavesTheTurnUnmeasured(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, lease := f.principal(f.claude)
	if n, err := f.svc.RecoverInterrupted(ctx); err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	var state string
	var rows int
	if err := f.db.QueryRow(`SELECT state, (SELECT COUNT(*) FROM usage_records WHERE turn_id = execution_turns.id) FROM execution_turns WHERE id = ?`,
		lease.TurnID).Scan(&state, &rows); err != nil || state != "INTERRUPTED" || rows != 0 {
		t.Fatalf("recovered turn: state=%q usage rows=%d err=%v", state, rows, err)
	}
	spend, err := f.svc.ObjectiveSpend(ctx, f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 1 || spend.CostMicroUSD != 0 || spend.ReportedRecords != 0 {
		t.Fatalf("the recovered turn is unmeasured, not free: %+v %v", spend, err)
	}
}

// A Codex report is always the thread's running total. When a later report is
// lower than the previous one, the native thread was replaced (or its counters
// were reset), so the turn's share cannot be derived: it is stored unknown and,
// like every other usage the runtime cannot attribute, the turn must not be
// reported as fully measured. Budget and coverage readers rely on this.
func TestCodexCumulativeRegressionIsNotReportedAsComplete(t *testing.T) {
	f := newFixture(t)
	_, lease := f.principal(f.codex)
	const model = "gpt-5.6-luna"
	total := func(in, read, out int64) agent.Usage {
		return agent.Usage{
			Provider:             agent.Codex,
			Model:                model,
			NormalizationVersion: agent.NormalizationVersion,
			UncachedInput:        i64(in),
			CacheRead:            i64(read),
			CacheWrite:           i64(0),
			Output:               i64(out),
			SessionCumulative:    true,
			Raw:                  json.RawMessage(`{}`),
		}
	}
	first := lease.TurnID
	lease = f.finishAs(f.codex, lease, agent.TurnResult{Usage: []agent.Usage{total(1_000, 5_000, 400)}}, true)
	second := lease.TurnID
	lease = f.finishAs(f.codex, lease, agent.TurnResult{Usage: []agent.Usage{total(1_800, 9_000, 700)}}, true)
	third := lease.TurnID
	// The thread was replaced: its total starts again below the previous one.
	f.finishAs(f.codex, lease, agent.TurnResult{Usage: []agent.Usage{total(200, 1_000, 90)}}, false)

	if u := f.stored(first, model); u.coverage != "COMPLETE" || !eqI(u.input, 1_000) || !eqI(u.output, 400) {
		t.Fatalf("first turn: %+v", u)
	}
	if u := f.stored(second, model); u.coverage != "COMPLETE" || !eqI(u.input, 800) || !eqI(u.read, 4_000) || !eqI(u.output, 300) {
		t.Fatalf("second turn is the difference of two totals: %+v", u)
	}
	u := f.stored(third, model)
	if u.input != nil || u.read != nil || u.output != nil {
		t.Fatalf("a regression must stay unknown, never guessed: %+v", u)
	}
	if u.coverage != "PARTIAL" {
		t.Fatalf("a turn whose usage could not be derived was stored %s, want PARTIAL", u.coverage)
	}
	spend, err := f.svc.ObjectiveSpend(context.Background(), f.obj.ID)
	if err != nil || spend.TurnsWithoutUsage != 1 {
		t.Fatalf("the unmeasured turn must be counted: %+v %v", spend, err)
	}
}
