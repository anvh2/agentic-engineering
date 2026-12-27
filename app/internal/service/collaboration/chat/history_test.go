package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	acp "github.com/coder/acp-go-sdk"
	"github.com/go-logr/logr"
)

type memoryHistory struct {
	messages  []models.Message
	usage     []*models.Usage
	reads     int
	metadata  models.ConversationMetadata
	created   models.Conversation
	failAfter int
}

func (m *memoryHistory) Conversation(context.Context, models.ConversationType, string, *int64) (models.Conversation, error) {
	return models.Conversation{ID: 1, Metadata: m.metadata}, nil
}

func (m *memoryHistory) EnsureConversation(context.Context, models.Conversation) (models.Conversation, error) {
	return models.Conversation{ID: 1, Metadata: m.metadata}, nil
}

func (m *memoryHistory) ConversationByID(context.Context, int64) (models.Conversation, error) {
	found := m.created
	found.ID, found.Metadata = 1, m.metadata
	return found, nil
}

func (m *memoryHistory) CreateConversation(_ context.Context, conversation models.Conversation) (models.Conversation, error) {
	m.created = conversation
	return m.ConversationByID(context.Background(), 1)
}

func (m *memoryHistory) AgentConversations(context.Context, int64, *int64) ([]api.ConversationRow, error) {
	return nil, nil
}

func (m *memoryHistory) SaveConversationMetadata(_ context.Context, _ int64, metadata models.ConversationMetadata) error {
	m.metadata = metadata
	return nil
}

func (m *memoryHistory) ArchiveConversation(ctx context.Context, id int64, metadata models.ConversationMetadata) error {
	return m.SaveConversationMetadata(ctx, id, metadata)
}

func (m *memoryHistory) DeleteAgentConversation(context.Context, int64) error {
	m.messages = nil
	m.usage = nil
	return nil
}

func (m *memoryHistory) ChatMessages(context.Context, int64, int) ([]models.Message, error) {
	m.reads++
	return m.messages, nil
}

func (m *memoryHistory) AppendChatMessages(ctx context.Context, _ int64, entries []api.ChatEntry) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.failAfter > 0 && len(m.messages) >= m.failAfter-1 {
		return errors.New("disk full")
	}
	for _, entry := range entries {
		m.messages = append(m.messages, entry.Message)
		m.usage = append(m.usage, entry.Usage)
	}
	return nil
}

func (m *memoryHistory) ChatUsage(context.Context) ([]api.ChatUsageRow, int64, error) {
	return nil, 0, nil
}

