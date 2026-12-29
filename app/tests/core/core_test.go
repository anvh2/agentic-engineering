package core_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/go-logr/logr"

	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

type fixture struct {
	t      *testing.T
	svc    coretest.Services
	store  *storage.Store
	db     *sql.DB
	path   string
	obj    coretest.Execution
	other  coretest.Execution
	claude int64
	codex  int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := coretest.New(t)
	return &fixture{t: t, svc: f.Service, store: f.Store, db: f.DB, path: f.Path, obj: f.Main, other: f.Other, claude: f.Claude, codex: f.Codex}
}

func (f *fixture) input(participantID int64, trigger models.TurnTrigger, prompt string) exemodels.BeginTurnInput {
	return exemodels.BeginTurnInput{ParticipantID: participantID, AttemptID: f.obj.AttemptID, Trigger: trigger, Prompt: prompt}
}

func (f *fixture) begin(participantID int64, prompt string) (exemodels.TurnLease, error) {
	return f.svc.BeginTurn(context.Background(), f.input(participantID, models.TurnTriggerHuman, prompt))
}

func (f *fixture) principal(participantID int64) (executionapi.Principal, exemodels.TurnLease) {
	f.t.Helper()
	ctx := context.Background()
	l, err := f.svc.BeginTurn(ctx, f.input(participantID, models.TurnTriggerStart, "start"))
	if err != nil {
		f.t.Fatal(err)
	}
	p, err := f.svc.Authenticate(ctx, l.Token)
	if err != nil {
		f.t.Fatal(err)
	}
	return p, l
}

