package chat

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// A direct chat trace is projected from what the chat already stores: the
// Owner's prompts, the agent's replies with their tool and approval blocks,
// the run facts of each reply and the usage recorded for it. Nothing is
// written to the issue telemetry store, so no issue or attempt is invented
// for a conversation, and every figure the harness did not report stays
// unknown.
const (
	maxTraceMessages = maxHistory
	maxTraceList     = 200
	maxTraceLabel    = 120
	sourceRuntime    = "AE_RUNTIME"
	sourceHarness    = "NATIVE_HARNESS"

	statusRunning   = "RUNNING"
	statusSucceeded = "SUCCEEDED"
	statusFailed    = "FAILED"
	statusStopped   = "STOPPED"
	statusOpen      = "OPEN"

	coverageComplete    = "COMPLETE"
	coveragePartial     = "PARTIAL"
	coverageUnavailable = "UNAVAILABLE"
)

// assignmentPattern hides values written as name=value or name: value for
// names that usually carry a secret, on top of the shared secret patterns.
var assignmentPattern = regexp.MustCompile(`(?i)\b((?:api[_-]?key|access[_-]?key|secret|token|password|passwd|pwd|auth(?:orization)?)\s*[=:]\s*)("[^"]*"|'[^']*'|\S+)`)

// traceText makes stored text safe to show in a trace: secrets are redacted,
// control characters are dropped and the result is clipped.
func traceText(text string, limit int) string {
	text = assignmentPattern.ReplaceAllString(agent.Redact(text, ""), "${1}[REDACTED]")
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	text = strings.TrimSpace(text)
	if len(text) <= limit {
		return text
	}
	return strings.ToValidUTF8(text[:limit], "") + "…"
}

// Trace returns the trace of one direct conversation. The key must name the
// agent, the project scope and the conversation, and the conversation must
// belong to both, so a trace never shows another project's chat.
func (h *service) Trace(ctx context.Context, key api.ChatKey) (tracerapi.View, error) {
	logger := h.log.WithName("Chat.Trace")
	if key.AgentID <= 0 || key.ConversationID <= 0 {
		return tracerapi.View{}, erp.InvalidArgument
	}
	history, err := h.store(key)
	if err != nil {
		return tracerapi.View{}, err
	}
	found, err := h.resolve(ctx, history, key, false)
	if errors.Is(err, store.ErrMissing) {
		return tracerapi.View{}, erp.Invalidf("unknown conversation")
	}
	if err != nil {
		logger.Error(err, "resolve the conversation")
		return tracerapi.View{}, erp.Internal
	}
	messages, err := history.ChatMessages(ctx, found.ID, maxTraceMessages)
	if err != nil {
		logger.Error(err, "Store.ChatMessages", "conversation_id", found.ID)
		return tracerapi.View{}, erp.Internal
	}
	usage, err := history.ConversationUsage(ctx, found.ID)
	if err != nil {
		logger.Error(err, "Store.ConversationUsage", "conversation_id", found.ID)
		return tracerapi.View{}, erp.Internal
	}
	return chatView(found, key, messages, usage, len(messages) >= maxTraceMessages, h.isBusy(found.ID)), nil
}

// Traces lists the direct conversations with at least one reply, in one
// project (zero for every project), most recently active first.
func (h *service) Traces(ctx context.Context, projectID int64) ([]tracerapi.ChatTraceSummary, error) {
	logger := h.log.WithName("Chat.Traces")
	if projectID < 0 {
		return nil, erp.InvalidArgument
	}
	h.mu.Lock()
	history := h.history
	h.mu.Unlock()
	if history == nil {
		return nil, erp.NotReady
	}
	var scope *int64
	if projectID > 0 {
		scope = &projectID
	}
	rows, err := history.ChatTraceRows(ctx, scope, maxTraceList)
	if err != nil {
		logger.Error(err, "Store.ChatTraceRows")
		return nil, erp.Internal
	}
	out := make([]tracerapi.ChatTraceSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, chatSummary(row, h.isBusy(row.ConversationID)))
	}
	return out, nil
}

