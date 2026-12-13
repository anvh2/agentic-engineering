package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	model "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

type memoryHistory struct {
	messages []chatapi.Message
	reads    int
	session  json.RawMessage
	// failAfter rejects appends once this many messages are stored.
	failAfter int
}

func (m *memoryHistory) ChatConversation(context.Context, chatapi.Key) (chatapi.Conversation, error) {
	m.reads++
	return chatapi.Conversation{Messages: m.messages}, nil
}

func (m *memoryHistory) ChatRecollection(ctx context.Context, key chatapi.Key, _ int) (chatapi.Conversation, error) {
	return m.ChatConversation(ctx, key)
}

func (m *memoryHistory) AppendChatMessages(ctx context.Context, _ chatapi.Key, messages ...chatapi.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.failAfter > 0 && len(m.messages) >= m.failAfter-1 {
		return errors.New("disk full")
	}
	m.messages = append(m.messages, messages...)
	return nil
}

func (m *memoryHistory) ChatUsage(context.Context) (chatapi.UsageSummary, error) {
	return chatapi.UsageSummary{}, nil
}

func (m *memoryHistory) SaveChatSession(_ context.Context, _ chatapi.Key, session json.RawMessage) error {
	m.session = session
	return nil
}

func (m *memoryHistory) SaveChatRepository(context.Context, chatapi.Key, string) error { return nil }

func TestRecordedStoresBothSidesOfAPrompt(t *testing.T) {
	key := chatapi.Key{Harness: "CLAUDE"}
	service := func(history History) *Service {
		s := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext)
		if history != nil {
			s.UseHistory(history)
		}
		return s
	}

	t.Run("prompt is stored before the run and the reply after a stop", func(t *testing.T) {
		history := &memoryHistory{}
		ctx, cancel := context.WithCancel(context.Background())
		var forwarded int
		events := chatapi.Events{Chat: func(string, string, string) { forwarded++ }}
		result := service(history).recorded(ctx, key, "CLAUDE", "hello", events, func(events chatapi.Events, earlier chatapi.Conversation) runResult {
			if len(earlier.Messages) != 0 {
				t.Fatalf("nothing came before this prompt: %+v", earlier)
			}
			if len(history.messages) != 1 || history.messages[0].Role != model.Director || history.messages[0].Body != "hello" {
				t.Fatalf("not stored before the run: %+v", history.messages)
			}
			events.Chat("CLAUDE", "tool", `{"id":"t1","label":"git diff","status":"running","output":""}`)
			events.Chat("CLAUDE", "text", "par")
			events.Chat("CLAUDE", "text", "tial")
			events.Chat("CLAUDE", "tool", `{"id":"t1","label":"","status":"completed","output":"ok"}`)
			events.Chat("CLAUDE", "activity", "Thinking…")
			cancel() // The Director stops the run.
			return runResult{
				Result: chatapi.Result{Output: "partial", Error: "prompt cancelled or timed out", SessionID: "s-1"},
			}
		})
		if len(history.messages) != 2 || forwarded != 5 || result.Error != "prompt cancelled or timed out" {
			t.Fatalf("messages=%+v forwarded=%d result=%+v", history.messages, forwarded, result)
		}
		reply := history.messages[1]
		want := []model.Block{
			{
				Kind:   "tool",
				ID:     "t1",
				Label:  "git diff",
				Status: "completed",
				Output: "ok",
			},
			{Kind: "text", Text: "partial"},
		}
		if reply.Role != model.Agent || reply.Body != "partial" || reply.Error == "" || len(reply.Blocks) != 2 ||
			reply.Blocks[0] != want[0] || reply.Blocks[1] != want[1] {
			t.Fatalf("reply = %+v", reply)
		}
		if string(history.session) != `{"sessionId":"s-1","commands":null}` {
			t.Fatalf("session = %s", history.session)
		}
	})

	t.Run("nothing is sent when the prompt cannot be stored", func(t *testing.T) {
		for _, history := range []History{nil, &memoryHistory{failAfter: 1}} {
			result := service(history).recorded(context.Background(), key, "CLAUDE", "hello", chatapi.Events{}, func(chatapi.Events, chatapi.Conversation) runResult {
				t.Fatal("must not run an unrecorded prompt")
				return runResult{Result: chatapi.Result{}}
			})
			if result.Error == "" {
				t.Fatal("expected an error")
			}
		}
	})

	t.Run("a lost reply is reported", func(t *testing.T) {
		history := &memoryHistory{failAfter: 2}
		result := service(history).recorded(context.Background(), key, "CLAUDE", "hello", chatapi.Events{}, func(chatapi.Events, chatapi.Conversation) runResult {
			return runResult{Result: chatapi.Result{Output: "answer"}}
		})
		if result.Output != "answer" || result.Error != "the reply could not be saved" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("notes validate their conversation", func(t *testing.T) {
		history := &memoryHistory{}
		s := service(history)
		if err := s.Note(context.Background(), chatapi.Key{AgentID: "a", Harness: "CLAUDE"}, "/help", "x"); !errors.Is(err, erp.InvalidArgument) {
			t.Fatalf("two participants: %v", err)
		}
		if err := s.Note(context.Background(), key, "/help", "commands"); err != nil {
			t.Fatal(err)
		}
		if len(history.messages) != 2 || history.messages[1].Role != model.System {
			t.Fatalf("messages = %+v", history.messages)
		}
	})
}

func TestStreamedTranscriptDoesNotCopyEveryPrefix(t *testing.T) {
	const chunks = 2048
	part := strings.Repeat("a", 64)
	allocs := testing.AllocsPerRun(1, func() {
		var stream transcript
		for range chunks {
			stream.add("text", part)
		}
		if len(stream.blocks) != 1 || len(stream.blocks[0].Text) != chunks*len(part) {
			t.Fatal("streamed text was lost")
		}
	})
	// Occasional growth is expected. Allocating per delta makes the total
	// number of copied bytes quadratic in the number of deltas.
	if allocs >= chunks/4 {
		t.Fatalf("assembling %d deltas took %.0f allocations", chunks, allocs)
	}
}

func BenchmarkTranscriptTextDeltas(b *testing.B) {
	part := strings.Repeat("a", 64)
	const chunks = 2048
	b.ReportAllocs()
	b.SetBytes(int64(chunks * len(part)))
	for b.Loop() {
		var stream transcript
		for range chunks {
			stream.add("text", part)
		}
		if len(stream.blocks[0].Text) != chunks*len(part) {
			b.Fatal("streamed text was lost")
		}
	}
}

func TestConversationHistoryReadOnlyForAgentRecap(t *testing.T) {
	for _, tc := range []struct {
		key   chatapi.Key
		reads int
	}{
		{chatapi.Key{Harness: "CODEX"}, 0},
		{chatapi.Key{AgentID: "engineer"}, 1},
	} {
		history := &memoryHistory{messages: []chatapi.Message{{Role: model.Director, Body: "earlier"}}}
		service := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext)
		service.UseHistory(history)
		result := service.recorded(context.Background(), tc.key, "CODEX", "continue", chatapi.Events{}, func(_ chatapi.Events, earlier chatapi.Conversation) runResult {
			if len(earlier.Messages) != tc.reads {
				t.Errorf("key %+v got %d prior messages", tc.key, len(earlier.Messages))
			}
			return runResult{Result: chatapi.Result{Output: "done"}}
		})
		if result.Error != "" || history.reads != tc.reads || len(history.messages) != 3 {
			t.Fatalf("key %+v: %d history reads, %d saved messages, error %q", tc.key, history.reads, len(history.messages), result.Error)
		}
	}
}

