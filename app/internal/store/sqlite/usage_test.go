package sqlite

import (
	"context"
	"errors"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func usageOf(turn int64, harness models.Harness, cost *int64) models.Usage {
	kind := models.UsageCostKindEstimated
	if cost == nil {
		kind = models.UsageCostKindUnknown
	}
	return models.Usage{TurnID: &turn, Harness: harness, Model: "m", CostMicroUSD: cost, CostKind: kind, Coverage: models.UsageCoverageComplete, NormalizationVersion: 1}
}

func TestSaveUsageKeepsTheFirstReportOfATurn(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	first, second := int64(100), int64(900)
	if err := db.SaveUsage(ctx, usageOf(live.Turn, models.HarnessCodex, &first)); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveUsage(ctx, usageOf(live.Turn, models.HarnessCodex, &second)); err != nil {
		t.Fatal(err)
	}
	var stored []models.Usage
	if err := models.NewUsageQuerySet(ctx, db.orm).All(&stored); err != nil || len(stored) != 1 || *stored[0].CostMicroUSD != 100 {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
}

func TestExecutionSpendCountsKnownAndUnknownCostsAndTurnsWithoutUsage(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	cost := int64(2500)
	if err := db.SaveUsage(ctx, usageOf(live.Turn, models.HarnessCodex, &cost)); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveUsage(ctx, usageOf(live.Turn, models.HarnessClaude, nil)); err != nil {
		t.Fatal(err)
	}
	totals, err := db.ExecutionSpend(ctx, live.Execution)
	if err != nil {
		t.Fatal(err)
	}
	if totals.CostMicroUSD != 2500 || totals.ReportedRecords != 1 || totals.UnreportedRecords != 1 || totals.TurnsCounted != 1 || totals.TurnsWithoutUsage != 0 {
		t.Fatalf("running totals = %+v", totals)
	}
	if err := db.FinishTurn(ctx, models.ExecutionTurn{ID: live.Turn, Status: models.TurnStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `UPDATE usage SET coverage = 'PARTIAL' WHERE harness = 'CLAUDE'`); err != nil {
		t.Fatal(err)
	}
	totals, err = db.ExecutionSpend(ctx, live.Execution)
	if err != nil || totals.TurnsWithoutUsage != 1 {
		t.Fatalf("a partial turn must count as without full usage: %+v, %v", totals, err)
	}
	if empty, err := db.ExecutionSpend(ctx, 999); err != nil || empty.CostMicroUSD != 0 || empty.TurnsCounted != 0 {
		t.Fatalf("another execution = %+v, %v", empty, err)
	}
}

func TestSessionUsageReturnsOnlyEarlierTurnsOfTheSameSessionAndHarness(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	live := startTurn(t, db)
	cost := int64(10)
	cumulative := int64(400)
	earlier := usageOf(live.Turn, models.HarnessCodex, &cost)
	earlier.Metadata.Cumulative = &models.UsageCounters{CostMicroUSD: &cumulative}
	if err := db.SaveUsage(ctx, earlier); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishTurn(ctx, models.ExecutionTurn{ID: live.Turn, Status: models.TurnStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	next, err := db.StartTurn(ctx, models.ExecutionTurn{SessionID: live.Session, AttemptID: live.Attempt, Trigger: models.TurnTriggerWake})
	if err != nil {
		t.Fatal(err)
	}
	prior, err := db.SessionUsage(ctx, next, models.HarnessCodex, "m")
	if err != nil || len(prior) != 1 || *prior[0].Metadata.Cumulative.CostMicroUSD != 400 {
		t.Fatalf("prior = %+v, %v", prior, err)
	}
	if none, err := db.SessionUsage(ctx, next, models.HarnessClaude, "m"); err != nil || len(none) != 0 {
		t.Fatalf("another harness = %+v, %v", none, err)
	}
	if none, err := db.SessionUsage(ctx, live.Turn, models.HarnessCodex, "m"); err != nil || len(none) != 0 {
		t.Fatalf("the first turn has no earlier turns: %+v, %v", none, err)
	}
}

func TestSessionUsageFollowsANativeSessionIntoALaterExecution(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	first := startTurn(t, db)
	if err := db.SetNativeSession(ctx, first.Turn, "native-1"); err != nil {
		t.Fatal(err)
	}
	cost := int64(10)
	if err := db.SaveUsage(ctx, usageOf(first.Turn, models.HarnessCodex, &cost)); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishTurn(ctx, models.ExecutionTurn{ID: first.Turn, Status: models.TurnStatusSucceeded}); err != nil {
		t.Fatal(err)
	}
	if err := db.CloseSessions(ctx, first.Execution); err != nil {
		t.Fatal(err)
	}
	for native, want := range map[string]int{"native-1": 1, "native-2": 0, "": 0} {
		session, err := db.CreateSession(ctx, models.ExecutionSession{ParticipantID: first.Participant, NativeSessionID: native, Workdir: "/work"})
		if err != nil {
			t.Fatal(err)
		}
		if latest, err := db.LatestSession(ctx, first.Participant); err != nil || latest.ID != session {
			t.Fatalf("latest session = %d %v, want %d", latest.ID, err, session)
		}
		turn, err := db.StartTurn(ctx, models.ExecutionTurn{SessionID: session, AttemptID: first.Attempt, Trigger: models.TurnTriggerStart})
		if err != nil {
			t.Fatal(err)
		}
		if prior, err := db.SessionUsage(ctx, turn, models.HarnessCodex, "m"); err != nil || len(prior) != want {
			t.Fatalf("session %q: prior = %+v, %v, want %d", native, prior, err, want)
		}
		if err := db.FinishTurn(ctx, models.ExecutionTurn{ID: turn, Status: models.TurnStatusSucceeded}); err != nil {
			t.Fatal(err)
		}
		if err := db.CloseSessions(ctx, first.Execution); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLastSessionCostIsTheSameNativeSessionsLatestTotal(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	conversation, err := db.EnsureConversation(ctx, models.Conversation{Type: models.ConversationTypeHarness, RefID: "CLAUDE"})
	if err != nil {
		t.Fatal(err)
	}
	reply := func(session string, total int64) api.ChatEntry {
		usage := &models.Usage{Harness: models.HarnessClaude, CostKind: models.UsageCostKindUnknown,
			Coverage: models.UsageCoverageComplete, NormalizationVersion: 1}
		usage.Metadata.SessionID = session
		usage.Metadata.Cumulative = &models.UsageCounters{CostMicroUSD: &total}
		return api.ChatEntry{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "Claude", Content: session}, Usage: usage}
	}
	if err := db.AppendChatMessages(ctx, conversation.ID, []api.ChatEntry{reply("s1", 100), reply("s2", 7), reply("s1", 250)}); err != nil {
		t.Fatal(err)
	}
	if got, err := db.LastSessionCost(ctx, conversation.ID, "s1"); err != nil || got != 250 {
		t.Fatalf("s1 = %d, %v", got, err)
	}
	if got, err := db.LastSessionCost(ctx, conversation.ID, "s2"); err != nil || got != 7 {
		t.Fatalf("s2 = %d, %v", got, err)
	}
	if _, err := db.LastSessionCost(ctx, conversation.ID, "s3"); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an unseen session = %v", err)
	}
}
