package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

const (
	usageGranularityTurn    = "turn_total"
	usageGranularityPartial = "partial_turn"
	maxTracedTurns          = 1000
)

type promptPart struct {
	key, reason string
	bytes       int64
	sha256      string
}

type turnObservation struct {
	meter     *agent.ContextMeter
	requests  *requestTracer
	observer  *agent.Observer
	trace     *tracing.Attempt
	span      *tracing.Span
	knowledge *tracing.Span
	started   time.Time
	simulated bool
	preview   exemodels.ContextPreview
	frozen    models.ParticipantContext
	parts     []promptPart
	// listed is the context manifest when the prompt named it.
	listed []models.ContextEntry
}

func (t *turnObservation) prefill(instructions, prompt string) {
	m := &t.meter.Metrics
	m.BootstrapBytes = len(instructions)
	m.PhasePromptBytes = len(prompt)
	m.RoleBytes = t.frozen.RoleBytes
	m.KnowledgeBytes = t.frozen.KnowledgeBytes
	m.IndexBytes = len(t.frozen.KnowledgeIndex)
	m.ConfigurationBytes = len(t.preview.EffectiveInstructions) - len(t.preview.RoleInstructions) - len(t.preview.BootstrapContent) - len(t.preview.KnowledgeIndex)
	m.SelectedDocuments = len(t.preview.LoadedDocuments)
	m.AvailableDocuments = len(t.preview.AvailableDocuments)
}

func (t *turnObservation) observe(event agent.Event) {
	observeLaunch(&t.meter.Metrics, event, len(t.frozen.LoadedDocuments))
	if event.NativeID != "" {
		t.trace.BindSession(t.span, event.NativeID)
	}
	t.meter.Observe(event)
	t.requests.observe(event)
}

func newPromptPart(key, reason, text string) promptPart {
	sum := sha256.Sum256([]byte(text))
	return promptPart{key: key, reason: reason, bytes: int64(len(text)), sha256: hex.EncodeToString(sum[:])}
}

func contextFingerprint(instructions, prompt string) string {
	sum := sha256.Sum256([]byte(instructions + "\x00" + prompt))
	return hex.EncodeToString(sum[:16])
}

func traceContext(trace *tracing.Attempt, span *tracing.Span, preview exemodels.ContextPreview, m agent.ContextMetrics, bootstrapKnown bool) {
	if trace == nil {
		return
	}
	for _, id := range preview.LoadedDocuments {
		trace.Context(span, observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          observability.ContextActionSelected,
			LoadPolicy:      "BOOTSTRAP",
			Version:         sanitizeVersion(preview.KnowledgeVersion),
			SelectionReason: "bootstrap document selected for the role and task",
		})
	}
	for _, id := range preview.AvailableDocuments {
		if slices.Contains(preview.LoadedDocuments, id) {
			continue
		}
		trace.Context(span, observability.ContextComponent{
			ComponentKey: id,
			Kind:         "KNOWLEDGE",
			Action:       observability.ContextActionAvailable,
			LoadPolicy:   "ON_DEMAND",
			Version:      sanitizeVersion(preview.KnowledgeVersion),
		})
	}
	if !bootstrapKnown {
		size := int64(m.BootstrapBytes)
		trace.Context(span, observability.ContextComponent{
			ComponentKey:    "bootstrap",
			Kind:            "BOOTSTRAP",
			Action:          observability.ContextActionSelected,
			ContentBytes:    &size,
			SelectionReason: "planned role, standards, project and issue context; injection is recorded per turn",
		})
	}
}

func sanitizeVersion(value string) string {
	if value == "" || len(value) > 128 {
		return ""
	}
	for _, c := range value {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:/-", c) {
			return ""
		}
	}
	return value
}

func traceTurnContext(t *turnObservation) {
	m := t.meter.Metrics
	bootstrap := int64(m.BootstrapBytes)
	tokens := (bootstrap + 3) / 4
	action, reason := observability.ContextActionInjected, "new native session: role, standards, project and issue context injected once"
	if m.Resumed {
		action, reason = observability.ContextActionReused, "compatible native session resumed: bootstrap not resent into the conversation (a new Claude process re-applies it to its system prompt, which adds no history)"
	}
	t.trace.Context(t.span, observability.ContextComponent{
		ComponentKey:    "bootstrap",
		Kind:            "BOOTSTRAP",
		Action:          action,
		ContentBytes:    &bootstrap,
		EstimatedTokens: &tokens,
		SelectionReason: reason,
	})
	for _, id := range t.frozen.LoadedDocuments {
		t.trace.Context(t.span, observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          action,
			LoadPolicy:      "BOOTSTRAP",
			SelectionReason: reason,
		})
	}
	for _, part := range t.parts {
		size, estimate := part.bytes, (part.bytes+3)/4
		t.trace.Context(t.span, observability.ContextComponent{
			ComponentKey:    part.key,
			Kind:            "PROMPT",
			Action:          observability.ContextActionInjected,
			ContentSHA256:   part.sha256,
			ContentBytes:    &size,
			EstimatedTokens: &estimate,
			SelectionReason: part.reason,
		})
	}
}

