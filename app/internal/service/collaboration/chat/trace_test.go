package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr"
)

var traceStart = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

func prompt(id int64, at time.Duration, text string) models.Message {
	return models.Message{ID: id, SenderType: models.SenderTypeHuman, Sender: "human", Content: text, CreatedAt: traceStart.Add(at)}
}

func answer(id int64, at time.Duration, metadata models.MessageMetadata) models.Message {
	return models.Message{ID: id, SenderType: models.SenderTypeAgent, Sender: "dev", Content: "the private answer", Metadata: metadata, CreatedAt: traceStart.Add(at)}
}

func count(n int64) *int64 { return &n }

func TestAChatTraceProjectsTurnsSessionsToolsAndOnlyReportedUsage(t *testing.T) {
	project := int64(7)
	conversation := models.Conversation{ID: 3, ProjectID: &project, Type: models.ConversationTypeAgent, RefID: "5", Metadata: models.ConversationMetadata{Title: "Fix the README"}}
	key := api.ChatKey{AgentID: 5, ProjectID: 7, ConversationID: 3}
	run := func(session string, peak int64) *models.MessageRun {
		return &models.MessageRun{Harness: models.HarnessClaude, SessionID: session, PeakContext: peak, ContextUsed: peak - 10, ContextSize: 200000}
	}
	messages := []models.Message{
		prompt(1, 0, "edit the README"),
		answer(2, 30*time.Second, models.MessageMetadata{Run: run("s-1", 42000), Blocks: []models.MessageBlock{
			{Kind: models.MessageBlockKindTool, ID: "t1", Label: "Run curl -H 'Authorization: Bearer abcdefghijklmnopqrstuvwxyz' token=hunter2", Status: models.MessageBlockStatusCompleted, Output: "SECRET OUTPUT"},
			{Kind: models.MessageBlockKindTool, ID: "t2", Label: "Edit README.md", Status: models.MessageBlockStatusFailed},
			{Kind: models.MessageBlockKindApproval, ID: "a1", Label: "Allow Edit README.md", Status: models.MessageBlockStatusCompleted},
			{Kind: models.MessageBlockKindText, Text: "the private answer"},
		}}),
		prompt(3, time.Minute, "/usage"),
		{ID: 4, SenderType: models.SenderTypeSystem, Sender: models.UsernameSystem, Content: "local answer", CreatedAt: traceStart.Add(time.Minute)},
		prompt(5, 2*time.Minute, "again"),
		answer(6, 3*time.Minute, models.MessageMetadata{Run: run("s-1", 50000)}),
		prompt(7, 4*time.Minute, "keep going"),
		answer(8, 5*time.Minute, models.MessageMetadata{Error: "The turn was stopped. key sk-ant-abcdefghijklmnopqrstuvwxyz0123456789", Run: &models.MessageRun{Harness: models.HarnessClaude, SessionID: "s-2", Stopped: true}}),
	}
	usage := []models.Usage{
		{MessageID: count(2), Harness: models.HarnessClaude, UncachedInput: count(100), CacheRead: count(4000), CacheWrite: count(900), Output: count(50), CostMicroUSD: count(2500), CostKind: models.UsageCostKindReported},
		{MessageID: count(6), Harness: models.HarnessClaude, CostMicroUSD: count(1000), CostKind: models.UsageCostKindReported},
	}

	view := chatView(conversation, key, messages, usage, false, false)
	if !view.Available || view.Origin != tracerapi.OriginChat || view.Chat == nil || view.Chat.ProjectID != 7 || view.Chat.AgentID != 5 ||
		view.Chat.ConversationID != 3 || view.Chat.Harness != "CLAUDE" || view.Chat.Agent != "dev" || view.Issue.ID != 0 || view.Issue.Key != "" {
		t.Fatalf("view = %+v chat %+v", view, view.Chat)
	}
	attempt := view.Attempt
	var turns, sessions []tracerapi.Span
	for _, span := range attempt.Spans {
		switch span.Name {
		case "agent.turn":
			turns = append(turns, span)
		case "chat.session":
			sessions = append(sessions, span)
		}
	}
	if len(turns) != 3 || len(sessions) != 2 || attempt.Spans[0].Name != "chat.conversation" {
		t.Fatalf("a local command answer is not a turn, and turns group by session: %+v", attempt.Spans)
	}
	if turns[0].ParentID != sessions[0].ID || turns[1].ParentID != sessions[0].ID || turns[2].ParentID != sessions[1].ID {
		t.Fatalf("session parents = %+v", turns)
	}
	if *turns[0].DurationMS != 30_000 || turns[0].Attributes["peak_context_tokens"] != "42000" || turns[0].Attributes["session_id"] != "s-1" ||
		turns[0].Attributes["context_window_tokens"] != "200000" || turns[0].Status != statusSucceeded {
		t.Fatalf("first turn = %+v", turns[0])
	}
	if turns[2].Status != statusStopped || sessions[1].Status != statusStopped || attempt.Status != statusStopped || !attempt.Finalized {
		t.Fatalf("a stopped last turn = %+v, session %+v, attempt %s", turns[2], sessions[1], attempt.Status)
	}
	if *attempt.DurationMS != 5*60_000 || *sessions[0].DurationMS != 3*60_000 {
		t.Fatalf("durations = %d, %d", *attempt.DurationMS, *sessions[0].DurationMS)
	}

	encoded, _ := json.Marshal(view)
	for _, private := range []string{"the private answer", "SECRET OUTPUT", "hunter2", "abcdefghijklmnopqrstuvwxyz", "edit the README", "keep going"} {
		if strings.Contains(string(encoded), private) {
			t.Fatalf("the trace shows %q: %s", private, encoded)
		}
	}
	if len(attempt.Events) != 3 || attempt.Events[0].Name != "tool.call" || attempt.Events[0].Attributes["completed"] != "true" ||
		attempt.Events[1].Attributes["is_error"] != "true" || attempt.Events[2].Name != "approval" || attempt.Events[2].Attributes["outcome"] != "COMPLETED" {
		t.Fatalf("events = %+v", attempt.Events)
	}

	if len(attempt.Usage) != 2 || attempt.Totals.Records != 2 || *attempt.Totals.UncachedInputTokens != 100 || *attempt.Totals.CacheCreationTokens != 900 ||
		*attempt.Totals.CostMicroUSD != 3500 || attempt.Totals.CostCoverage != coveragePartial || attempt.Totals.OutputTokens == nil || *attempt.Totals.OutputTokens != 50 {
		t.Fatalf("totals = %+v", attempt.Totals)
	}
	if attempt.Totals.ReasoningTokens != nil {
		t.Fatal("an unreported count must stay unknown, not zero")
	}
	if attempt.TokenCoverage.Covered != 1 || attempt.TokenCoverage.Turns != 3 || attempt.TokenCoverage.Status != coveragePartial ||
		attempt.Completeness.Status != tracerapi.CompletenessPartial {
		t.Fatalf("coverage = %+v, %+v", attempt.TokenCoverage, attempt.Completeness)
	}
}

