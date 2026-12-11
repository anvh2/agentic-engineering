package core_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

type fixture struct {
	t      *testing.T
	svc    *core.Service
	db     *sql.DB
	path   string
	obj    core.ObjectiveRecord
	other  core.ObjectiveRecord
	claude string // participant ids
	codex  string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := storage.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close fixture database: %v", err)
		}
	})
	f := &fixture{t: t, svc: core.New(storage.NewCoordination(db), logr.Discard()), db: db, path: path}
	prj, err := f.svc.CreateProject(ctx, "Agentic Engineering", "")
	if err != nil {
		t.Fatal(err)
	}
	wd := t.TempDir()
	f.obj, err = f.svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID:    prj.ID,
		Title:        "M1 slice",
		Description:  "messages flow",
		Participants: []core.ParticipantInput{{Agent: "claude", Role: "Reviewer", Workdir: wd}, {Agent: "codex", Role: "Developer", Workdir: wd}},
		Tasks:        []core.TaskInput{{Title: "storage"}, {Title: "mcp"}},
		WakeBudget:   2,
	})
	if err != nil {
		t.Fatal(err)
	}
	f.other, err = f.svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID:    prj.ID,
		Title:        "unrelated",
		Participants: []core.ParticipantInput{{Agent: "claude", Role: "Developer", Workdir: wd}},
		Tasks:        []core.TaskInput{{Title: "secret"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.claude = f.obj.Participants["claude-reviewer"]
	f.codex = f.obj.Participants["codex-developer"]
	return f
}

// principal starts a real turn and authenticates its token, the same path MCP uses.
func (f *fixture) principal(participantID string) (core.Principal, core.TurnLease) {
	f.t.Helper()
	ctx := context.Background()
	l, err := f.svc.BeginTurn(ctx, participantID, core.TriggerStart, "start", "bootstrap", agent.Binary{})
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
	v, err := f.svc.GetObjective(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	if v.You.Username != "codex-developer" || len(v.Participants) != 2 || len(v.Tasks) != 2 || v.ID != f.obj.ID {
		t.Fatalf("unexpected view: %+v", v)
	}
}

func TestFailedObjectiveCreationLeavesNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := f.svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID:    "prj_missing",
		Title:        "bad",
		Participants: []core.ParticipantInput{{Agent: "claude", Role: "A", Workdir: "/tmp"}},
	}); !errors.Is(err, erp.NotFound) {
		t.Fatalf("unknown project: want not found, got %v", err)
	}
	var projectID string
	if err := f.db.QueryRow(`SELECT id FROM projects LIMIT 1`).Scan(&projectID); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID:    projectID,
		Title:        "bad",
		Participants: []core.ParticipantInput{{Agent: "claude", Role: "A", Workdir: "/tmp"}, {Agent: "gemini", Role: "B", Workdir: "/tmp"}},
	})
	if !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("want invalid argument, got %v", err)
	}
	var n int
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM objectives WHERE title = 'bad'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("partial objective persisted")
	}
}