func counted(value int64, got *int64) bool { return got != nil && *got == value }

func TestReplyUsageKeepsWhatTheHarnessReportedAndNothingElse(t *testing.T) {
	cacheRead := 900
	t.Run("ACP prompt usage and the session cost", func(t *testing.T) {
		usage := replyUsage(runResult{
			harness: "CLAUDE",
			Result: chatapi.Result{
				SessionReused: true,
				ACPUsage: &acpclient.Usage{
					InputTokens:      1200,
					OutputTokens:     80,
					TotalTokens:      1280,
					CachedReadTokens: &cacheRead,
				},
				ACPContext: &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 0.0123, Currency: "USD"}},
			},
		})
		if usage == nil || usage.Provider != "CLAUDE" || !usage.SessionReused ||
			!counted(1200, usage.Input) || !counted(80, usage.Output) || !counted(900, usage.CacheRead) ||
			usage.CacheWrite != nil || usage.SessionCost == nil || *usage.SessionCost != 0.0123 {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("a count the harness did not send is not zero", func(t *testing.T) {
		usage := replyUsage(runResult{
			harness: "CODEX",
			Result:  chatapi.Result{ACPUsage: &acpclient.Usage{InputTokens: 50, OutputTokens: 5, TotalTokens: 55}},
		})
		if usage == nil || usage.CacheRead != nil || usage.CacheWrite != nil || usage.SessionCost != nil {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("an empty report, a foreign currency and no report record nothing", func(t *testing.T) {
		for name, result := range map[string]runResult{
			"all zero": {harness: "CLAUDE", Result: chatapi.Result{ACPUsage: &acpclient.Usage{}}},
			"euro only": {
				harness: "CLAUDE",
				Result:  chatapi.Result{ACPContext: &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 1, Currency: "EUR"}}},
			},
			"no report":  {harness: "CLAUDE"},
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
	s.recorded(context.Background(), chatapi.Key{Harness: "CODEX"}, "CODEX", "hello", chatapi.Events{}, func(chatapi.Events, chatapi.Conversation) runResult {
		return runResult{
			harness: "CODEX",
			Result: chatapi.Result{
				Output:   "hi",
				Error:    "prompt cancelled or timed out",
				ACPUsage: &acpclient.Usage{InputTokens: 10, OutputTokens: 2, TotalTokens: 12},
			},
		}
	})
	if len(history.messages) != 2 || history.messages[0].Usage != nil || history.messages[1].Usage == nil ||
		!counted(10, history.messages[1].Usage.Input) {
		t.Fatalf("messages = %+v", history.messages)
	}
}
