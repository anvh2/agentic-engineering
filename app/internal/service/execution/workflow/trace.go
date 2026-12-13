package workflow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"

	observability "github.com/anvh2/agentic-engineering/app/internal/service/observability/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

const (
	usageGranularityTurn    = "turn_total"
	usageGranularityPartial = "partial_turn"
)

func (s *Service) traceAttempt(e *execution) *tracing.Attempt {
	if s.tracer == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.traceAttemptLocked(e)
}

func traceName(key, title string) string {
	if name := key + " " + title; observability.ValidateText(name) == nil {
		return name
	}
	return key
}

func (s *Service) traceAttemptLocked(e *execution) *tracing.Attempt {
	if s.tracer == nil {
		return nil
	}
	if e.trace == nil && e.uid != "" {
		info := tracing.AttemptInfo{
			ProjectUID:   e.request.ProjectID,
			IssueUID:     e.request.IssueID,
			ExecutionUID: e.uid,
			Attempt:      e.view.Attempt,
			Name:         traceName(e.view.IssueKey, e.request.Title),
		}
		e.trace = s.tracer.Begin(info)
		e.trace.Configuration(configurationFingerprint(e), configurationMetadata(e))
	}
	return e.trace
}

func configurationMetadata(e *execution) map[string]string {
	build := buildinfo.Current()
	return map[string]string{
		"harness":          identifierOr(e.assignee.profile.Harness, "unknown"),
		"role":             identifierOr(strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(e.assignee.profile.Role)), " ", "_"), "unknown"),
		"assignee_model":   identifierOr(e.assignee.model, "default"),
		"assignee_effort":  identifierOr(e.assignee.profile.Effort, "default"),
		"reviewer_harness": identifierOr(e.reviewer.profile.Harness, "unknown"),
		"reviewer_model":   identifierOr(e.reviewer.model, "default"),
		"reviewer_effort":  identifierOr(e.reviewer.profile.Effort, "default"),
		"app_revision":     identifierOr(build.Revision, "unknown"),
		"app_dirty":        strconv.FormatBool(build.Dirty),
		"app_vcs_known":    strconv.FormatBool(build.Known),
	}
}

func configurationFingerprint(e *execution) string {
	return fmt.Sprintf("%x", tracing.Fingerprint(
		e.assignee.profile.ID, e.assignee.profile.Harness, e.assignee.model,
		e.reviewer.profile.ID, e.reviewer.profile.Harness, e.reviewer.model,
		e.assignee.profile.Effort, e.reviewer.profile.Effort,
		string(e.request.WorkspacePolicy), string(e.request.CommitPolicy),
		strconv.Itoa(len(e.request.Repositories))))
}

func (s *Service) startStep(e *execution, kind, name string, attrs map[string]string) (*tracing.Span, *tracing.Span) {
	trace := s.traceAttempt(e)
	if trace == nil {
		return nil, nil
	}
	parent := e.span
	if parent == nil {
		parent = e.runSpan
	}
	if parent == nil {
		parent = trace.Root()
	}
	span := trace.Start(parent, kind, name, observability.SourceAeRuntime, "", attrs)
	e.span = span
	return span, parent
}

func (s *Service) endStep(e *execution, span, parent *tracing.Span, err error) {
	if span == nil {
		return
	}
	if failure := runtimeapi.AsPreflightError(err); failure != nil {
		span.Event("Failure: "+failure.Detail, nil)
		if failure.Remediation != "" {
			span.Event("Remediation: "+failure.Remediation, nil)
		}
	}
	span.End(spanStatus(err), errorAttributes(err))
	e.span = parent
}

func spanStatus(err error) observability.SpanStatus {
	switch {
	case err == nil:
		return observability.SpanStatusSucceeded
	case isCancellation(err):
		return observability.SpanStatusStopped
	default:
		return observability.SpanStatusFailed
	}
}