func chatSummary(row api.ChatTraceRow, busy bool) tracerapi.ChatTraceSummary {
	info := tracerapi.ChatInfo{
		ConversationID: row.ConversationID,
		AgentID:        row.AgentID,
		Title:          traceText(row.Metadata.Title, maxTraceLabel),
		Agent:          traceText(row.Agent, maxTraceLabel),
		Harness:        row.Harness,
	}
	if row.ProjectID != nil {
		info.ProjectID = *row.ProjectID
	}
	summary := tracerapi.AttemptSummary{
		Attempt:   1,
		Status:    statusOpen,
		Finalized: !busy,
		StartedAt: row.StartedAt.UTC().Format(time.RFC3339Nano),
		EndedAt:   row.EndedAt.UTC().Format(time.RFC3339Nano),
		SpanCount: row.Replies,
		Totals: tracerapi.Totals{
			Records:             row.Recorded,
			CostedRecords:       row.CostReplies,
			UncachedInputTokens: row.Input,
			CacheReadTokens:     row.CacheRead,
			CacheCreationTokens: row.CacheWrite,
			OutputTokens:        row.Output,
			ReasoningTokens:     row.Reasoning,
			CostMicroUSD:        row.CostMicroUSD,
			CostCoverage:        costCoverage(row.Replies, row.CostReplies),
		},
	}
	if busy {
		summary.Status, summary.EndedAt = statusRunning, ""
	} else {
		ms := row.EndedAt.Sub(row.StartedAt).Milliseconds()
		summary.DurationMS = &ms
	}
	return tracerapi.ChatTraceSummary{Chat: info, Summary: summary}
}

// costCoverage counts every reply, not only those that recorded usage, so a
// reply with no reported cost makes the known cost a lower bound.
func costCoverage(replies, costed int64) string {
	switch {
	case replies > 0 && costed == replies:
		return coverageComplete
	case costed > 0:
		return coveragePartial
	}
	return coverageUnavailable
}

// turn is one prompt and the reply that answered it. A prompt still being
// answered has no reply; a reply whose prompt fell outside the bounded read
// has no prompt.
type turn struct {
	prompt *models.Message
	reply  *models.Message
}

func pairTurns(messages []models.Message, busy bool) []turn {
	var turns []turn
	var pending *models.Message
	for i := range messages {
		message := &messages[i]
		switch message.SenderType {
		case models.SenderTypeHuman:
			pending = message
		case models.SenderTypeAgent:
			turns = append(turns, turn{prompt: pending, reply: message})
			pending = nil
		default:
			// A local command answer: no model ran, so it is not a turn.
			pending = nil
		}
	}
	if pending != nil && busy && strings.TrimSpace(pending.Content) != "" {
		turns = append(turns, turn{prompt: pending})
	}
	return turns
}

func turnStatus(t turn) string {
	switch {
	case t.reply == nil:
		return statusRunning
	case t.reply.Metadata.Run != nil && t.reply.Metadata.Run.Stopped:
		return statusStopped
	case t.reply.Metadata.Error != "":
		return statusFailed
	}
	return statusSucceeded
}

func chatView(conversation models.Conversation, key api.ChatKey, messages []models.Message, usage []models.Usage, truncated, busy bool) tracerapi.View {
	info := tracerapi.ChatInfo{ConversationID: conversation.ID, AgentID: key.AgentID, Title: traceText(conversation.Metadata.Title, maxTraceLabel)}
	if conversation.ProjectID != nil {
		info.ProjectID = *conversation.ProjectID
	}
	view := tracerapi.View{
		SchemaVersion: tracerapi.SchemaVersion,
		Origin:        tracerapi.OriginChat,
		Chat:          &info,
		Issue:         tracerapi.IssueInfo{Title: info.Title, Phase: "CHAT", Active: busy, CurrentAttempt: 1},
		Attempts:      []tracerapi.AttemptSummary{},
	}
	turns := pairTurns(messages, busy)
	if len(turns) == 0 {
		view.Reason = tracerapi.ReasonNoTelemetry
		return view
	}
	byMessage := make(map[int64]models.Usage, len(usage))
	for _, u := range usage {
		if u.MessageID != nil {
			byMessage[*u.MessageID] = u
		}
	}
	attempt := projectTurns(conversation.ID, turns, byMessage, busy)
	if truncated {
		attempt.Truncated = append(attempt.Truncated, "messages")
	}
	attempt.Completeness = chatCompleteness(attempt)
	for _, s := range attempt.Spans {
		if s.Kind == "AGENT" && info.Harness == "" {
			info.Harness, info.Agent = s.Attributes["harness"], s.Attributes["agent"]
		}
	}
	view.Available = true
	view.Issue.Assignee = info.Agent
	view.Attempts = []tracerapi.AttemptSummary{attempt.AttemptSummary}
	view.Attempt = attempt
	return view
}