func traceReads(t *turnObservation) {
	reads := t.meter.Reads()
	for id := range reads {
		t.trace.Context(t.span, observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          observability.ContextActionRead,
			LoadPolicy:      "ON_DEMAND",
			SelectionReason: "read by the agent during the turn",
		})
	}
	for _, id := range t.preview.AvailableDocuments {
		if _, read := reads[id]; read || slices.Contains(t.preview.LoadedDocuments, id) {
			continue
		}
		t.trace.Context(t.knowledge, observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          observability.ContextActionSkipped,
			LoadPolicy:      "ON_DEMAND",
			SelectionReason: "available but no read was observed during this turn",
		})
	}
}

func (s *service) traceTurnOutcome(ctx context.Context, e *execution, t *turnObservation, turnID int64, status models.TurnStatus, fingerprint string) {
	if t.trace == nil {
		return
	}
	spanState := observability.SpanStatusFailed
	if status == models.TurnStatusSucceeded {
		spanState = observability.SpanStatusSucceeded
	}
	if status == models.TurnStatusInterrupted {
		spanState = observability.SpanStatusStopped
	}
	m := t.meter.Metrics
	traceTurnContext(t)
	traceReads(t)
	attrs := map[string]string{
		"bootstrap_bytes": strconv.Itoa(m.BootstrapBytes), "phase_prompt_bytes": strconv.Itoa(m.PhasePromptBytes),
		"selected_documents": strconv.Itoa(m.SelectedDocuments), "available_documents": strconv.Itoa(m.AvailableDocuments),
		"tool_calls": strconv.Itoa(m.NativeToolCalls), "mcp_request_bytes": strconv.Itoa(m.MCPRequestBytes),
		"mcp_response_bytes": strconv.Itoa(m.MCPResponseBytes), "knowledge_reads": strconv.Itoa(m.KnowledgeReads),
		"repeated_knowledge_reads": strconv.Itoa(m.RepeatedKnowledgeReads), "resumed": strconv.FormatBool(m.Resumed),
		"injected_bootstrap_bytes": strconv.Itoa(m.InjectedBootstrapBytes), "prompt_bytes": strconv.Itoa(m.PhasePromptBytes),
		"context_fingerprint": fingerprint,
	}
	if m.NativeRequests != nil {
		attrs["native_requests"] = strconv.Itoa(*m.NativeRequests)
	}
	if t.simulated {
		attrs["simulated"] = "true"
	}
	for k, v := range t.requests.finish(m.Resumed) {
		attrs[k] = v
	}
	traceListed(t)
	turn, found := s.finishedTurn(ctx, e, turnID)
	if found {
		traceUsage(t, turn)
	}
	traceDiscovery(t, turnID, turn.Metadata.Context)
	if t.meter.Dedup() == agent.DedupPartial {
		attrs["native_id_dedup"] = agent.DedupPartial
	}
	t.span.End(spanState, attrs)
}

// finishedTurn reads back what was stored with a turn.
func (s *service) finishedTurn(ctx context.Context, e *execution, turnID int64) (executionapi.Turn, bool) {
	logger := s.log.WithName("Workflow.finishedTurn")
	if turnID == 0 {
		return executionapi.Turn{}, false
	}
	readCtx, cancel := s.checkpointContext(ctx)
	defer cancel()
	turns, err := s.store.Turns(readCtx, e.row.ID, maxTracedTurns)
	if err != nil {
		logger.Error(err, "Store.Turns", "execution_id", e.row.ID)
		return executionapi.Turn{}, false
	}
	at := slices.IndexFunc(turns, func(turn executionapi.Turn) bool { return turn.ID == turnID })
	if at < 0 {
		return executionapi.Turn{}, false
	}
	return turns[at], true
}

