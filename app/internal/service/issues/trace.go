package issues

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/observability"
	"github.com/anvh2/agentic-engineering/app/internal/service/tracing"
)

// Tracing is observation only. SQLite remains authoritative for lifecycle and
// budgets, every call here is non-blocking, and a nil recorder disables it.

// traceAttempt returns the attempt's trace, creating it on first use.
// s.mu must not be held.
func (s *Service) traceAttempt(e *execution) *tracing.Attempt {
	if s.tracer == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.traceAttemptLocked(e)
}

// traceAttemptLocked is traceAttempt for callers holding s.mu.
func (s *Service) traceAttemptLocked(e *execution) *tracing.Attempt {
	if s.tracer == nil {
		return nil
	}
	if e.trace == nil && e.uid != "" {
		e.trace = s.tracer.Begin(tracing.AttemptInfo{
			ProjectUID: e.request.ProjectID, IssueUID: e.request.IssueID, ExecutionUID: e.uid,
			Attempt: e.view.Attempt, Name: e.view.IssueKey + " " + e.request.Title,
		})
		e.trace.Configuration(configurationFingerprint(e), configurationMetadata(e))
	}
	return e.trace
}

// configurationMetadata records what the Director configured and which build
// ran it. The effective model is only known from native evidence, so it is
// recorded per turn from usage, never here.
func configurationMetadata(e *execution) map[string]string {
	build := buildinfo.Current()
	return map[string]string{
		"harness":          strings.ToUpper(e.assignee.profile.Harness),
		"role":             strings.ToUpper(e.assignee.profile.Role),
		"assignee_model":   e.assignee.model,
		"reviewer_harness": strings.ToUpper(e.reviewer.profile.Harness),
		"reviewer_model":   e.reviewer.model,
		"app_revision":     build.Revision,
		"app_dirty":        strconv.FormatBool(build.Dirty),
		"app_vcs_known":    strconv.FormatBool(build.Known),
	}
}

func configurationFingerprint(e *execution) string {
	return fmt.Sprintf("%x", tracing.Fingerprint(
		e.assignee.profile.ID, e.assignee.profile.Harness, e.assignee.model,
		e.reviewer.profile.ID, e.reviewer.profile.Harness, e.reviewer.model,
		string(e.request.WorkspacePolicy), string(e.request.CommitPolicy),
		strconv.Itoa(len(e.request.Repositories))))
}