func projectTurns(conversationID int64, turns []turn, usage map[int64]models.Usage, busy bool) *tracerapi.Attempt {
	startOf := func(t turn) time.Time {
		if t.prompt != nil {
			return t.prompt.CreatedAt
		}
		return t.reply.CreatedAt
	}
	origin := startOf(turns[0])
	rel := func(at time.Time) int64 { return max(0, at.Sub(origin).Milliseconds()) }
	prefix := "chat-" + strconv.FormatInt(conversationID, 10)
	root := tracerapi.Span{
		ID:         prefix,
		Name:       "chat.conversation",
		Kind:       "WORKFLOW",
		Source:     sourceRuntime,
		Attributes: map[string]string{"conversation_id": strconv.FormatInt(conversationID, 10), "origin": tracerapi.OriginChat},
	}
	out := &tracerapi.Attempt{
		TraceID:        prefix,
		Spans:          []tracerapi.Span{},
		Events:         []tracerapi.Event{},
		Usage:          []tracerapi.Usage{},
		Context:        []tracerapi.ContextItem{},
		Configurations: []tracerapi.Configuration{},
		Truncated:      []string{},
	}
	var (
		sessions    []tracerapi.Span
		sessionEnds []time.Time
		sessionID   string
		end         time.Time
		costed      int64
		used        int64
		totals      tracerapi.Totals
		turnSpans   []tracerapi.Span
	)
	for i, t := range turns {
		start := startOf(t)
		var run models.MessageRun
		if t.reply != nil && t.reply.Metadata.Run != nil {
			run = *t.reply.Metadata.Run
		}
		parent, current := root.ID, -1
		if run.SessionID != "" {
			if run.SessionID != sessionID || len(sessions) == 0 {
				sessions = append(sessions, tracerapi.Span{
					ID:       fmt.Sprintf("%s-session-%d", prefix, len(sessions)+1),
					ParentID: root.ID,
					Name:     "chat.session",
					Kind:     "PHASE",
					Status:   statusSucceeded,
					Source:   sourceHarness,
					StartMS:  rel(start),
					Attributes: map[string]string{"session_id": run.SessionID, "harness": string(run.Harness),
						"resumed": strconv.FormatBool(run.SessionResumed), "reused": strconv.FormatBool(run.SessionReused)},
				})
				sessionEnds = append(sessionEnds, start)
			}
			current, sessionID = len(sessions)-1, run.SessionID
			parent = sessions[current].ID
		} else {
			sessionID = ""
		}
		span := tracerapi.Span{
			ParentID: parent,
			Name:     "agent.turn",
			Kind:     "AGENT",
			Status:   turnStatus(t),
			Source:   sourceRuntime,
			StartMS:  rel(start),
			Attributes: map[string]string{
				"ordinal": strconv.Itoa(i + 1), "phase": "chat", "role": "Direct chat", "request_granularity": "TURN",
				"conversation_id": strconv.FormatInt(conversationID, 10),
			},
		}
		finished := start
		if t.reply == nil {
			span.ID = fmt.Sprintf("%s-turn-pending-%d", prefix, t.prompt.ID)
			span.Attributes["prompt_message_id"] = strconv.FormatInt(t.prompt.ID, 10)
		} else {
			finished = t.reply.CreatedAt
			span.ID = fmt.Sprintf("%s-turn-%d", prefix, t.reply.ID)
			span.Attributes["message_id"] = strconv.FormatInt(t.reply.ID, 10)
			span.Attributes["agent"] = traceText(t.reply.Sender, maxTraceLabel)
			if t.prompt != nil {
				duration := t.reply.CreatedAt.Sub(start).Milliseconds()
				span.DurationMS = &duration
			} else {
				span.Attributes["start"] = "the prompt is outside the bounded read"
			}
			if t.reply.Metadata.Error != "" {
				span.Attributes["error"] = traceText(t.reply.Metadata.Error, 300)
			}
			addRunAttributes(span.Attributes, run)
			addBlockEvents(out, span.ID, rel(start), t.reply.Metadata.Blocks)
			if u, ok := usage[t.reply.ID]; ok {
				record := chatUsage(span.ID, u)
				out.Usage = append(out.Usage, record)
				totals = addTotals(totals, record)
				used++
				if record.CostMicroUSD != nil {
					costed++
				}
			}
		}
		if finished.After(end) {
			end = finished
		}
		if current >= 0 {
			if finished.After(sessionEnds[current]) {
				sessionEnds[current] = finished
			}
			if span.Status != statusSucceeded {
				sessions[current].Status = span.Status
			}
		}
		turnSpans = append(turnSpans, span)
	}
	for i := range sessions {
		if sessions[i].Status == statusRunning {
			continue
		}
		d := rel(sessionEnds[i]) - sessions[i].StartMS
		sessions[i].DurationMS = &d
	}
	last := turns[len(turns)-1]
	root.Status = turnStatus(last)
	if !busy && last.reply == nil {
		root.Status = statusSucceeded
	}
	summary := tracerapi.AttemptSummary{Attempt: 1, Status: root.Status, Finalized: root.Status != statusRunning,
		StartedAt: origin.UTC().Format(time.RFC3339Nano)}
	if root.Status != statusRunning {
		ms := end.Sub(origin).Milliseconds()
		summary.EndedAt, summary.DurationMS, root.DurationMS = end.UTC().Format(time.RFC3339Nano), &ms, &ms
	}
	replies := int64(0)
	for _, t := range turns {
		if t.reply != nil {
			replies++
		}
	}
	totals.Records, totals.CostedRecords, totals.CostCoverage = used, costed, costCoverage(replies, costed)
	summary.Totals = totals
	out.AttemptSummary = summary
	out.Spans = append(append(append(out.Spans, root), sessions...), turnSpans...)
	for i, t := range turns {
		if t.reply != nil && t.reply.Metadata.Run != nil {
			addMemory(out, turnSpans[i].ID, t.reply.Metadata.Run.Memory, rel)
		}
	}
	out.SpanCount = int64(len(out.Spans))
	out.TokenCoverage = chatTokenCoverage(turnSpans, out.Usage)
	return out
}