func traceUsage(t *turnObservation, turn executionapi.Turn) {
	for _, u := range turn.Usage {
		granularity := usageGranularityTurn
		if u.Coverage == models.UsageCoveragePartial {
			granularity = usageGranularityPartial
		}
		key := "model:" + strconv.FormatInt(turn.ID, 10) + ":" + u.Model
		span := t.trace.Start(t.span, "MODEL", "model.usage", observability.SourceNativeHarness, key, map[string]string{
			"harness": string(u.Harness), "model": modelKey(u.Model), "granularity": granularity,
			"simulated": strconv.FormatBool(t.simulated),
		})
		usage := observability.SpanUsage{
			Harness:             string(u.Harness),
			Model:               modelKey(u.Model),
			UncachedInputTokens: u.UncachedInput,
			CacheReadTokens:     u.CacheRead,
			CacheCreationTokens: u.CacheWrite,
			OutputTokens:        u.Output,
			ReasoningTokens:     u.Reasoning,
		}
		if t.simulated {
			usage.Harness = observability.ProviderAgentMock
		} else if u.CostMicroUSD != nil {
			usage.CostMicroUSD, usage.CostKind = u.CostMicroUSD, observability.CostKind(u.CostKind)
		}
		t.trace.Usage(span, usage)
		span.End(observability.SpanStatusSucceeded, nil)
	}
}

type requestTracer struct {
	emit           func(name, key string, attributes map[string]string)
	ledger         *agent.RequestLedger
	requestsSent   int
	requestsTotal  int
	peakPrompt     int64
	cacheBreaks    int
	largeResults   int
	firstRequest   agent.RequestRecord
	toolsStarted   map[string]bool
	toolEventCount int
	compactions    int
	partialUsage   bool
	// repository holds the calls of antra repo, in the order they ended.
	repository []agent.ToolRecord
}

func newRequestTracer(emit func(name, key string, attributes map[string]string), ledger *agent.RequestLedger) *requestTracer {
	return &requestTracer{emit: emit, ledger: ledger, toolsStarted: map[string]bool{}}
}

func (t *requestTracer) observe(event agent.Event) {
	if event.Type == "request.unverified" {
		t.partialUsage = true
		return
	}
	if c, ok := agent.ObservedCompaction(event); ok {
		t.compactions++
		attrs := map[string]string{"trigger": identifierOr(c.Trigger, "unknown"), "evidence": "OBSERVED"}
		if c.PreTokens != nil {
			attrs["pre_tokens"] = strconv.FormatInt(*c.PreTokens, 10)
		}
		t.emit("context.compacted", "", attrs)
		return
	}
	t.ledger.Observe(event)
	requests, tools := t.ledger.Requests(), t.ledger.Tools()
	for t.requestsSent < len(requests)-1 {
		t.recordRequest(requests[t.requestsSent])
		t.requestsSent++
	}
	var settled []string
	for _, tool := range tools {
		if (tool.RequestOrdinal > 0 || tool.StartObserved) && !tool.StartedPreviously && !t.toolsStarted[tool.ID] {
			t.toolsStarted[tool.ID] = true
			t.emit("tool.start", tool.ID, map[string]string{
				"tool": identifierOr(tool.Name, "unknown"), "tool_use_id": identifierOr(tool.ID, "unknown"),
				"request_ordinal": strconv.Itoa(tool.RequestOrdinal), "evidence": "OBSERVED",
				"correlation": toolCorrelation(tool),
			})
		}
		if tool.Completed {
			t.emitTool(tool)
			settled = append(settled, tool.ID)
			delete(t.toolsStarted, tool.ID)
		}
	}
	t.ledger.Compact(t.requestsSent, settled)
	t.requestsSent = 0
	for _, id := range t.ledger.CompactPending(512) {
		delete(t.toolsStarted, id)
		t.emit("tool.pending_unresolved", id, map[string]string{"tool_use_id": identifierOr(id, "unknown"), "evidence": "OBSERVED"})
	}
}

func (t *requestTracer) recordRequest(r agent.RequestRecord) {
	t.emitRequest(r)
	if t.requestsTotal == 0 {
		t.firstRequest = r
	}
	t.requestsTotal++
	t.peakPrompt = max(t.peakPrompt, r.Prompt)
	if r.CacheState == agent.CacheBreakFull || r.CacheState == agent.CacheBreakPart {
		t.cacheBreaks++
	}
}