func TestARunningChatTurnHasNoEndAndAnUnansweredPromptIsNotATurnOnceIdle(t *testing.T) {
	conversation := models.Conversation{ID: 3, Type: models.ConversationTypeAgent, RefID: "5"}
	key := api.ChatKey{AgentID: 5, ConversationID: 3}
	messages := []models.Message{prompt(1, 0, "one"), answer(2, time.Second, models.MessageMetadata{}), prompt(3, 2*time.Second, "two")}

	running := chatView(conversation, key, messages, nil, false, true).Attempt
	last := running.Spans[len(running.Spans)-1]
	if running.Status != statusRunning || running.Finalized || running.DurationMS != nil || last.Status != statusRunning || last.DurationMS != nil {
		t.Fatalf("running = %+v, last %+v", running.AttemptSummary, last)
	}
	idle := chatView(conversation, key, messages, nil, true, false).Attempt
	if idle.Status != statusSucceeded || len(idle.Spans) != 2 || idle.TokenCoverage.Status != coverageUnavailable ||
		idle.Totals.CostCoverage != coverageUnavailable || len(idle.Truncated) != 1 {
		t.Fatalf("idle = %+v", idle)
	}
	empty := chatView(conversation, key, messages[:1], nil, false, false)
	if empty.Available || empty.Attempt != nil || empty.Reason != tracerapi.ReasonNoTelemetry {
		t.Fatalf("a conversation with no reply = %+v", empty)
	}
}

