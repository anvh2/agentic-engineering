package chat

import (
	"context"
	"testing"

	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"

	model "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
)

func counted(value int64, got *int64) bool { return got != nil && *got == value }

func TestReplyUsageKeepsWhatTheHarnessReportedAndNothingElse(t *testing.T) {
	cacheRead := 900
	t.Run("ACP prompt usage and the session cost", func(t *testing.T) {
		usage := replyUsage(runResult{harness: "Claude", Result: chatapi.Result{
			SessionReused: true,
			ACPUsage:      &acpclient.Usage{InputTokens: 1200, OutputTokens: 80, TotalTokens: 1280, CachedReadTokens: &cacheRead},
			ACPContext:    &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 0.0123, Currency: "USD"}},
		}})
		if usage == nil || usage.Provider != "Claude" || usage.Source != model.SourceACP || !usage.SessionReused ||
			!counted(1200, usage.Input) || !counted(80, usage.Output) || !counted(900, usage.CacheRead) ||
			usage.CacheWrite != nil || usage.SessionCost == nil || *usage.SessionCost != 0.0123 {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("a count the harness did not send is not zero", func(t *testing.T) {
		usage := replyUsage(runResult{harness: "Codex", Result: chatapi.Result{ACPUsage: &acpclient.Usage{InputTokens: 50, OutputTokens: 5, TotalTokens: 55}}})
		if usage == nil || usage.CacheRead != nil || usage.CacheWrite != nil || usage.SessionCost != nil {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("an empty report, a foreign currency and no report record nothing", func(t *testing.T) {
		for name, result := range map[string]runResult{
			"all zero":   {harness: "Claude", Result: chatapi.Result{ACPUsage: &acpclient.Usage{}}},
			"euro only":  {harness: "Claude", Result: chatapi.Result{ACPContext: &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 1, Currency: "EUR"}}}},
			"no report":  {harness: "Claude"},
			"no harness": {Result: chatapi.Result{ACPUsage: &acpclient.Usage{InputTokens: 1, TotalTokens: 1}}},
		} {
			if usage := replyUsage(result); usage != nil {
				t.Fatalf("%s: stored %+v, want no record", name, usage)
			}
		}
	})
}

// The reply, stopped or failed, carries the usage the harness reported, and the
// Director's own message carries none.
func TestRecordedReplyCarriesItsUsage(t *testing.T) {
	history := &memoryHistory{}
	s := New(Config{Timeout: 1}, logr.Discard(), nil, knowledge.BuildKnowledgeContext)
	s.UseHistory(history)
	s.recorded(context.Background(), model.Key{Harness: "Codex"}, "Codex", "hello", chatapi.Events{}, func(chatapi.Events, model.Conversation) runResult {
		return runResult{harness: "Codex", Result: chatapi.Result{Output: "hi", Error: "prompt cancelled or timed out",
			ACPUsage: &acpclient.Usage{InputTokens: 10, OutputTokens: 2, TotalTokens: 12}}}
	})
	if len(history.messages) != 2 || history.messages[0].Usage != nil || history.messages[1].Usage == nil ||
		!counted(10, history.messages[1].Usage.Input) {
		t.Fatalf("messages = %+v", history.messages)
	}
}