func (t *requestTracer) emitRequest(r agent.RequestRecord) {
	attrs := map[string]string{
		"ordinal": strconv.Itoa(r.Ordinal), "message_id": identifierOr(r.MessageID, "unknown"), "model": identifierOr(r.Model, "unknown"),
		"input_tokens": strconv.FormatInt(r.Input, 10), "cache_read_tokens": strconv.FormatInt(r.CacheRead, 10),
		"cache_creation_tokens": strconv.FormatInt(r.CacheWrite, 10), "output_tokens": strconv.FormatInt(r.Output, 10),
		"prompt_tokens": strconv.FormatInt(r.Prompt, 10), "prompt_growth_tokens": strconv.FormatInt(r.Growth, 10),
		"cache_state": r.CacheState, "tool_calls": strconv.Itoa(r.ToolCalls), "evidence": "OBSERVED", "cache_state_evidence": "DERIVED",
		"reconciled": strconv.FormatBool(r.Reconciled), "output_evidence": outputEvidence(r),
	}
	if r.Reasoning > 0 {
		attrs["reasoning_tokens"] = strconv.FormatInt(r.Reasoning, 10)
	}
	t.emit("model.request", r.MessageID, attrs)
}

func outputEvidence(r agent.RequestRecord) string {
	if r.OutputFinal {
		return "FINAL"
	}
	return "STREAM_LOWER_BOUND"
}

func toolCorrelation(tool agent.ToolRecord) string {
	if tool.RequestOrdinal == 0 {
		return "UNAVAILABLE"
	}
	return "REQUEST"
}

func (t *requestTracer) emitTool(tool agent.ToolRecord) {
	t.toolEventCount++
	if tool.Repository != "" && len(t.repository) < maxTracedRepositoryCalls {
		t.repository = append(t.repository, tool)
	}
	if tool.Large {
		t.largeResults++
	}
	attrs := map[string]string{
		"tool": identifierOr(tool.Name, "unknown"), "tool_use_id": identifierOr(tool.ID, "unknown"), "request_ordinal": strconv.Itoa(tool.RequestOrdinal),
		"completed": strconv.FormatBool(tool.Completed), "is_error": strconv.FormatBool(tool.IsError),
		"result_bytes": strconv.FormatInt(tool.ResultBytes, 10), "large_result": strconv.FormatBool(tool.Large),
		"evidence": "OBSERVED", "correlation": toolCorrelation(tool),
	}
	if tool.ResultSHA256 != "" {
		attrs["result_sha256_8"] = tool.ResultSHA256
	}
	if tool.Timed() {
		attrs["latency_ms"] = strconv.FormatInt(tool.Latency.Milliseconds(), 10)
	}
	t.emit("tool.call", tool.ID, attrs)
}

func (t *requestTracer) finish(resumed bool) map[string]string {
	requests, tools := t.ledger.Requests(), t.ledger.Tools()
	compactions := strconv.Itoa(t.compactions)
	if len(requests) == 0 && t.requestsTotal == 0 && len(tools) == 0 && t.toolEventCount == 0 && !t.partialUsage {
		return map[string]string{"request_granularity": "UNAVAILABLE", "native_compactions": compactions}
	}
	for ; t.requestsSent < len(requests); t.requestsSent++ {
		t.recordRequest(requests[t.requestsSent])
	}
	granularity := "REQUEST"
	if t.partialUsage {
		granularity = "PARTIAL"
	} else if t.requestsTotal == 0 {
		granularity = "TOOL"
	}
	summary := map[string]string{"request_granularity": granularity, "requests_observed": strconv.Itoa(t.requestsTotal),
		"native_id_dedup": t.ledger.Dedup(), "native_compactions": compactions}
	for _, tool := range tools {
		t.emitTool(tool)
	}
	if t.requestsTotal == 0 {
		return summary
	}
	summary["max_prompt_tokens"] = strconv.FormatInt(t.peakPrompt, 10)
	summary["cache_breaks"] = strconv.Itoa(t.cacheBreaks)
	summary["large_tool_results"] = strconv.Itoa(t.largeResults)
	summary["first_request_cache_state"] = t.firstRequest.CacheState
	summary["resume_cache_cold"] = strconv.FormatBool(resumed && t.firstRequest.CacheState == agent.CacheColdStart && t.firstRequest.CacheWrite > 0)
	return summary
}

func modelKey(value string) string {
	if value == "" || len(value) > 120 {
		return "unknown"
	}
	for _, c := range value {
		if !strings.ContainsRune("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789._:/-", c) {
			return "unknown"
		}
	}
	return value
}