func addRunAttributes(attributes map[string]string, run models.MessageRun) {
	if run.Harness != "" {
		attributes["harness"] = string(run.Harness)
	}
	if run.SessionID != "" {
		attributes["session_id"] = run.SessionID
		attributes["session_resumed"] = strconv.FormatBool(run.SessionResumed)
		attributes["session_reused"] = strconv.FormatBool(run.SessionReused)
	}
	if run.Stopped {
		attributes["stopped"] = "true"
	}
	if run.PeakContext > 0 {
		attributes["peak_context_tokens"] = strconv.FormatInt(run.PeakContext, 10)
	}
	if run.ContextSize > 0 {
		attributes["context_used_tokens"] = strconv.FormatInt(run.ContextUsed, 10)
		attributes["context_window_tokens"] = strconv.FormatInt(run.ContextSize, 10)
	}
}

// addBlockEvents records the tools and approvals of a reply. Only the tool's
// redacted label and outcome are kept: never its input, its output or the
// agent's reasoning. The stored reply has no time for each block, so they
// are placed at the turn's start and carry no latency.
func addBlockEvents(out *tracerapi.Attempt, spanID string, at int64, blocks []models.MessageBlock) {
	for i, block := range blocks {
		id := fmt.Sprintf("%s-block-%d", spanID, i+1)
		switch block.Kind {
		case models.MessageBlockKindTool:
			attributes := map[string]string{"tool": traceText(block.Label, maxTraceLabel), "timing": "UNAVAILABLE"}
			switch block.Status {
			case models.MessageBlockStatusCompleted:
				attributes["completed"], attributes["is_error"] = "true", "false"
			case models.MessageBlockStatusFailed:
				attributes["completed"], attributes["is_error"] = "true", "true"
			default:
				attributes["completed"] = "false"
			}
			if attributes["tool"] == "" {
				attributes["tool"] = "Unnamed tool"
			}
			out.Events = append(out.Events, tracerapi.Event{
				ID:         id,
				SpanID:     spanID,
				Name:       "tool.call",
				AtMS:       at,
				Source:     sourceHarness,
				Attributes: attributes,
			})
		case models.MessageBlockKindApproval:
			attributes := map[string]string{"outcome": traceText(string(block.Status), 40), "timing": "UNAVAILABLE"}
			out.Events = append(out.Events, tracerapi.Event{
				ID:         id,
				SpanID:     spanID,
				Name:       "approval",
				AtMS:       at,
				Source:     sourceRuntime,
				Attributes: attributes,
			})
		}
	}
}