func isCancellation(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func errorAttributes(err error) map[string]string {
	if err == nil {
		return nil
	}
	if isCancellation(err) {
		return map[string]string{"error_code": "CANCELED"}
	}
	if failure := runtimeapi.AsPreflightError(err); failure != nil {
		attributes := map[string]string{
			"error_code": failure.Code, "failed_phase": runtimeapi.Phase, "requirement": failure.Key,
		}
		if failure.Repository != "" {
			attributes["repository"] = runtimeapi.Identifier(failure.Repository)
		}
		return attributes
	}
	return map[string]string{"error_code": "FAILED"}
}

func traceContext(trace *tracing.Attempt, span *tracing.Span, snap runtimeapi.ExecutionContextPreview, m agent.ContextMetrics, bootstrapKnown bool) []string {
	if trace == nil {
		return nil
	}
	var components []string
	for _, id := range snap.LoadedDocuments {
		component := observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          observability.ContextActionSelected,
			LoadPolicy:      "BOOTSTRAP",
			Version:         sanitizeVersion(snap.KnowledgeVersion),
			SelectionReason: "bootstrap document selected for the role and task",
		}
		components = append(components, trace.Context(span, component))
	}
	for _, id := range snap.AvailableDocuments {
		if slices.Contains(snap.LoadedDocuments, id) {
			continue
		}
		component := observability.ContextComponent{
			ComponentKey: id,
			Kind:         "KNOWLEDGE",
			Action:       observability.ContextActionAvailable,
			LoadPolicy:   "ON_DEMAND",
			Version:      sanitizeVersion(snap.KnowledgeVersion),
		}
		components = append(components, trace.Context(span, component))
	}
	if !bootstrapKnown {
		size := int64(m.BootstrapBytes)
		component := observability.ContextComponent{
			ComponentKey:    "bootstrap",
			Kind:            "BOOTSTRAP",
			Action:          observability.ContextActionSelected,
			ContentBytes:    &size,
			SelectionReason: "planned role, standards, project and issue context; injection is recorded per turn",
		}
		trace.Context(span, component)
	}
	return components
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

func (s *Service) traceTurnOutcome(ctx context.Context, e *execution, trace *tracing.Attempt, turn, knowledge *tracing.Span, turnKey, turnID string,
	agentSnapshot, phase string, simulated bool, started time.Time, meter *agent.ContextMeter, requests *requestTracer, state string, tc turnContext, selected, bootstrap runtimeapi.ExecutionContextPreview) {
	if trace == nil {
		return
	}
	m := meter.Metrics
	status := observability.TurnStatusFailed
	spanState := observability.SpanStatusFailed
	switch state {
	case "SUCCEEDED":
		status, spanState = observability.TurnStatusSucceeded, observability.SpanStatusSucceeded
	case "STOPPED":
		status, spanState = observability.TurnStatusStopped, observability.SpanStatusStopped
	}
	turnUID := trace.Turn(turn, agentSnapshot, turnKey, phase, status, started)
	traceTurnContext(trace, turn, m, tc, bootstrap)
	reads := meter.Reads()
	for id := range reads {
		component := observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          observability.ContextActionRead,
			LoadPolicy:      "ON_DEMAND",
			SelectionReason: "read by the agent during the turn",
		}
		trace.KnowledgeAccess(turnUID, trace.Context(knowledge, component))
	}
	for _, id := range selected.AvailableDocuments {
		if _, read := reads[id]; read || slices.Contains(selected.LoadedDocuments, id) {
			continue
		}
		component := observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          observability.ContextActionSkipped,
			LoadPolicy:      "ON_DEMAND",
			SelectionReason: "available but no read was observed during this turn",
		}
		trace.Context(knowledge, component)
	}
	attrs := map[string]string{
		"bootstrap_bytes": strconv.Itoa(m.BootstrapBytes), "phase_prompt_bytes": strconv.Itoa(m.PhasePromptBytes),
		"selected_documents": strconv.Itoa(m.SelectedDocuments), "available_documents": strconv.Itoa(m.AvailableDocuments),
		"tool_calls": strconv.Itoa(m.NativeToolCalls), "mcp_request_bytes": strconv.Itoa(m.MCPRequestBytes),
		"mcp_response_bytes": strconv.Itoa(m.MCPResponseBytes), "knowledge_reads": strconv.Itoa(m.KnowledgeReads),
		"repeated_knowledge_reads": strconv.Itoa(m.RepeatedKnowledgeReads), "resumed": strconv.FormatBool(m.Resumed),
	}
	if m.NativeRequests != nil {
		attrs["native_requests"] = strconv.Itoa(*m.NativeRequests)
	}
	attrs["injected_bootstrap_bytes"] = strconv.Itoa(m.InjectedBootstrapBytes)
	attrs["prompt_bytes"] = strconv.Itoa(m.PhasePromptBytes)
	attrs["context_fingerprint"] = tc.fingerprint
	if simulated {
		attrs["simulated"] = "true"
	}
	s.mu.Lock()
	objective := e.view.ObjectiveID
	for _, run := range e.view.Runs {
		if run.TurnID == turnID {
			maps.Copy(attrs, runIdentity(run))
		}
	}
	s.mu.Unlock()
	if turns, err := s.runtime.ListTurns(ctx, objective, 1000); err == nil {
		for _, record := range turns {
			if record.TurnID != turnID {
				continue
			}
			for _, u := range record.Usage {
				granularity := usageGranularityTurn
				if u.Coverage == observability.UsageCoveragePartial {
					granularity = usageGranularityPartial
				}
				model := trace.Start(turn, "MODEL", "model.usage", observability.SourceNativeHarness,
					"model:"+turnKey+":"+u.Model, map[string]string{
						"provider": providerKey(u.Provider), "model": modelKey(u.Model), "granularity": granularity,
						"simulated": strconv.FormatBool(simulated),
					})
				usage := observability.SpanUsage{
					Provider:            providerKey(u.Provider),
					Model:               modelKey(u.Model),
					UncachedInputTokens: u.UncachedInput,
					CacheReadTokens:     u.CacheRead,
					CacheCreationTokens: u.CacheWrite,
					OutputTokens:        u.Output,
					ReasoningTokens:     u.Reasoning,
				}
				if simulated {
					usage.Provider = observability.ProviderAgentMock
				} else if u.CostUSD != nil {
					micro := int64(math.Round(*u.CostUSD * 1e6))
					usage.CostMicroUSD, usage.CostKind = &micro, observability.CostKindEstimated
				}
				trace.Usage(model, usage)
				model.End(observability.SpanStatusSucceeded, nil)
			}
		}
	}
	for k, v := range requests.finish(m.Resumed) {
		attrs[k] = v
	}
	if meter.Dedup() == agent.DedupPartial {
		attrs["native_id_dedup"] = agent.DedupPartial
	}
	turn.End(spanState, attrs)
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
	if tool.RequestOrdinal > 0 || tool.StartObserved {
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

func providerKey(value string) string {
	if value = strings.ToUpper(strings.TrimSpace(value)); value != "" && len(value) <= 64 {
		return value
	}
	return "UNKNOWN"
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

func (s *Service) traceDelivery(e *execution) {
	trace := e.trace
	if trace == nil {
		return
	}
	parent := e.span
	if parent == nil {
		parent = trace.Root()
	}
	span := trace.Start(parent, "DELIVERY", "code.deliver", observability.SourceAeRuntime, "", nil)
	for _, r := range e.view.Repositories {
		if r.SnapshotCommit == "" {
			continue
		}
		short := r.SnapshotCommit
		if len(short) > 12 {
			short = short[:12]
		}
		trace.Delivery(span, observability.ArtifactKindCommit, r.Name+"@"+short)
		if r.Delivery != "" {
			trace.Delivery(span, observability.ArtifactKindCheck, r.Name+" delivery "+string(r.Delivery))
		}
	}
	span.End(observability.SpanStatusSucceeded, nil)
}

func (s *Service) traceRunEnd(e *execution, err error) {
	trace := e.trace
	if trace == nil {
		return
	}
	attrs := map[string]string{"phase": string(e.view.Phase)}
	for k, v := range errorAttributes(err) {
		attrs[k] = v
	}
	if e.view.Cause != "" {
		attrs["cause"] = string(e.view.Cause)
	}
	status := spanStatus(err)
	if e.view.Phase == workflowapi.PhaseStopped {
		status = observability.SpanStatusStopped
	}
	e.runSpan.End(status, attrs)
	e.runSpan, e.span = nil, nil
	switch e.view.Phase {
	case workflowapi.PhaseFailed:
		trace.Finish(observability.TraceStatusFailed)
	case workflowapi.PhaseStopped:
		trace.Finish(observability.TraceStatusStopped)
	case workflowapi.PhaseInterrupted:
		trace.Finish(observability.TraceStatusInterrupted)
	}
}

func (s *Service) traceAccepted(e *execution) {
	trace := s.traceAttemptLocked(e)
	if trace == nil {
		return
	}
	s.traceDelivery(e)
	trace.Finish(observability.TraceStatusSucceeded)
}

func (s *Service) traceAgentContext(e *execution, build *tracing.Span, p *participant, snap runtimeapi.ExecutionContextPreview) {
	trace := e.trace
	if trace == nil || build == nil {
		return
	}
	span := trace.Start(build, "CONTEXT", "context.agent", observability.SourceAeRuntime, "context:"+string(p.duty),
		map[string]string{"duty": strings.ToUpper(string(p.duty)), "role": identifierOr(p.profile.Role, "unknown")})
	traceContext(trace, span, snap, agent.ContextMetrics{BootstrapBytes: len(snap.EffectiveInstructions)}, false)
	span.End(observability.SpanStatusSucceeded, nil)
}

func runIdentity(run workflowapi.Run) map[string]string {
	return map[string]string{
		"requested_model":   identifierOr(run.RequestedModel, "default"),
		"effective_model":   identifierOr(run.EffectiveModel, "UNAVAILABLE"),
		"model_check":       identifierOr(run.ModelCheck, agent.ModelUnavailable),
		"configured_effort": identifierOr(run.ConfiguredEffort, "default"),
		"requested_effort":  identifierOr(run.RequestedEffort, "default"),
		"effective_effort":  identifierOr(run.EffectiveEffort, "UNAVAILABLE"),
		"effort_check":      identifierOr(run.EffortCheck, agent.ModelUnavailable),
	}
}

func identifierOr(value, fallback string) string {
	if clean := modelKey(value); clean != "unknown" {
		return clean
	}
	return fallback
}

func (s *Service) TraceResolver(ctx context.Context) tracing.Resolver {
	return func(t observability.Trace) (observability.TraceStatus, bool) {
		view, err := s.Get(ctx, t.IssueUID)
		if err != nil || view.Phase == "" {
			return "", false
		}
		if view.Phase == workflowapi.PhaseQuarantined {
			return "", false
		}
		if view.Attempt > t.Attempt {
			return observability.TraceStatusStopped, true
		}
		switch view.Phase {
		case workflowapi.PhaseInReview:
			return "", false
		case workflowapi.PhaseAccepted:
			return observability.TraceStatusSucceeded, true
		case workflowapi.PhaseFailed:
			return observability.TraceStatusFailed, true
		case workflowapi.PhaseStopped:
			return observability.TraceStatusStopped, true
		default:
			return observability.TraceStatusInterrupted, true
		}
	}
}

const (
	budgetStatusEnabled       = "ENABLED"
	budgetStatusDisabled      = "DISABLED"
	budgetStatusUnavailable   = "SETTINGS_UNAVAILABLE"
	budgetStatusNotConfigured = "NOT_CONFIGURED"
)

func (s *Service) traceBudget(ctx context.Context, trace *tracing.Attempt) {
	if trace == nil {
		return
	}
	status, enforcement, limit := s.budgetPolicy(ctx)
	trace.Budget("start", limit, nil, observability.CoverageStatusUnavailable)
	attributes := map[string]string{"status": status, "enforcement": enforcement, "limit_micro_usd": "none"}
	if limit != nil {
		attributes["limit_micro_usd"] = strconv.FormatInt(*limit, 10)
	}
	trace.Root().Event(budget.EventPolicy, attributes)
}

func newPromptPart(key, reason, text string) promptPart {
	sum := sha256.Sum256([]byte(text))
	return promptPart{key: key, reason: reason, bytes: int64(len(text)), sha256: hex.EncodeToString(sum[:])}
}

func contextFingerprint(instructions, prompt string) string {
	sum := sha256.Sum256([]byte(instructions + "\x00" + prompt))
	return hex.EncodeToString(sum[:16])
}

func traceTurnContext(trace *tracing.Attempt, span *tracing.Span, m agent.ContextMetrics, tc turnContext, snap runtimeapi.ExecutionContextPreview) {
	if trace == nil {
		return
	}
	bootstrap := int64(m.BootstrapBytes)
	tokens := (bootstrap + 3) / 4
	action, reason := observability.ContextActionInjected, "new native session: role, standards, project and issue context injected once"
	if m.Resumed {
		action, reason = observability.ContextActionReused, "compatible native session resumed: bootstrap not resent into the conversation (a new Claude process re-applies it to its system prompt, which adds no history)"
	}
	component := observability.ContextComponent{
		ComponentKey:    "bootstrap",
		Kind:            "BOOTSTRAP",
		Action:          action,
		ContentBytes:    &bootstrap,
		EstimatedTokens: &tokens,
		SelectionReason: reason,
	}
	trace.Context(span, component)
	for _, id := range snap.LoadedDocuments {
		component := observability.ContextComponent{
			ComponentKey:    id,
			Kind:            "KNOWLEDGE",
			Action:          action,
			LoadPolicy:      "BOOTSTRAP",
			SelectionReason: reason,
		}
		trace.Context(span, component)
	}
	for _, part := range tc.parts {
		size, estimate := part.bytes, (part.bytes+3)/4
		component := observability.ContextComponent{
			ComponentKey:    part.key,
			Kind:            "PROMPT",
			Action:          observability.ContextActionInjected,
			ContentSHA256:   part.sha256,
			ContentBytes:    &size,
			EstimatedTokens: &estimate,
			SelectionReason: part.reason,
		}
		trace.Context(span, component)
	}
}

func (s *Service) budgetPolicy(ctx context.Context) (string, string, *int64) {
	if s.settings == nil {
		return budgetStatusNotConfigured, "NONE", nil
	}
	settings, err := s.settings(ctx)
	if err != nil {
		return budgetStatusUnavailable, "UNKNOWN", nil
	}
	if settings.BudgetCents <= 0 {
		return budgetStatusDisabled, string(settings.Enforcement()), nil
	}
	limit := budget.Limit(settings)
	return budgetStatusEnabled, string(settings.Enforcement()), &limit
}