func (m *memoryHistory) ConversationUsage(context.Context, int64) ([]models.Usage, error) {
	var rows []models.Usage
	for i, usage := range m.usage {
		if usage != nil {
			row := *usage
			id := m.messages[i].ID
			row.MessageID = &id
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func (m *memoryHistory) ChatTraceRows(context.Context, *int64, int) ([]api.ChatTraceRow, error) {
	return nil, nil
}

func (m *memoryHistory) LastSessionCost(_ context.Context, _ int64, sessionID string) (int64, error) {
	for i := len(m.usage) - 1; i >= 0; i-- {
		if u := m.usage[i]; u != nil && u.Metadata.SessionID == sessionID && u.Metadata.Cumulative != nil && u.Metadata.Cumulative.CostMicroUSD != nil {
			return *u.Metadata.Cumulative.CostMicroUSD, nil
		}
	}
	return 0, store.ErrMissing
}

// The run callback gets the turn's context, so Stop and Close end the work of
// a conversation and free its slot; the other conversation keeps running.
func TestStopAndCloseReachTheRunningTurnOfAConversation(t *testing.T) {
	s := New(Config{Timeout: time.Minute}, logr.Discard(), &scriptedACP{}, knowledge.BuildKnowledgeContext).(*service)
	s.UseHistory(&memoryHistory{})
	started := make(chan struct{}, 2)
	causes := make(chan error, 2)
	turn := func(key api.ChatKey) {
		s.recorded(t.Context(), key, "CLAUDE", "hello", models.MessageMetadata{}, api.ChatEvents{}, s.beginRun, func(ctx context.Context, _ api.ChatEvents, _ api.ChatConversation) runResult {
			started <- struct{}{}
			<-ctx.Done()
			causes <- context.Cause(ctx)
			return runResult{}
		})
	}
	stopped := make(chan struct{})
	go func() { turn(api.ChatKey{Harness: "CLAUDE"}); close(stopped) }()
	// The fake history is not safe for concurrent writes: start one at a time.
	<-started
	closed := make(chan struct{})
	go func() { turn(api.ChatKey{Harness: "CODEX"}); close(closed) }()
	<-started
	s.StopPrompt("CLAUDE")
	if cause := <-causes; !errors.Is(cause, errStopped) {
		t.Fatalf("stop cause = %v", cause)
	}
	<-stopped
	if got := len(s.active); got != 1 {
		t.Fatalf("running turns after one stop = %d, want 1", got)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if cause := <-causes; !errors.Is(cause, errClosing) {
		t.Fatalf("close cause = %v", cause)
	}
	<-closed
}

func TestRecordedStoresBothSidesOfAPrompt(t *testing.T) {
	key := api.ChatKey{Harness: "CLAUDE"}
	service := func(history Store) *service {
		s := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
		if history != nil {
			s.UseHistory(history)
		}
		return s
	}

	t.Run("prompt is stored before the run and the reply after a stop", func(t *testing.T) {
		history := &memoryHistory{}
		ctx, cancel := context.WithCancel(context.Background())
		var forwarded int
		events := api.ChatEvents{Chat: func(string, string, string) { forwarded++ }}
		result := service(history).recorded(ctx, key, "CLAUDE", "hello", models.MessageMetadata{}, events, nil, func(_ context.Context, events api.ChatEvents, earlier api.ChatConversation) runResult {
			if len(earlier.Messages) != 0 {
				t.Fatalf("nothing came before this prompt: %+v", earlier)
			}
			if len(history.messages) != 1 || history.messages[0].SenderType != models.SenderTypeHuman || history.messages[0].Content != "hello" {
				t.Fatalf("not stored before the run: %+v", history.messages)
			}
			events.Chat("CLAUDE", "tool", `{"id":"t1","label":"git diff","status":"running","output":""}`)
			events.Chat("CLAUDE", "text", "par")
			events.Chat("CLAUDE", "text", "tial")
			events.Chat("CLAUDE", "tool", `{"id":"t1","label":"","status":"completed","output":"ok"}`)
			events.Chat("CLAUDE", "activity", "Thinking…")
			cancel()
			return runResult{
				ChatResult: api.ChatResult{Output: "partial", Error: "prompt cancelled or timed out", SessionID: "s-1"},
			}
		})
		if len(history.messages) != 2 || forwarded != 5 || result.Error != "prompt cancelled or timed out" {
			t.Fatalf("messages=%+v forwarded=%d result=%+v", history.messages, forwarded, result)
		}
		reply := history.messages[1]
		want := []models.MessageBlock{
			{
				Kind:   models.MessageBlockKindTool,
				ID:     "t1",
				Label:  "git diff",
				Status: models.MessageBlockStatusCompleted,
				Output: "ok",
			},
			{Kind: models.MessageBlockKindText, Text: "partial"},
		}
		blocks := reply.Metadata.Blocks
		if reply.SenderType != models.SenderTypeAgent || reply.Content != "partial" || reply.Metadata.Error == "" || len(blocks) != 2 ||
			blocks[0] != want[0] || blocks[1] != want[1] {
			t.Fatalf("reply = %+v", reply)
		}
		if latest := history.metadata.LatestSession; latest == nil || latest.SessionID != "s-1" {
			t.Fatalf("session = %+v", latest)
		}
	})

	t.Run("nothing is sent when the prompt cannot be stored", func(t *testing.T) {
		for _, history := range []Store{nil, &memoryHistory{failAfter: 1}} {
			result := service(history).recorded(context.Background(), key, "CLAUDE", "hello", models.MessageMetadata{}, api.ChatEvents{}, nil, func(context.Context, api.ChatEvents, api.ChatConversation) runResult {
				t.Fatal("must not run an unrecorded prompt")
				return runResult{ChatResult: api.ChatResult{}}
			})
			if result.Error == "" {
				t.Fatal("expected an error")
			}
		}
	})

	t.Run("a lost reply is reported", func(t *testing.T) {
		history := &memoryHistory{failAfter: 2}
		result := service(history).recorded(context.Background(), key, "CLAUDE", "hello", models.MessageMetadata{}, api.ChatEvents{}, nil, func(context.Context, api.ChatEvents, api.ChatConversation) runResult {
			return runResult{ChatResult: api.ChatResult{Output: "answer"}}
		})
		if result.Output != "answer" || result.Error != "the reply could not be saved" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("notes validate their conversation", func(t *testing.T) {
		history := &memoryHistory{}
		s := service(history)
		if err := s.Note(context.Background(), api.ChatKey{AgentID: 1, Harness: "CLAUDE"}, "/help", "x"); !errors.Is(err, erp.InvalidArgument) {
			t.Fatalf("two participants: %v", err)
		}
		if err := s.Note(context.Background(), key, "/help", "commands"); err != nil {
			t.Fatal(err)
		}
		if len(history.messages) != 2 || history.messages[1].SenderType != models.SenderTypeSystem {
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
		key   api.ChatKey
		reads int
	}{
		{api.ChatKey{Harness: "CODEX"}, 0},
		{api.ChatKey{AgentID: 7}, 1},
	} {
		history := &memoryHistory{messages: []models.Message{{SenderType: models.SenderTypeHuman, Content: "earlier"}}}
		service := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
		service.UseHistory(history)
		result := service.recorded(context.Background(), tc.key, "CODEX", "continue", models.MessageMetadata{}, api.ChatEvents{}, nil, func(_ context.Context, _ api.ChatEvents, earlier api.ChatConversation) runResult {
			if len(earlier.Messages) != tc.reads {
				t.Errorf("key %+v got %d prior messages", tc.key, len(earlier.Messages))
			}
			return runResult{ChatResult: api.ChatResult{Output: "done"}}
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
		usage, cumulative := reportedUsage(runResult{
			harness: "CLAUDE",
			ChatResult: api.ChatResult{
				SessionReused: true,
				ACPUsage: &acpclient.Usage{
					InputTokens:      1200,
					OutputTokens:     80,
					TotalTokens:      1280,
					CachedReadTokens: &cacheRead,
				},
				ACPContext:     &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 0.0123, Currency: "USD"}},
				ACPCostCurrent: true,
			},
		})
		if usage == nil || usage.Harness != models.HarnessClaude ||
			!counted(1200, usage.UncachedInput) || !counted(80, usage.Output) || !counted(900, usage.CacheRead) ||
			usage.CacheWrite != nil || usage.CostMicroUSD != nil || !counted(12300, cumulative) {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("a count the harness did not send is not zero", func(t *testing.T) {
		usage, cumulative := reportedUsage(runResult{
			harness:    "CODEX",
			ChatResult: api.ChatResult{ACPUsage: &acpclient.Usage{InputTokens: 50, OutputTokens: 5, TotalTokens: 55}},
		})
		if usage == nil || usage.CacheRead != nil || usage.CacheWrite != nil || cumulative != nil {
			t.Fatalf("usage = %+v", usage)
		}
	})
	t.Run("an empty report, a foreign currency and no report record nothing", func(t *testing.T) {
		for name, result := range map[string]runResult{
			"all zero": {harness: "CLAUDE", ChatResult: api.ChatResult{ACPUsage: &acpclient.Usage{}}},
			"euro only": {
				harness:    "CLAUDE",
				ChatResult: api.ChatResult{ACPContext: &acpclient.ContextUsage{Cost: &acp.Cost{Amount: 1, Currency: "EUR"}}},
			},
			"no report":  {harness: "CLAUDE"},
			"no harness": {ChatResult: api.ChatResult{ACPUsage: &acpclient.Usage{InputTokens: 1, TotalTokens: 1}}},
		} {
			if usage, _ := reportedUsage(result); usage != nil {
				t.Fatalf("%s: stored %+v, want no record", name, usage)
			}
		}
	})
	t.Run("a cost left over from an earlier prompt is not this turn's total", func(t *testing.T) {
		usage, cumulative := reportedUsage(runResult{
			harness: "CLAUDE",
			ChatResult: api.ChatResult{
				ACPUsage:   &acpclient.Usage{InputTokens: 3, OutputTokens: 1, TotalTokens: 4},
				ACPContext: &acpclient.ContextUsage{Used: 11570, Size: 1000000, Cost: &acp.Cost{Amount: 0.05, Currency: "USD"}},
			},
		})
		if usage == nil || cumulative != nil || usage.Metadata.Cumulative != nil || !counted(3, usage.UncachedInput) {
			t.Fatalf("usage = %+v, cumulative = %v", usage, cumulative)
		}
	})
	t.Run("the reply records the model the adapter reported, and no model when none was", func(t *testing.T) {
		claude, _ := reportedUsage(runResult{harness: "CLAUDE", ChatResult: api.ChatResult{
			ACPUsage:   &acpclient.Usage{InputTokens: 2, OutputTokens: 218, TotalTokens: 220},
			ACPContext: &acpclient.ContextUsage{Used: 11570, Size: 1000000, Meta: map[string]any{"_claude/model": "claude-opus-5[1m]"}},
		}})
		if claude == nil || claude.Model != "claude-opus-5[1m]" {
			t.Fatalf("claude = %+v", claude)
		}
		codex, _ := reportedUsage(runResult{harness: "CODEX", ChatResult: api.ChatResult{
			ACPUsage:   &acpclient.Usage{InputTokens: 2, OutputTokens: 1, TotalTokens: 3},
			ACPContext: &acpclient.ContextUsage{Used: 10, Size: 258400},
		}})
		if codex == nil || codex.Model != "" {
			t.Fatalf("a model nobody reported must not be guessed: %+v", codex)
		}
	})
	t.Run("a cached and an uncached request keep their own token counts", func(t *testing.T) {
		read, write := 9000, 2350
		cached, _ := reportedUsage(runResult{harness: "CLAUDE", ChatResult: api.ChatResult{ACPUsage: &acpclient.Usage{
			InputTokens:       2,
			OutputTokens:      218,
			TotalTokens:       11570,
			CachedReadTokens:  &read,
			CachedWriteTokens: &write,
		}}})
		if cached == nil || !counted(2, cached.UncachedInput) || !counted(9000, cached.CacheRead) ||
			!counted(2350, cached.CacheWrite) || !counted(218, cached.Output) {
			t.Fatalf("cached = %+v", cached)
		}
		zero := 0
		uncached, _ := reportedUsage(runResult{harness: "CODEX", ChatResult: api.ChatResult{ACPUsage: &acpclient.Usage{
			InputTokens: 4000, OutputTokens: 30, TotalTokens: 4030, CachedReadTokens: &zero,
		}}})
		if uncached == nil || !counted(4000, uncached.UncachedInput) || !counted(0, uncached.CacheRead) || uncached.CacheWrite != nil {
			t.Fatalf("uncached = %+v", uncached)
		}
	})
}

// The adapter reports the session's cumulative cost, so each reply's share
// is attributed per native session and never guessed.
func TestReplyUsageAttributesCostPerNativeSession(t *testing.T) {
	s := New(Config{Timeout: 1}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
	reply := func(session string, reused, resumed bool, total float64) runResult {
		return runResult{harness: "CLAUDE", ChatResult: api.ChatResult{
			SessionID:      session,
			SessionReused:  reused,
			SessionResumed: resumed,
			ACPUsage:       &acpclient.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
			ACPContext:     &acpclient.ContextUsage{Cost: &acp.Cost{Amount: total, Currency: "USD"}},
			ACPCostCurrent: true,
		}}
	}
	share := func(t *testing.T, history *memoryHistory, result runResult) *int64 {
		t.Helper()
		usage := s.replyUsage(context.Background(), history, 1, result)
		if usage == nil || usage.Metadata.SessionID != result.SessionID {
			t.Fatalf("usage = %+v", usage)
		}
		history.usage = append(history.usage, usage)
		if usage.CostMicroUSD != nil && usage.CostKind != models.UsageCostKindEstimated {
			t.Fatalf("a known share must be marked as the harness's estimate: %+v", usage)
		}
		return usage.CostMicroUSD
	}

	t.Run("a fresh session's first reply spends its whole total", func(t *testing.T) {
		history := &memoryHistory{}
		if got := share(t, history, reply("s1", false, false, 0.0468597)); !counted(46860, got) {
			t.Fatalf("share = %v", got)
		}
		if got := share(t, history, reply("s1", true, false, 0.0500)); !counted(3140, got) {
			t.Fatalf("second share = %v", got)
		}
	})
	t.Run("another session's total is never subtracted", func(t *testing.T) {
		history := &memoryHistory{}
		share(t, history, reply("s1", false, false, 0.04))
		if got := share(t, history, reply("s2", false, false, 0.01)); !counted(10000, got) {
			t.Fatalf("share = %v", got)
		}
		if got := share(t, history, reply("s1", true, false, 0.05)); !counted(10000, got) {
			t.Fatalf("back on s1 share = %v", got)
		}
	})
	t.Run("a reused or resumed session with no recorded total is unknown", func(t *testing.T) {
		for name, result := range map[string]runResult{
			"reused":  reply("s9", true, false, 0.2),
			"resumed": reply("s9", false, true, 0.2),
		} {
			if got := share(t, &memoryHistory{}, result); got != nil {
				t.Fatalf("%s: share = %v, want unknown", name, *got)
			}
		}
	})
	t.Run("a total that went down is unknown", func(t *testing.T) {
		history := &memoryHistory{}
		share(t, history, reply("s1", false, false, 0.5))
		if got := share(t, history, reply("s1", true, false, 0.1)); got != nil {
			t.Fatalf("share = %v, want unknown", *got)
		}
	})
}

func TestRecordedReplyCarriesItsUsage(t *testing.T) {
	history := &memoryHistory{}
	s := New(Config{Timeout: 1}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
	s.UseHistory(history)
	s.recorded(context.Background(), api.ChatKey{Harness: "CODEX"}, "CODEX", "hello", models.MessageMetadata{}, api.ChatEvents{}, nil, func(context.Context, api.ChatEvents, api.ChatConversation) runResult {
		return runResult{
			harness: "CODEX",
			ChatResult: api.ChatResult{
				Output:   "hi",
				Error:    "prompt cancelled or timed out",
				ACPUsage: &acpclient.Usage{InputTokens: 10, OutputTokens: 2, TotalTokens: 12},
			},
		}
	})
	if len(history.messages) != 2 || history.usage[0] != nil || history.usage[1] == nil ||
		!counted(10, history.usage[1].UncachedInput) {
		t.Fatalf("messages = %+v", history.messages)
	}
}

// The stored conversation records each permission and Decision card and what
// the Owner chose, without the values typed into a form.
func TestTranscriptRecordsWhatTheOwnerApprovedOrAnswered(t *testing.T) {
	event := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	var stream transcript
	stream.add("text", "Running the tests.")
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p1", Title: "Bash: go test ./...", ToolKind: "execute"}))
	stream.add("permission-resolved", event(acpclient.PermissionResolution{ID: "p1", Outcome: acpclient.ApprovalSelected, OptionKind: "allow_once"}))
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p2", Title: "Edit README.md"}))
	stream.add("permission-resolved", event(acpclient.PermissionResolution{ID: "p2", Outcome: acpclient.ApprovalSelected, OptionKind: "reject_once"}))
	stream.add("decision", event(acpclient.DecisionRequest{ID: "d1", Title: "Release target", Message: "Pick one",
		Fields: []acpclient.DecisionField{{Key: "token", Title: "API token"}}}))
	stream.add("decision-resolved", event(acpclient.DecisionResolution{ID: "d1", Outcome: acpclient.ApprovalSelected, Action: acpclient.DecisionAccept}))
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p3", Title: "Write go.mod"}))
	stream.add("permission-resolved", event(acpclient.PermissionResolution{ID: "p3", Outcome: acpclient.ApprovalStopped}))
	for id, action := range map[string]string{"c1": acpclient.DecisionAccept, "c2": acpclient.DecisionDecline} {
		var confirm transcript
		confirm.add("decision", event(acpclient.DecisionRequest{ID: id, Title: "Close 1 issue", Message: "• AEP-1 Schema", Confirm: true}))
		confirm.add("decision-resolved", event(acpclient.DecisionResolution{ID: id, Outcome: acpclient.ApprovalSelected, Action: action, Confirm: true}))
		block, output := confirm.blocks[0], map[string]string{"c1": "Approved by the Owner.", "c2": "Rejected by the Owner. Nothing was changed."}[id]
		if block.ID != "decision:"+id || block.Label != "Approval: Close 1 issue\n• AEP-1 Schema" || block.Output != output {
			t.Errorf("confirmation = %+v, want %q", block, output)
		}
	}
	stream.add("permission", event(acpclient.PermissionRequest{ID: "p4", Title: "Delete build/"}))

	want := []struct {
		id     string
		label  string
		status models.MessageBlockStatus
		output string
	}{
		{"permission:p1", "Permission: Bash: go test ./... (execute)", models.MessageBlockStatusCompleted, "allowed it once"},
		{"permission:p2", "Permission: Edit README.md", models.MessageBlockStatusFailed, "declined it"},
		{"decision:d1", "Decision: Release target", models.MessageBlockStatusCompleted, "answered the form"},
		{"permission:p3", "Permission: Write go.mod", models.MessageBlockStatusFailed, "stopped before an answer"},
		{"permission:p4", "Permission: Delete build/", models.MessageBlockStatusPending, "No answer was recorded"},
	}
	var approvals []models.MessageBlock
	for _, block := range stream.blocks {
		if block.Kind == models.MessageBlockKindApproval {
			approvals = append(approvals, block)
		}
	}
	if len(approvals) != len(want) {
		t.Fatalf("approval blocks = %+v", approvals)
	}
	for i, w := range want {
		got := approvals[i]
		if got.ID != w.id || got.Label != w.label || got.Status != w.status || !strings.Contains(got.Output, w.output) {
			t.Errorf("block %d = %+v, want %+v", i, got, w)
		}
	}
	stored, _ := json.Marshal(stream.blocks)
	if strings.Contains(string(stored), "API token") || strings.Contains(string(stored), "token") {
		t.Fatalf("a Decision field was stored: %s", stored)
	}
}