// startStep opens a child of the current step (or the run) and makes it the
// parent of what follows. Callers pair it with endStep.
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
	if failure := preflightFailure(err); failure != nil {
		// Event names are text, not identifiers: they carry what the
		// attributes cannot, already sanitized and bounded.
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

// errorAttributes carries stable identifiers, never the error text, which may
// hold paths or tool output. A preflight failure adds the failed phase, the
// requirement and the repository.
func errorAttributes(err error) map[string]string {
	if err == nil {
		return nil
	}
	if isCancellation(err) {
		return map[string]string{"error_code": "CANCELED"}
	}
	if failure := preflightFailure(err); failure != nil {
		attributes := map[string]string{
			"error_code": failure.Code, "failed_phase": preflightPhase, "requirement": failure.Key,
		}
		if failure.Repository != "" {
			attributes["repository"] = identifier(failure.Repository)
		}
		return attributes
	}
	return map[string]string{"error_code": "FAILED"}
}

// traceContext records the selection, injection and availability evidence of
// one agent's context for the span that consumed it.
func traceContext(trace *tracing.Attempt, span *tracing.Span, snap ExecutionContextPreview, m agent.ContextMetrics, bootstrapKnown bool) []string {
	if trace == nil {
		return nil
	}
	var components []string
	for _, id := range snap.LoadedDocuments {
		components = append(components, trace.Context(span, observability.ContextComponent{
			ComponentKey: id, Kind: "KNOWLEDGE", Action: observability.ContextActionInjected, LoadPolicy: "BOOTSTRAP",
			Version: sanitizeVersion(snap.KnowledgeVersion), SelectionReason: "bootstrap document selected for the role and task",
		}))
	}
	for _, id := range snap.AvailableDocuments {
		if slices.Contains(snap.LoadedDocuments, id) {
			continue
		}
		components = append(components, trace.Context(span, observability.ContextComponent{
			ComponentKey: id, Kind: "KNOWLEDGE", Action: observability.ContextActionAvailable, LoadPolicy: "ON_DEMAND",
			Version: sanitizeVersion(snap.KnowledgeVersion),
		}))
	}
	if !bootstrapKnown {
		// The planned context is only selected here. Whether a turn injects or
		// reuses it is known once its session is new or resumed, and is recorded
		// on that turn (traceTurnContext), so the same bytes are never counted twice.
		size := int64(m.BootstrapBytes)
		trace.Context(span, observability.ContextComponent{
			ComponentKey: "bootstrap", Kind: "BOOTSTRAP", Action: observability.ContextActionSelected, ContentBytes: &size,
			SelectionReason: "planned role, standards, project and issue context; injection is recorded per turn",
		})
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

// traceTurnOutcome records measured context counters on the turn and, when the
// harness reported usage, one MODEL span per model with that usage.
func (s *Service) traceTurnOutcome(ctx context.Context, e *execution, trace *tracing.Attempt, turn, knowledge *tracing.Span, turnKey, turnID string,
	agentSnapshot, phase string, simulated bool, started time.Time, meter *agent.ContextMeter, ledger *agent.RequestLedger, state string, tc turnContext) {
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
	traceTurnContext(trace, turn, m, tc)
	for id := range meter.Reads() {
		trace.KnowledgeAccess(turnUID, trace.Context(knowledge, observability.ContextComponent{
			ComponentKey: id, Kind: "KNOWLEDGE", Action: observability.ContextActionRetrieved, LoadPolicy: "ON_DEMAND",
			SelectionReason: "read by the agent during the turn",
		}))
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
	s.mu.Unlock()
	if turns, err := s.store.ListTurns(ctx, objective, 1000); err == nil {
		for _, record := range turns {
			if record.TurnID != turnID {
				continue
			}
			for _, u := range record.Usage {
				model := trace.Start(turn, "MODEL", "model.usage", observability.SourceNativeHarness,
					"model:"+turnKey+":"+u.Model, map[string]string{
						"provider": providerKey(u.Provider), "model": modelKey(u.Model), "granularity": "turn_total",
						"simulated": strconv.FormatBool(simulated),
					})
				usage := observability.Usage{
					Provider: providerKey(u.Provider), Model: modelKey(u.Model),
					UncachedInputTokens: u.UncachedInput, CacheReadTokens: u.CacheRead, CacheCreationTokens: u.CacheWrite,
					OutputTokens: u.Output, ReasoningTokens: u.Reasoning,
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
	for k, v := range traceRequests(turn, ledger, m.Resumed) {
		attrs[k] = v
	}
	turn.End(spanState, attrs)
}

// Bounds on what one turn may add as request and tool events.
const maxTracedRequests, maxTracedTools = 300, 300

// traceRequests records each native model request and tool call as an event
// under the turn, and returns turn-level attributes that summarize them. Token
// counts and sizes are OBSERVED from the native stream; the cache state and
// prompt growth are DERIVED from them. The events carry no usage records: the
// usage ledger is fed only by the turn totals, so nothing is counted twice. A
// harness whose stream exposes no per-request data (Codex exec) yields
// granularity UNAVAILABLE instead of an empty-looking zero.
func traceRequests(turn *tracing.Span, ledger *agent.RequestLedger, resumed bool) map[string]string {
	requests, tools := ledger.Requests(), ledger.Tools()
	if len(requests) == 0 {
		return map[string]string{"request_granularity": "UNAVAILABLE"}
	}
	summary := map[string]string{"request_granularity": "REQUEST", "requests_observed": strconv.Itoa(len(requests))}
	var peak int64
	breaks, large := 0, 0
	for i, r := range requests {
		peak = max(peak, r.Prompt)
		if r.CacheState == agent.CacheBreakFull || r.CacheState == agent.CacheBreakPart {
			breaks++
		}
		if i >= maxTracedRequests {
			continue
		}
		turn.Event("model.request", map[string]string{
			"ordinal": strconv.Itoa(r.Ordinal), "message_id": identifierOr(r.MessageID, "unknown"), "model": identifierOr(r.Model, "unknown"),
			"input_tokens": strconv.FormatInt(r.Input, 10), "cache_read_tokens": strconv.FormatInt(r.CacheRead, 10),
			"cache_creation_tokens": strconv.FormatInt(r.CacheWrite, 10), "output_tokens": strconv.FormatInt(r.Output, 10),
			"prompt_tokens": strconv.FormatInt(r.Prompt, 10), "prompt_growth_tokens": strconv.FormatInt(r.Growth, 10),
			"cache_state": r.CacheState, "tool_calls": strconv.Itoa(r.ToolCalls), "evidence": "OBSERVED", "cache_state_evidence": "DERIVED",
		})
	}
	for i, t := range tools {
		if t.Large {
			large++
		}
		if i >= maxTracedTools {
			continue
		}
		turn.Event("tool.call", map[string]string{
			"tool": identifierOr(t.Name, "unknown"), "tool_use_id": identifierOr(t.ID, "unknown"), "request_ordinal": strconv.Itoa(t.RequestOrdinal),
			"completed": strconv.FormatBool(t.Completed), "is_error": strconv.FormatBool(t.IsError),
			"result_bytes": strconv.FormatInt(t.ResultBytes, 10), "result_sha256_8": t.ResultSHA256,
			"large_result": strconv.FormatBool(t.Large), "latency_ms": strconv.FormatInt(t.Latency.Milliseconds(), 10), "evidence": "OBSERVED",
		})
	}
	summary["max_prompt_tokens"] = strconv.FormatInt(peak, 10)
	summary["cache_breaks"] = strconv.Itoa(breaks)
	summary["large_tool_results"] = strconv.Itoa(large)
	summary["first_request_cache_state"] = requests[0].CacheState
	// The pattern the audit confirmed on every resumed turn: the first request
	// of a resumed session reads nothing and rewrites its whole prompt. Recorded
	// as a fact about the turn; its cause is not asserted here.
	summary["resume_cache_cold"] = strconv.FormatBool(resumed && requests[0].CacheState == agent.CacheColdStart && requests[0].CacheWrite > 0)
	if len(requests) > maxTracedRequests || len(tools) > maxTracedTools {
		summary["request_events_truncated"] = "true"
	}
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

// traceVerification records each criterion verdict observed in a review.
func (s *Service) traceVerification(e *execution, results []CriterionResult, approved bool) {
	trace := e.trace
	if trace == nil {
		return
	}
	parent := e.span
	if parent == nil {
		parent = e.runSpan
	}
	span := trace.Start(parent, "VERIFICATION", "acceptance.verify", observability.SourceAeRuntime, "", nil)
	for _, r := range results {
		verdict := observability.AcceptanceVerdictUnverified
		switch r.Status {
		case "PASSED":
			verdict = observability.AcceptanceVerdictPassed
		case "FAILED":
			verdict = observability.AcceptanceVerdictFailed
		}
		trace.Acceptance(span, r.ID, verdict, "")
	}
	status := observability.SpanStatusSucceeded
	if !approved {
		status = observability.SpanStatusFailed
	}
	span.End(status, nil)
}

// traceDelivery records the per-repository delivery assessment.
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

// traceRunEnd closes the run span and finalizes the trace when the attempt
// reached a terminal state. An execution waiting for the Director stays open:
// a later Director comment adds spans to the same attempt. s.mu must be held.
func (s *Service) traceRunEnd(e *execution, err error) {
	trace := e.trace
	if trace == nil {
		return
	}
	attrs := map[string]string{"phase": string(e.view.Phase)}
	for k, v := range errorAttributes(err) {
		attrs[k] = v
	}
	status := spanStatus(err)
	if e.view.Phase == PhaseStopped {
		status = observability.SpanStatusStopped
	}
	e.runSpan.End(status, attrs)
	e.runSpan, e.span = nil, nil
	switch e.view.Phase {
	case PhaseFailed:
		trace.Finish(observability.TraceStatusFailed)
	case PhaseStopped:
		trace.Finish(observability.TraceStatusStopped)
	case PhaseInterrupted:
		trace.Finish(observability.TraceStatusInterrupted)
	}
}

// traceAccepted records delivery and finalizes the attempt. s.mu must be held.
func (s *Service) traceAccepted(e *execution) {
	if e.trace == nil {
		return
	}
	s.traceDelivery(e)
	e.trace.Finish(observability.TraceStatusSucceeded)
}

// traceAgentContext records one participant's selected context under the
// context-building span.
func (s *Service) traceAgentContext(e *execution, build *tracing.Span, p *participant, snap ExecutionContextPreview) {
	trace := e.trace
	if trace == nil || build == nil {
		return
	}
	span := trace.Start(build, "CONTEXT", "context.agent", observability.SourceAeRuntime, "context:"+string(p.duty),
		map[string]string{"duty": strings.ToUpper(string(p.duty)), "role": identifierOr(p.profile.Role, "unknown")})
	traceContext(trace, span, snap, agent.ContextMetrics{BootstrapBytes: len(snap.EffectiveInstructions)}, false)
	span.End(observability.SpanStatusSucceeded, nil)
}

func identifierOr(value, fallback string) string {
	if clean := modelKey(value); clean != "unknown" {
		return clean
	}
	return fallback
}

// TraceResolver tells the tracing pipeline how an attempt left open by an
// earlier process ended, from the authoritative durable state. It leaves
// attempts open when the state is unknown or the Director still owes review.
func (s *Service) TraceResolver(ctx context.Context) tracing.Resolver {
	return func(t observability.Trace) (observability.TraceStatus, bool) {
		view, err := s.Get(ctx, t.IssueUID)
		if err != nil || view.Phase == "" {
			return "", false
		}
		if view.Attempt > t.Attempt {
			return observability.TraceStatusStopped, true
		}
		switch view.Phase {
		case PhaseInReview:
			return "", false
		case PhaseAccepted:
			return observability.TraceStatusSucceeded, true
		case PhaseFailed:
			return observability.TraceStatusFailed, true
		case PhaseStopped:
			return observability.TraceStatusStopped, true
		default:
			return observability.TraceStatusInterrupted, true
		}
	}
}

// traceBudget records the budget in effect when the attempt started. It is a
// historical view; SQLite settings remain the only budget authority and the
// enforcement decisions are made by budgetGate. The known spend is derived at
// read time from usage.
func (s *Service) traceBudget(ctx context.Context, trace *tracing.Attempt) {
	if trace == nil || s.settings == nil {
		return
	}
	settings, err := s.settings(ctx)
	if err != nil || settings.BudgetCents <= 0 {
		return
	}
	limit := settings.BudgetCents * microUSDPerCent
	trace.Budget("start", &limit, nil, observability.CoverageStatusUnavailable)
	// The snapshot has no mode column, so the policy in force is its own event:
	// the Tracer must not guess whether this attempt could have been stopped.
	trace.Root().Event(budgetPolicyEvent, map[string]string{
		"enforcement": settings.Enforcement(), "limit_micro_usd": strconv.FormatInt(limit, 10),
	})
}

// promptPart is one measured piece of a turn's phase prompt. Only its size and
// digest are kept: the text itself is never persisted by the application.
type promptPart struct {
	key, reason string
	bytes       int64
	sha256      string
}

func newPromptPart(key, reason, text string) promptPart {
	sum := sha256.Sum256([]byte(text))
	return promptPart{key: key, reason: reason, bytes: int64(len(text)), sha256: hex.EncodeToString(sum[:])}
}

// turnContext is what the application itself put in front of the native agent.
type turnContext struct {
	parts       []promptPart
	fingerprint string
}

// contextFingerprint identifies the exact effective context of a turn without
// storing it, so a stale or duplicated context can be told from a fresh one.
func contextFingerprint(instructions, prompt string) string {
	sum := sha256.Sum256([]byte(instructions + "\x00" + prompt))
	return hex.EncodeToString(sum[:16])
}

// traceTurnContext records, per turn, what the runtime pushed: the bootstrap
// (injected for a new session, only reused for a resumed compatible one) and
// each part of the phase prompt with its size, digest and token estimate.
// Application-controlled context only: what the native harness adds around
// this is not observable and is never claimed.
func traceTurnContext(trace *tracing.Attempt, span *tracing.Span, m agent.ContextMetrics, tc turnContext) {
	if trace == nil {
		return
	}
	bootstrap := int64(m.BootstrapBytes)
	tokens := (bootstrap + 3) / 4
	action, reason := observability.ContextActionInjected, "new native session: role, standards, project and issue context injected once"
	if m.Resumed {
		action, reason = observability.ContextActionSelected, "compatible native session resumed: bootstrap reused, not resent"
	}
	trace.Context(span, observability.ContextComponent{
		ComponentKey: "bootstrap", Kind: "BOOTSTRAP", Action: action, ContentBytes: &bootstrap, EstimatedTokens: &tokens, SelectionReason: reason,
	})
	for _, part := range tc.parts {
		size, estimate := part.bytes, (part.bytes+3)/4
		trace.Context(span, observability.ContextComponent{
			ComponentKey: part.key, Kind: "PROMPT", Action: observability.ContextActionInjected, ContentSHA256: part.sha256,
			ContentBytes: &size, EstimatedTokens: &estimate, SelectionReason: part.reason,
		})
	}
}