func TestParticipantHandlesAndObjectiveView(t *testing.T) {
	f := newFixture(t)
	p, _ := f.principal(f.codex)
	v, err := f.svc.Objective(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if v.You.Username != "codex-developer" || len(v.Participants) != 2 || v.Title != "fixture issue" {
		t.Fatalf("unexpected view: %+v", v)
	}
}

func TestFailedParticipantSaveLeavesNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	execution := coretest.SeedExecution(t, f.store)
	known := coretest.SeedAgent(t, f.store, "partial-developer", "Developer", models.HarnessClaude)
	err := f.store.SaveParticipants(ctx, []models.ExecutionParticipant{
		{ExecutionID: execution.ID, AgentID: known, Username: "partial-developer", Harness: models.HarnessClaude, Duty: models.DutyAssignee, Workdir: "/tmp"},
		{ExecutionID: execution.ID, AgentID: 1 << 40, Username: "ghost", Harness: models.HarnessCodex, Duty: models.DutyReviewer, Workdir: "/tmp"},
	})
	if err == nil {
		t.Fatal("an unknown agent was accepted")
	}
	saved, err := f.store.Participants(ctx, execution.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != 0 {
		t.Fatalf("partial participants persisted: %+v", saved)
	}
}

func TestSendIsIdempotentAndConflictsOnDifferentContent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p, _ := f.principal(f.claude)
	in := collaborationapi.SendMessageInput{To: "codex-developer", Body: "hello", IdempotencyKey: "k1"}
	a, err := f.svc.SendMessage(ctx, p, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.SendMessage(ctx, p, in)
	if err != nil || b.ID != a.ID || !b.CreatedAt.Equal(a.CreatedAt) {
		t.Fatalf("replay must return the original: %v %+v %+v", err, a, b)
	}
	in.Body = "different"
	if _, err := f.svc.SendMessage(ctx, p, in); !errors.Is(err, erp.Conflict) {
		t.Fatalf("want conflict, got %v", err)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("want 1 row, got %d", n)
	}
}

func TestSendValidation(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p, _ := f.principal(f.claude)
	cases := []collaborationapi.SendMessageInput{
		{To: "codex-developer", Body: "", IdempotencyKey: "a"},
		{To: "codex-developer", Body: "x", IdempotencyKey: ""},
		{To: "claude-reviewer", Body: "x", IdempotencyKey: "b"},
		{
			To:             "codex-developer",
			Body:           string(make([]byte, collaborationapi.MaxMessageBytes+1)),
			IdempotencyKey: "c",
		},
		{To: "codex-developer", Body: "\xff", IdempotencyKey: "d"},
	}
	for i, c := range cases {
		if _, err := f.svc.SendMessage(ctx, p, c); !errors.Is(err, erp.InvalidArgument) {
			t.Errorf("case %d: want invalid argument, got %v", i, err)
		}
	}
	if _, err := f.svc.SendMessage(ctx, p, collaborationapi.SendMessageInput{To: "claude-developer", Body: "x", IdempotencyKey: "e"}); !errors.Is(err, erp.NotFound) {
		t.Errorf("foreign recipient: want not found, got %v", err)
	}
}

func TestReadMessagesScopeOrderCursorAndPaging(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pc, _ := f.principal(f.claude)
	px, _ := f.principal(f.codex)
	for i := 0; i < 3; i++ {
		if _, err := f.svc.SendMessage(ctx, pc, collaborationapi.SendMessageInput{
			To:             "codex-developer",
			Body:           fmt.Sprint("m", i),
			IdempotencyKey: fmt.Sprint("k", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.SendMessage(ctx, pc, collaborationapi.SendMessageInput{To: "", Body: "broadcast", IdempotencyKey: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SendMessage(ctx, px, collaborationapi.SendMessageInput{To: "claude-reviewer", Body: "own", IdempotencyKey: "o"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PostHumanMessage(ctx, f.obj.IssueID, "codex-developer", "from director", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PostHumanMessage(ctx, f.other.IssueID, "", "other objective", ""); err != nil {
		t.Fatal(err)
	}

	page, err := f.svc.ReadMessages(ctx, px, collaborationapi.AfterUnread, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 || !page.HasMore || page.Messages[0].Content != "m0" || page.Messages[1].Content != "m1" {
		t.Fatalf("first page: %+v", page)
	}
	page, err = f.svc.ReadMessages(ctx, px, collaborationapi.AfterUnread, 10)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, m := range page.Messages {
		bodies = append(bodies, m.Content)
	}
	if fmt.Sprint(bodies) != "[m2 broadcast from director]" || page.HasMore {
		t.Fatalf("second page: %v has_more=%v", bodies, page.HasMore)
	}
	page, err = f.svc.ReadMessages(ctx, px, collaborationapi.AfterUnread, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 0 {
		t.Fatalf("cursor did not advance: %+v", page)
	}
	page, err = f.svc.ReadMessages(ctx, px, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 5 {
		t.Fatalf("explicit reread: got %d", len(page.Messages))
	}
	if _, err := f.svc.ReadMessages(ctx, px, -2, 10); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("want invalid after, got %v", err)
	}
}

func TestReadMessagesBoundsOutputWithoutAdvancingPastUnread(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	pc, _ := f.principal(f.claude)
	px, _ := f.principal(f.codex)
	for i := range 6 {
		if _, err := f.svc.SendMessage(ctx, pc, collaborationapi.SendMessageInput{
			To:             "codex-developer",
			Body:           strings.Repeat("x", collaborationapi.MaxMessageBytes),
			IdempotencyKey: fmt.Sprint("large-", i),
		}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := f.svc.ReadMessages(ctx, px, collaborationapi.AfterUnread, 10)
	if err != nil || len(first.Messages) != 4 || !first.HasMore {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := f.svc.ReadMessages(ctx, px, collaborationapi.AfterUnread, 10)
	if err != nil || len(second.Messages) != 2 || second.HasMore || second.Messages[0].ID <= first.NextAfterID {
		t.Fatalf("second=%+v err=%v", second, err)
	}
}

func TestTokenLifecycle(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, bad := range []string{"", "garbage", "aet_unknown"} {
		if _, err := f.svc.Authenticate(ctx, bad); !errors.Is(err, erp.Unauthenticated) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
	_, l := f.principal(f.claude)
	if l.NativeSessionID == "" || !l.NewSession || l.Instructions != "bootstrap" {
		t.Fatalf("claude session must pre-assign a native id: %+v", l)
	}
	var stored int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE name = 'turn_tokens'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatal("a token table exists")
	}
	if err := f.svc.FinishTurn(ctx, l.TurnID, exemodels.TurnOutcome{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, l.Token); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("finished turn token must be revoked: %v", err)
	}
}

func TestSingleFlightResumeAndRecovery(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, l := f.principal(f.codex)
	if _, err := f.begin(f.codex, "again"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("second concurrent turn: %v", err)
	}
	if err := f.svc.RecordNativeSession(ctx, l.TurnID, "thread-1"); err != nil {
		t.Fatal(err)
	}
	n, err := f.svc.RecoverInterrupted(ctx)
	if err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	if _, err := f.svc.Authenticate(ctx, l.Token); !errors.Is(err, erp.Unauthenticated) {
		t.Fatal("interrupted turn token still valid")
	}
	if err := f.svc.FinishTurn(ctx, l.TurnID, exemodels.TurnOutcome{}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("late result for interrupted turn must be rejected: %v", err)
	}
	l2, err := f.begin(f.codex, "continue")
	if err != nil || l2.NewSession || l2.NativeSessionID != "thread-1" || l2.SessionID != l.SessionID || l2.Instructions != "" {
		t.Fatalf("resume lease: %v %+v", err, l2)
	}
	if err := f.svc.RecordNativeSession(ctx, l2.TurnID, "thread-2"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("native id must not be silently replaced: %v", err)
	}
}

func TestUsageRecordedOnceWithUnknownsPreserved(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, l := f.principal(f.codex)
	i := func(v int64) *int64 { return &v }
	u := agent.Usage{
		Provider:             agent.Codex,
		Model:                "m",
		UncachedInput:        i(8149),
		CacheRead:            i(55552),
		CacheWrite:           i(0),
		Output:               i(124),
		NormalizationVersion: 1,
		Raw:                  json.RawMessage(`{"input_tokens":63701}`),
	}
	res := agent.TurnResult{Usage: []agent.Usage{u, u}, NativeSessionID: "t"}
	if err := f.svc.FinishTurn(ctx, l.TurnID, exemodels.TurnOutcome{Result: res}); err != nil {
		t.Fatal(err)
	}
	var n int
	var reasoning, cost any
	var kind string
	if err := f.db.QueryRow(`SELECT COUNT(*), MAX(reasoning), MAX(cost_micro_usd), MAX(cost_kind) FROM usage`).Scan(&n, &reasoning, &cost, &kind); err != nil {
		t.Fatal(err)
	}
	if n != 1 || reasoning != nil || cost != nil || kind != "UNKNOWN" {
		t.Fatalf("usage rows=%d reasoning=%v cost=%v kind=%s", n, reasoning, cost, kind)
	}
}

func TestResumedClaudeSessionTotalsAreStoredPerTurn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, first := f.principal(f.claude)
	i := func(v int64) *int64 { return &v }
	c := func(v float64) *float64 { return &v }
	created := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-haiku-5-5",
		NormalizationVersion: 3,
		UncachedInput:        i(18),
		CacheRead:            i(438345),
		CacheWrite:           i(46351),
		Output:               i(3760),
		CostUSDEstimate:      c(0.01553545),
		SessionCumulative:    true,
		SessionStart:         true,
		PeakContext:          i(56090),
		Raw:                  json.RawMessage(`{}`),
	}
	if err := f.svc.FinishTurn(ctx, first.TurnID, exemodels.TurnOutcome{
		Result: agent.TurnResult{Usage: []agent.Usage{created}, NativeSessionID: first.NativeSessionID},
	}); err != nil {
		t.Fatal(err)
	}
	second, err := f.begin(f.claude, "complete verification")
	if err != nil || second.SessionID != first.SessionID {
		t.Fatalf("resume: %v", err)
	}
	resumed := agent.Usage{
		Provider:             agent.Claude,
		Model:                "claude-haiku-5-5",
		NormalizationVersion: 3,
		UncachedInput:        i(26),
		CacheRead:            i(679759),
		CacheWrite:           i(55671),
		Output:               i(6372),
		CostUSDEstimate:      c(0.02112039),
		SessionCumulative:    true,
		PeakContext:          i(65410),
		Raw:                  json.RawMessage(`{}`),
		Turn:                 &agent.TurnTokens{UncachedInput: 8, CacheRead: 241414, CacheWrite: 9320, Output: 2612},
	}
	if err := f.svc.FinishTurn(ctx, second.TurnID, exemodels.TurnOutcome{
		Result: agent.TurnResult{Usage: []agent.Usage{resumed}, NativeSessionID: second.NativeSessionID},
	}); err != nil {
		t.Fatal(err)
	}
	var input, read, write, output, peak int64
	var cost float64
	if err := f.db.QueryRow(`SELECT uncached_input, cache_read, cache_write, output, cost_micro_usd / 1e6, peak_context FROM usage WHERE turn_id = ?`, second.TurnID).
		Scan(&input, &read, &write, &output, &cost, &peak); err != nil {
		t.Fatal(err)
	}
	if input != 8 || read != 241414 || write != 9320 || output != 2612 || math.Abs(cost-(0.02112039-0.01553545)) > 2e-6 {
		t.Fatalf("resumed turn stored %d/%d/%d/%d $%f, want 8/241414/9320/2612 $0.00558494", input, read, write, output, cost)
	}
	if peak != 65410 {
		t.Fatalf("resumed turn peak context = %d, want 65410", peak)
	}
	turns, err := f.store.Turns(ctx, f.obj.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	peaks := map[int64]int64{}
	for _, turn := range turns {
		for _, u := range turn.Usage {
			if u.PeakContext != nil {
				peaks[turn.ID] = *u.PeakContext
			}
		}
	}
	if peaks[first.TurnID] != 56090 || peaks[second.TurnID] != 65410 {
		t.Fatalf("listed peak contexts = %v, want 56090 and 65410", peaks)
	}
	var total int64
	if err := f.db.QueryRow(`SELECT SUM(uncached_input + cache_read + cache_write) FROM usage`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 484714+250742 {
		t.Fatalf("stored input across both turns = %d, want the requests' 735,456", total)
	}
}

func TestLostClaudeTurnDoesNotUnsettleTheNextTurn(t *testing.T) {
	ctx := context.Background()
	i := func(v int64) *int64 { return &v }
	c := func(v float64) *float64 { return &v }
	for name, tc := range map[string]struct {
		total    agent.Usage
		coverage string
		cost     any
	}{
		"totals without the lost turn": {
			total: agent.Usage{
				UncachedInput:   i(30),
				CacheRead:       i(300),
				CacheWrite:      i(60),
				Output:          i(90),
				CostUSDEstimate: c(0.03),
			},
			coverage: "COMPLETE",
			cost:     0.02,
		},
		"totals with the lost turn": {
			total: agent.Usage{
				UncachedInput:   i(35),
				CacheRead:       i(350),
				CacheWrite:      i(65),
				Output:          i(95),
				CostUSDEstimate: c(0.04),
			},
			coverage: "PARTIAL",
			cost:     nil,
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			report := func(u agent.Usage) agent.Usage {
				u.Provider, u.Model, u.NormalizationVersion = agent.Claude, "claude-haiku-5-5", agent.NormalizationVersion
				return u
			}
			_, first := f.principal(f.claude)
			spent := agent.Usage{
				UncachedInput:     i(10),
				CacheRead:         i(100),
				CacheWrite:        i(20),
				Output:            i(30),
				CostUSDEstimate:   c(0.01),
				SessionCumulative: true,
				SessionStart:      true,
			}
			done := report(spent)
			if err := f.svc.FinishTurn(ctx, first.TurnID, exemodels.TurnOutcome{
				Result: agent.TurnResult{Usage: []agent.Usage{done}, NativeSessionID: first.NativeSessionID},
			}); err != nil {
				t.Fatal(err)
			}
			lost, err := f.begin(f.claude, "lost")
			if err != nil {
				t.Fatal(err)
			}
			if n, err := f.svc.RecoverInterrupted(ctx); err != nil || n != 1 {
				t.Fatalf("recovered %d turns: %v", n, err)
			}
			partial := agent.Usage{
				UncachedInput: i(5),
				CacheRead:     i(50),
				CacheWrite:    i(5),
				Output:        i(5),
				Partial:       true,
			}
			bound := report(partial)
			if err := f.svc.RecordLostTurnUsage(ctx, lost.TurnID, []agent.Usage{bound}); err != nil {
				t.Fatal(err)
			}
			retry, err := f.begin(f.claude, "retry")
			if err != nil {
				t.Fatal(err)
			}
			total := report(tc.total)
			total.SessionCumulative = true
			total.Turn = &agent.TurnTokens{UncachedInput: 20, CacheRead: 200, CacheWrite: 40, Output: 60}
			if err := f.svc.FinishTurn(ctx, retry.TurnID, exemodels.TurnOutcome{
				Result: agent.TurnResult{Usage: []agent.Usage{total}, NativeSessionID: retry.NativeSessionID},
			}); err != nil {
				t.Fatal(err)
			}
			var input, output int64
			var coverage string
			var cost any
			if err := f.db.QueryRow(`SELECT uncached_input, output, coverage, ROUND(cost_micro_usd / 1e6, 6) FROM usage WHERE turn_id = ?`, retry.TurnID).Scan(&input, &output, &coverage, &cost); err != nil {
				t.Fatal(err)
			}
			if input != 20 || output != 60 || coverage != tc.coverage || cost != tc.cost {
				t.Fatalf("retry = %d in, %d out, %s, cost %v; want 20, 60, %s, %v", input, output, coverage, cost, tc.coverage, tc.cost)
			}
		})
	}
}

func TestReopenPreservesOrderingAndCursor(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pc, _ := f.principal(f.claude)
	px, lx := f.principal(f.codex)
	if _, err := f.svc.SendMessage(ctx, pc, collaborationapi.SendMessageInput{To: "codex-developer", Body: "one", IdempotencyKey: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SendMessage(ctx, pc, collaborationapi.SendMessageInput{To: "codex-developer", Body: "two", IdempotencyKey: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReadMessages(ctx, px, collaborationapi.AfterUnread, 1); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.RecordNativeSession(ctx, lx.TurnID, codexThread); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := storage.Open(ctx, f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	svc := coretest.NewServices(storage.NewStore(db), logr.Discard())
	if n, err := svc.RecoverInterrupted(ctx); err != nil || n != 2 {
		t.Fatalf("expected both running turns interrupted, got %d", n)
	}
	l, err := svc.BeginTurn(ctx, f.input(f.codex, models.TurnTriggerHuman, "resume"))
	if err != nil || l.SessionID != lx.SessionID {
		t.Fatalf("resume after reopen: %v", err)
	}
	p, err := svc.Authenticate(ctx, l.Token)
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.ReadMessages(ctx, p, collaborationapi.AfterUnread, 10)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Content != "two" {
		t.Fatalf("after reopen: %v %+v", err, page)
	}
	c, err := svc.SendMessage(ctx, p, collaborationapi.SendMessageInput{To: "claude-reviewer", Body: "three", IdempotencyKey: "3"})
	if err != nil {
		t.Fatal(err)
	}
	if c.ID <= page.Messages[0].ID {
		t.Fatalf("sequence went backwards: %d <= %d", c.ID, page.Messages[0].ID)
	}
}

func TestMutationsRevalidateTheLiveTurn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p, l := f.principal(f.codex)
	if err := f.svc.FinishTurn(ctx, l.TurnID, exemodels.TurnOutcome{Result: agent.TurnResult{Interrupted: true}}); err != nil {
		t.Fatal(err)
	}
	checks := map[string]error{}
	_, checks["send"] = f.svc.SendMessage(ctx, p, collaborationapi.SendMessageInput{To: "claude-reviewer", Body: "late", IdempotencyKey: "late"})
	_, checks["read"] = f.svc.ReadMessages(ctx, p, collaborationapi.AfterUnread, 10)
	_, checks["objective"] = f.svc.Objective(ctx, p)
	for name, err := range checks {
		if !errors.Is(err, erp.Unauthenticated) {
			t.Errorf("%s after turn end: want erp.Unauthenticated, got %v", name, err)
		}
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM messages`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("stale write persisted")
	}
}

// A launch that names a harness resumes only a session of that harness; a
// launch that names no binary keeps resuming, as it did before kinds were
// compared.
func TestSessionResumesOnlyUnderTheParticipantsHarness(t *testing.T) {
	for _, tc := range []struct {
		name   string
		binary agent.Binary
		resume bool
	}{
		{name: "unnamed binary", resume: true},
		{name: "same harness", binary: agent.Binary{Kind: agent.Codex}, resume: true},
		{name: "other harness", binary: agent.Binary{Kind: agent.Claude}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			_, l := f.principal(f.codex)
			if err := f.svc.RecordNativeSession(ctx, l.TurnID, "thread-1"); err != nil {
				t.Fatal(err)
			}
			if _, err := f.svc.RecoverInterrupted(ctx); err != nil {
				t.Fatal(err)
			}
			input := f.input(f.codex, models.TurnTriggerHuman, "continue")
			input.Binary = tc.binary
			next, err := f.svc.BeginTurn(ctx, input)
			if err != nil {
				t.Fatal(err)
			}
			if resumed := !next.NewSession && next.NativeSessionID == "thread-1"; resumed != tc.resume {
				t.Fatalf("resumed = %t, want %t: %+v", resumed, tc.resume, next)
			}
		})
	}
}