func chatUsage(spanID string, u models.Usage) tracerapi.Usage {
	kind := string(u.CostKind)
	if u.CostMicroUSD == nil {
		kind = string(models.UsageCostKindUnknown)
	}
	return tracerapi.Usage{
		SpanID:              spanID,
		Harness:             string(u.Harness),
		Model:               u.Model,
		UncachedInputTokens: u.UncachedInput,
		CacheReadTokens:     u.CacheRead,
		CacheCreationTokens: u.CacheWrite,
		OutputTokens:        u.Output,
		ReasoningTokens:     u.Reasoning,
		CostMicroUSD:        u.CostMicroUSD,
		CostKind:            kind,
	}
}

func addTotals(t tracerapi.Totals, u tracerapi.Usage) tracerapi.Totals {
	add := func(total, value *int64) *int64 {
		if value == nil {
			return total
		}
		sum := *value
		if total != nil {
			sum += *total
		}
		return &sum
	}
	t.UncachedInputTokens = add(t.UncachedInputTokens, u.UncachedInputTokens)
	t.CacheReadTokens = add(t.CacheReadTokens, u.CacheReadTokens)
	t.CacheCreationTokens = add(t.CacheCreationTokens, u.CacheCreationTokens)
	t.OutputTokens = add(t.OutputTokens, u.OutputTokens)
	t.ReasoningTokens = add(t.ReasoningTokens, u.ReasoningTokens)
	t.CostMicroUSD = add(t.CostMicroUSD, u.CostMicroUSD)
	return t
}

// chatTokenCoverage counts a turn as covered only when its reply recorded
// token counts; a reply that reported only a cost does not count.
func chatTokenCoverage(turns []tracerapi.Span, usage []tracerapi.Usage) tracerapi.TokenCoverage {
	counted := map[string]bool{}
	for _, u := range usage {
		if u.UncachedInputTokens != nil || u.OutputTokens != nil {
			counted[u.SpanID] = true
		}
	}
	out := tracerapi.TokenCoverage{Covered: len(counted), Turns: len(turns), Status: coverageUnavailable}
	switch {
	case out.Covered > 0 && out.Covered == out.Turns:
		out.Status = coverageComplete
	case out.Covered > 0:
		out.Status = coveragePartial
	}
	return out
}

func chatCompleteness(attempt *tracerapi.Attempt) tracerapi.Completeness {
	reasons := []string{"direct chat traces come from stored replies: per-request model calls and tool timings are not recorded"}
	if attempt.TokenCoverage.Status != coverageComplete {
		reasons = append(reasons, fmt.Sprintf("token usage reported for %d of %d turns", attempt.TokenCoverage.Covered, attempt.TokenCoverage.Turns))
	}
	if len(attempt.Truncated) > 0 {
		reasons = append(reasons, "bounded read truncated: "+strings.Join(attempt.Truncated, ", "))
	}
	return tracerapi.Completeness{Status: tracerapi.CompletenessPartial, Reasons: reasons}
}
