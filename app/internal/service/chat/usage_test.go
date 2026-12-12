package chat

import (
	"context"
	"testing"

	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	model "github.com/anvh2/agentic-engineering/app/internal/models/chat"
)

func counted(value int64, got *int64) bool { return got != nil && *got == value }

func TestReplyUsageKeepsWhatTheHarnessReportedAndNothingElse(t *testing.T) {
	cacheRead := 900
	t.Run("ACP prompt usage and the session cost", func(t *testing.T) {
		usage := replyUsage(Result{
			harness:       "Claude",
			SessionReused: true,
			ACPUsage:      &acpclient.Usage{InputTokens: 1200, OutputTokens: 80, TotalTokens: 1280, CachedReadTokens: &cacheRead},
			ACPContext:    &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 0.0123, Currency: "USD"}},
		})
		if usage == nil || usage.Provider != "Claude" || usage.Source != model.SourceACP || !usage.SessionReused ||
			!counted(1200, usage.Input) || !counted(80, usage.Output) || !counted(900, usage.CacheRead) ||
			usage.CacheWrite != nil || usage.SessionCost == nil || *usage.SessionCost != 0.0123 {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("a count the harness did not send is not zero", func(t *testing.T) {
		usage := replyUsage(Result{harness: "Codex", ACPUsage: &acpclient.Usage{InputTokens: 50, OutputTokens: 5, TotalTokens: 55}})
		if usage == nil || usage.CacheRead != nil || usage.CacheWrite != nil || usage.SessionCost != nil {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("an empty report, a foreign currency and no report record nothing", func(t *testing.T) {
		for name, result := range map[string]Result{
			"all zero":     {harness: "Claude", ACPUsage: &acpclient.Usage{}},
			"euro only":    {harness: "Claude", ACPContext: &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 1, Currency: "EUR"}}},
			"no report":    {harness: "Claude"},
			"no harness":   {ACPUsage: &acpclient.Usage{InputTokens: 1, TotalTokens: 1}},
			"legacy zeros": {harness: "Codex", Usage: &TokenUsage{}},
		} {
			if usage := replyUsage(result); usage != nil {
				t.Fatalf("%s: stored %+v, want no record", name, usage)
			}
		}
	})
	t.Run("the legacy native process", func(t *testing.T) {
		usage := replyUsage(Result{harness: "Claude", Usage: &TokenUsage{InputTokens: 7, OutputTokens: 3, CacheReadTokens: 2}})
		if usage == nil || usage.Source != model.SourceNativeCLI || !counted(7, usage.Input) || !counted(3, usage.Output) || usage.SessionCost != nil {
			t.Fatalf("usage = %+v", usage)
		}
	})
}

// The reply, stopped or failed, carries the usage the harness reported, and the
// Director's own message carries none.
func TestRecordedReplyCarriesItsUsage(t *testing.T) {
	history := &memoryHistory{}
	s := New(Config{Timeout: 1}, logr.Discard(), nil)
	s.UseHistory(history)
	s.recorded(context.Background(), model.Key{Harness: "Codex"}, "Codex", "hello", Events{}, func(Events, model.Conversation) Result {
		return Result{Output: "hi", Error: "prompt cancelled or timed out", harness: "Codex",
			ACPUsage: &acpclient.Usage{InputTokens: 10, OutputTokens: 2, TotalTokens: 12}}
	})
	if len(history.messages) != 2 || history.messages[0].Usage != nil || history.messages[1].Usage == nil ||
		!counted(10, history.messages[1].Usage.Input) {
		t.Fatalf("messages = %+v", history.messages)
	}
}