func TestATraceIsReadOnlyForTheConversationOfThatAgentAndProject(t *testing.T) {
	project := int64(7)
	history := &memoryHistory{created: models.Conversation{Type: models.ConversationTypeAgent, RefID: "5", ProjectID: &project}}
	service := New(Config{}, logr.Discard(), nil, knowledge.BuildKnowledgeContext).(*service)
	service.UseHistory(history)
	ctx := context.Background()
	for _, key := range []api.ChatKey{
		{AgentID: 6, ProjectID: 7, ConversationID: 1},
		{AgentID: 5, ProjectID: 8, ConversationID: 1},
		{AgentID: 5, ConversationID: 1},
	} {
		if _, err := service.Trace(ctx, key); err == nil || !strings.Contains(err.Error(), "unknown conversation") {
			t.Fatalf("key %+v = %v", key, err)
		}
	}
	for _, key := range []api.ChatKey{{AgentID: 5, ProjectID: 7}, {Harness: models.HarnessClaude}} {
		if _, err := service.Trace(ctx, key); err != erp.InvalidArgument {
			t.Fatalf("a key without a direct conversation = %v", err)
		}
	}
	history.messages = []models.Message{prompt(1, 0, "hi"), answer(2, time.Second, models.MessageMetadata{})}
	history.usage = []*models.Usage{nil, {Harness: models.HarnessClaude, Output: count(3)}}
	view, err := service.Trace(ctx, api.ChatKey{AgentID: 5, ProjectID: 7, ConversationID: 1})
	if err != nil || !view.Available || len(view.Attempt.Usage) != 1 || view.Attempt.Usage[0].CostKind != string(models.UsageCostKindUnknown) {
		t.Fatalf("view = %+v, %v", view, err)
	}
}

func TestTraceTextRedactsSecretsAndClips(t *testing.T) {
	got := traceText("cat .env\npassword: \"p a s s\" ghp_"+strings.Repeat("a", 40), 200)
	if strings.Contains(got, "p a s s") || strings.Contains(got, "ghp_aaaa") || strings.Contains(got, "\n") {
		t.Fatalf("got %q", got)
	}
	if long := traceText(strings.Repeat("é", 200), 11); !strings.HasSuffix(long, "…") || len(long) > 11+len("…") {
		t.Fatalf("clipped = %q", long)
	}
}

func TestAChatTraceSummaryNamesTheAgentAndHarnessOfItsLatestReply(t *testing.T) {
	project := int64(3)
	row := api.ChatTraceRow{ConversationID: 9, ProjectID: &project, AgentID: 2, Metadata: models.ConversationMetadata{Title: "Hi"},
		StartedAt: traceStart, EndedAt: traceStart.Add(time.Second), Replies: 1, Agent: "Alex\n(Claude)", Harness: string(models.HarnessClaude)}
	got := chatSummary(row, false).Chat
	if got.Agent != "Alex (Claude)" || got.Harness != string(models.HarnessClaude) || got.ProjectID != 3 || got.AgentID != 2 {
		t.Fatalf("chat = %+v", got)
	}
}