func TestSendIsIdempotentAndConflictsOnDifferentContent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p, _ := f.principal(f.claude)
	in := core.SendMessageInput{To: "codex-developer", Body: "hello", IdempotencyKey: "k1"}
	a, err := f.svc.SendMessage(ctx, p, in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.SendMessage(ctx, p, in)
	if err != nil || b.ID != a.ID || b.Seq != a.Seq || !b.CreatedAt.Equal(a.CreatedAt) {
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
	cases := []core.SendMessageInput{
		{To: "codex-developer", Body: "", IdempotencyKey: "a"},
		{To: "codex-developer", Body: "x", IdempotencyKey: ""},
		{To: "claude-reviewer", Body: "x", IdempotencyKey: "b"},
		{
			To:             "codex-developer",
			Body:           string(make([]byte, core.MaxMessageBytes+1)),
			IdempotencyKey: "c",
		},
		{To: "codex-developer", Body: "\xff", IdempotencyKey: "d"},
	}
	for i, c := range cases {
		if _, err := f.svc.SendMessage(ctx, p, c); !errors.Is(err, erp.InvalidArgument) {
			t.Errorf("case %d: want invalid argument, got %v", i, err)
		}
	}
	// A participant of another objective is not addressable and not revealed.
	if _, err := f.svc.SendMessage(ctx, p, core.SendMessageInput{To: "claude-developer", Body: "x", IdempotencyKey: "e"}); !errors.Is(err, erp.NotFound) {
		t.Errorf("foreign recipient: want not found, got %v", err)
	}
}

func TestReadMessagesScopeOrderCursorAndPaging(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pc, _ := f.principal(f.claude)
	px, _ := f.principal(f.codex)
	for i := 0; i < 3; i++ {
		if _, err := f.svc.SendMessage(ctx, pc, core.SendMessageInput{To: "codex-developer", Body: fmt.Sprint("m", i), IdempotencyKey: fmt.Sprint("k", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.SendMessage(ctx, pc, core.SendMessageInput{To: "", Body: "broadcast", IdempotencyKey: "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SendMessage(ctx, px, core.SendMessageInput{To: "claude-reviewer", Body: "own", IdempotencyKey: "o"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PostHumanMessage(ctx, f.obj.ID, "codex-developer", "from director", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.PostHumanMessage(ctx, f.other.ID, "", "other objective", ""); err != nil {
		t.Fatal(err)
	}

	page, err := f.svc.ReadMessages(ctx, px, core.AfterUnread, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 || !page.HasMore || page.Messages[0].Body != "m0" || page.Messages[1].Body != "m1" {
		t.Fatalf("first page: %+v", page)
	}
	page, err = f.svc.ReadMessages(ctx, px, core.AfterUnread, 10)
	if err != nil {
		t.Fatal(err)
	}
	var bodies []string
	for _, m := range page.Messages {
		bodies = append(bodies, m.Body)
	}
	if fmt.Sprint(bodies) != "[m2 broadcast from director]" || page.HasMore {
		t.Fatalf("second page: %v has_more=%v", bodies, page.HasMore)
	}
	page, err = f.svc.ReadMessages(ctx, px, core.AfterUnread, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 0 {
		t.Fatalf("cursor did not advance: %+v", page)
	}
	// An explicit cursor rereads without needing state; reading is non-destructive.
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
		if _, err := f.svc.SendMessage(ctx, pc, core.SendMessageInput{To: "codex-developer", Body: strings.Repeat("x", core.MaxMessageBytes), IdempotencyKey: fmt.Sprint("large-", i)}); err != nil {
			t.Fatal(err)
		}
	}
	first, err := f.svc.ReadMessages(ctx, px, core.AfterUnread, 10)
	if err != nil || len(first.Messages) != 4 || !first.HasMore {
		t.Fatalf("first=%+v err=%v", first, err)
	}
	second, err := f.svc.ReadMessages(ctx, px, core.AfterUnread, 10)
	if err != nil || len(second.Messages) != 2 || second.HasMore || second.Messages[0].Seq <= first.NextAfter {
		t.Fatalf("second=%+v err=%v", second, err)
	}
}

func TestConcurrentClaimsHaveExactlyOneWinner(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pc, _ := f.principal(f.claude)
	px, _ := f.principal(f.codex)
	task := f.obj.Tasks[0]
	var wg sync.WaitGroup
	var mu sync.Mutex
	wins, conflicts := map[string]int{}, 0
	for i := 0; i < 16; i++ {
		p := pc
		if i%2 == 1 {
			p = px
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := f.svc.ClaimTask(ctx, p, task.ID, task.Revision)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				wins[got.Owner]++
			case errors.Is(err, erp.Conflict):
				conflicts++
			default:
				t.Errorf("unexpected error: %v", err)
			}
		}()
	}
	wg.Wait()
	if len(wins) != 1 || conflicts != 15 {
		t.Fatalf("wins=%v conflicts=%d", wins, conflicts)
	}
}

func TestTaskOwnershipRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	pc, _ := f.principal(f.claude)
	px, _ := f.principal(f.codex)
	task := f.obj.Tasks[1]
	claimed, err := f.svc.ClaimTask(ctx, px, task.ID, 1)
	if err != nil || claimed.Revision != 2 || claimed.Status != core.TaskInProgress || claimed.Owner != "codex-developer" {
		t.Fatalf("claim: %v %+v", err, claimed)
	}
	if _, err := f.svc.UpdateTask(ctx, pc, core.UpdateTaskInput{TaskID: task.ID, ExpectedRevision: 2, Status: core.TaskBlocked}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("non-owner update: %v", err)
	}
	if _, err := f.svc.UpdateTask(ctx, px, core.UpdateTaskInput{TaskID: task.ID, ExpectedRevision: 1, Status: core.TaskBlocked}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale revision: %v", err)
	}
	if _, err := f.svc.UpdateTask(ctx, px, core.UpdateTaskInput{TaskID: task.ID, ExpectedRevision: 2, Status: core.TaskAccepted}); !errors.Is(err, erp.Forbidden) {
		t.Fatalf("agent accept: %v", err)
	}
	sub, err := f.svc.UpdateTask(ctx, px, core.UpdateTaskInput{
		TaskID:           task.ID,
		ExpectedRevision: 2,
		Status:           core.TaskSubmitted,
		Summary:          "done, see branch",
	})
	if err != nil || sub.Revision != 3 {
		t.Fatalf("submit: %v %+v", err, sub)
	}
	acc, err := f.svc.SetTaskVerdict(ctx, f.obj.ID, task.ID, 3, true, "verified")
	if err != nil || acc.Status != core.TaskAccepted {
		t.Fatalf("verdict: %v %+v", err, acc)
	}
	if _, err := f.svc.UpdateTask(ctx, px, core.UpdateTaskInput{TaskID: task.ID, ExpectedRevision: 4, Status: core.TaskInProgress}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("accepted is terminal: %v", err)
	}
	// Release returns a task to the pool.
	t0 := f.obj.Tasks[0]
	if _, err := f.svc.ClaimTask(ctx, pc, t0.ID, 1); err != nil {
		t.Fatal(err)
	}
	rel, err := f.svc.UpdateTask(ctx, pc, core.UpdateTaskInput{TaskID: t0.ID, ExpectedRevision: 2, Status: core.TaskOpen})
	if err != nil || rel.Owner != "" || rel.Status != core.TaskOpen {
		t.Fatalf("release: %v %+v", err, rel)
	}
}

func TestForeignObjectiveTaskIsNotFound(t *testing.T) {
	f := newFixture(t)
	p, _ := f.principal(f.claude)
	foreign := f.other.Tasks[0]
	if _, err := f.svc.ClaimTask(context.Background(), p, foreign.ID, 1); !errors.Is(err, erp.NotFound) {
		t.Fatalf("want not found, got %v", err)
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
	if err := f.db.QueryRow(`SELECT COUNT(*) FROM turn_tokens WHERE token_sha256 = ?`, l.Token).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 0 {
		t.Fatal("plaintext token persisted")
	}
	if err := f.svc.FinishTurn(ctx, l.TurnID, core.TurnOutcome{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, l.Token); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("finished turn token must be revoked: %v", err)
	}
	// Expiry is enforced even if a turn is never finished.
	admitted, l2 := f.principal(f.codex)
	f.svc.SetClock(func() time.Time { return time.Now().UTC().Add(core.MaxTurnDuration + time.Minute) })
	if _, err := f.svc.Authenticate(ctx, l2.Token); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("expired token accepted: %v", err)
	}
	if _, err := f.svc.GetObjective(ctx, admitted); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("admitted principal could read after expiry: %v", err)
	}
	message := core.SendMessageInput{To: "claude-reviewer", Body: "late", IdempotencyKey: "late"}
	if _, err := f.svc.SendMessage(ctx, admitted, message); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("admitted principal could write after expiry: %v", err)
	}
}

func TestSingleFlightResumeAndRecovery(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, l := f.principal(f.codex)
	if _, err := f.svc.BeginTurn(ctx, f.codex, core.TriggerHuman, "again", "", agent.Binary{}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("second concurrent turn: %v", err)
	}
	if err := f.svc.RecordNativeSessionID(ctx, l.TurnID, "thread-1"); err != nil {
		t.Fatal(err)
	}
	n, err := f.svc.RecoverInterrupted(ctx)
	if err != nil || n != 1 {
		t.Fatalf("recover: %d %v", n, err)
	}
	if _, err := f.svc.Authenticate(ctx, l.Token); !errors.Is(err, erp.Unauthenticated) {
		t.Fatal("interrupted turn token still valid")
	}
	if err := f.svc.FinishTurn(ctx, l.TurnID, core.TurnOutcome{}); !errors.Is(err, erp.Conflict) {
		t.Fatalf("late result for interrupted turn must be rejected: %v", err)
	}
	// The next turn resumes the same native session without re-injecting context.
	l2, err := f.svc.BeginTurn(ctx, f.codex, core.TriggerHuman, "continue", "NEW BOOTSTRAP", agent.Binary{})
	if err != nil || l2.NewSession || l2.NativeSessionID != "thread-1" || l2.SessionID != l.SessionID || l2.Instructions != "" {
		t.Fatalf("resume lease: %v %+v", err, l2)
	}
	if err := f.svc.RecordNativeSessionID(ctx, l2.TurnID, "thread-2"); !errors.Is(err, erp.Conflict) {
		t.Fatalf("native id must not be silently replaced: %v", err)
	}
}

func TestWakeBudget(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		l, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerWake, "wake", "", agent.Binary{})
		if err != nil {
			t.Fatal(err)
		}
		if err := f.svc.FinishTurn(ctx, l.TurnID, core.TurnOutcome{}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerWake, "wake", "", agent.Binary{}); !errors.Is(err, erp.WakeBudgetExhausted) {
		t.Fatalf("want budget exhausted, got %v", err)
	}
	// Human-triggered turns are not automatic and do not consume the budget.
	if _, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerHuman, "director", "", agent.Binary{}); err != nil {
		t.Fatal(err)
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
	if err := f.svc.FinishTurn(ctx, l.TurnID, core.TurnOutcome{Result: res}); err != nil {
		t.Fatal(err)
	}
	var n int
	var reasoning, cost any
	var kind string
	if err := f.db.QueryRow(`SELECT COUNT(*), MAX(reasoning), MAX(cost_usd_estimate), MAX(cost_kind) FROM usage_records`).Scan(&n, &reasoning, &cost, &kind); err != nil {
		t.Fatal(err)
	}
	if n != 1 || reasoning != nil || cost != nil || kind != "UNKNOWN" {
		t.Fatalf("usage rows=%d reasoning=%v cost=%v kind=%s", n, reasoning, cost, kind)
	}
}

// D-18: a resumed Claude turn that reports session totals is stored as its
// own share. Values replay NT1-01: the stored rows must sum to what the
// requests of both turns used, and the cost of the earlier turn is not counted
// twice.
func TestResumedClaudeSessionTotalsAreStoredPerTurn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	_, first := f.principal(f.claude)
	i := func(v int64) *int64 { return &v }
	c := func(v float64) *float64 { return &v }
	created := agent.Usage{Provider: agent.Claude, Model: "claude-haiku-5-5", NormalizationVersion: 3,
		UncachedInput: i(18), CacheRead: i(438345), CacheWrite: i(46351), Output: i(3760), CostUSDEstimate: c(0.01553545),
		SessionCumulative: true, SessionStart: true, PeakContext: i(56090), Raw: json.RawMessage(`{}`)}
	if err := f.svc.FinishTurn(ctx, first.TurnID, core.TurnOutcome{Result: agent.TurnResult{Usage: []agent.Usage{created}, NativeSessionID: first.NativeSessionID}}); err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerHuman, "complete verification", "", agent.Binary{})
	if err != nil || second.SessionID != first.SessionID {
		t.Fatalf("resume: %v", err)
	}
	resumed := agent.Usage{Provider: agent.Claude, Model: "claude-haiku-5-5", NormalizationVersion: 3,
		UncachedInput: i(26), CacheRead: i(679759), CacheWrite: i(55671), Output: i(6372), CostUSDEstimate: c(0.02112039),
		SessionCumulative: true, PeakContext: i(65410), Raw: json.RawMessage(`{}`),
		Turn: &agent.TurnTokens{UncachedInput: 8, CacheRead: 241414, CacheWrite: 9320, Output: 2612}}
	if err := f.svc.FinishTurn(ctx, second.TurnID, core.TurnOutcome{Result: agent.TurnResult{Usage: []agent.Usage{resumed}, NativeSessionID: second.NativeSessionID}}); err != nil {
		t.Fatal(err)
	}
	var input, read, write, output, peak int64
	var cost float64
	if err := f.db.QueryRow(`SELECT uncached_input, cache_read, cache_write, output, cost_usd_estimate, peak_context FROM usage_records WHERE turn_id = ?`, second.TurnID).
		Scan(&input, &read, &write, &output, &cost, &peak); err != nil {
		t.Fatal(err)
	}
	if input != 8 || read != 241414 || write != 9320 || output != 2612 || math.Abs(cost-(0.02112039-0.01553545)) > 1e-9 {
		t.Fatalf("resumed turn stored %d/%d/%d/%d $%f, want 8/241414/9320/2612 $0.00558494", input, read, write, output, cost)
	}
	// The peak is one request's context, stored as reported and never summed.
	if peak != 65410 {
		t.Fatalf("resumed turn peak context = %d, want 65410", peak)
	}
	turns, err := f.svc.ListTurns(ctx, f.obj.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	peaks := map[string]int64{}
	for _, turn := range turns {
		for _, u := range turn.Usage {
			if u.PeakContext != nil {
				peaks[turn.TurnID] = *u.PeakContext
			}
		}
	}
	if peaks[first.TurnID] != 56090 || peaks[second.TurnID] != 65410 {
		t.Fatalf("listed peak contexts = %v, want 56090 and 65410", peaks)
	}
	var total int64
	if err := f.db.QueryRow(`SELECT SUM(uncached_input + cache_read + cache_write) FROM usage_records`).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 484714+250742 {
		t.Fatalf("stored input across both turns = %d, want the requests' 735,456", total)
	}
}

// A turn the application lost leaves a lower bound read from Claude's own
// transcript. The killed process never saved those tokens in its session, so
// the next turn's totals still hold exactly the completed turns: the retry
// keeps its cost, and the lost tokens are not taken from it.
func TestLostClaudeTurnDoesNotUnsettleTheNextTurn(t *testing.T) {
	ctx := context.Background()
	i := func(v int64) *int64 { return &v }
	c := func(v float64) *float64 { return &v }
	for name, tc := range map[string]struct {
		total    agent.Usage // the session total the retry reports
		coverage string
		cost     any
	}{
		"totals without the lost turn": {total: agent.Usage{UncachedInput: i(30), CacheRead: i(300), CacheWrite: i(60), Output: i(90), CostUSDEstimate: c(0.03)}, coverage: "COMPLETE", cost: 0.02},
		"totals with the lost turn":    {total: agent.Usage{UncachedInput: i(35), CacheRead: i(350), CacheWrite: i(65), Output: i(95), CostUSDEstimate: c(0.04)}, coverage: "PARTIAL", cost: nil},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			report := func(u agent.Usage) agent.Usage {
				u.Provider, u.Model, u.NormalizationVersion = agent.Claude, "claude-haiku-5-5", agent.NormalizationVersion
				return u
			}
			_, first := f.principal(f.claude)
			done := report(agent.Usage{UncachedInput: i(10), CacheRead: i(100), CacheWrite: i(20), Output: i(30), CostUSDEstimate: c(0.01), SessionCumulative: true, SessionStart: true})
			if err := f.svc.FinishTurn(ctx, first.TurnID, core.TurnOutcome{Result: agent.TurnResult{Usage: []agent.Usage{done}, NativeSessionID: first.NativeSessionID}}); err != nil {
				t.Fatal(err)
			}
			lost, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerHuman, "lost", "", agent.Binary{})
			if err != nil {
				t.Fatal(err)
			}
			if n, err := f.svc.RecoverInterrupted(ctx); err != nil || n != 1 {
				t.Fatalf("recovered %d turns: %v", n, err)
			}
			bound := report(agent.Usage{UncachedInput: i(5), CacheRead: i(50), CacheWrite: i(5), Output: i(5), Partial: true})
			if err := f.svc.RecordLostTurnUsage(ctx, lost.TurnID, []agent.Usage{bound}); err != nil {
				t.Fatal(err)
			}
			retry, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerHuman, "retry", "", agent.Binary{})
			if err != nil {
				t.Fatal(err)
			}
			total := report(tc.total)
			total.SessionCumulative = true
			total.Turn = &agent.TurnTokens{UncachedInput: 20, CacheRead: 200, CacheWrite: 40, Output: 60}
			if err := f.svc.FinishTurn(ctx, retry.TurnID, core.TurnOutcome{Result: agent.TurnResult{Usage: []agent.Usage{total}, NativeSessionID: retry.NativeSessionID}}); err != nil {
				t.Fatal(err)
			}
			var input, output int64
			var coverage string
			var cost any
			if err := f.db.QueryRow(`SELECT uncached_input, output, coverage, ROUND(cost_usd_estimate, 6) FROM usage_records WHERE turn_id = ?`, retry.TurnID).Scan(&input, &output, &coverage, &cost); err != nil {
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
	if _, err := f.svc.SendMessage(ctx, pc, core.SendMessageInput{To: "codex-developer", Body: "one", IdempotencyKey: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.SendMessage(ctx, pc, core.SendMessageInput{To: "codex-developer", Body: "two", IdempotencyKey: "2"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ReadMessages(ctx, px, core.AfterUnread, 1); err != nil {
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
	svc := core.New(storage.NewCoordination(db), logr.Discard())
	if n, err := svc.RecoverInterrupted(ctx); err != nil || n != 2 {
		t.Fatalf("expected both running turns interrupted, got %d", n)
	}
	l, err := svc.BeginTurn(ctx, f.codex, core.TriggerHuman, "resume", "", agent.Binary{})
	if err != nil || l.SessionID != lx.SessionID {
		t.Fatalf("resume after reopen: %v", err)
	}
	p, err := svc.Authenticate(ctx, l.Token)
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.ReadMessages(ctx, p, core.AfterUnread, 10)
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Body != "two" {
		t.Fatalf("after reopen: %v %+v", err, page)
	}
	c, err := svc.SendMessage(ctx, p, core.SendMessageInput{To: "claude-reviewer", Body: "three", IdempotencyKey: "3"})
	if err != nil {
		t.Fatal(err)
	}
	if c.Seq <= page.Messages[0].Seq {
		t.Fatalf("sequence went backwards: %d <= %d", c.Seq, page.Messages[0].Seq)
	}
}

// A principal authenticated at HTTP admission must not be able to write once
// its turn has ended (finished, cancelled or interrupted by restart).
func TestMutationsRevalidateTheLiveTurn(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	p, l := f.principal(f.codex)
	task := f.obj.Tasks[0]
	if err := f.svc.FinishTurn(ctx, l.TurnID, core.TurnOutcome{Result: agent.TurnResult{Interrupted: true}}); err != nil {
		t.Fatal(err)
	}
	checks := map[string]error{}
	_, checks["send"] = f.svc.SendMessage(ctx, p, core.SendMessageInput{To: "claude-reviewer", Body: "late", IdempotencyKey: "late"})
	_, checks["read"] = f.svc.ReadMessages(ctx, p, core.AfterUnread, 10)
	_, checks["objective"] = f.svc.GetObjective(ctx, p)
	_, checks["claim"] = f.svc.ClaimTask(ctx, p, task.ID, task.Revision)
	_, checks["update"] = f.svc.UpdateTask(ctx, p, core.UpdateTaskInput{TaskID: task.ID, ExpectedRevision: 1, Status: core.TaskBlocked})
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
