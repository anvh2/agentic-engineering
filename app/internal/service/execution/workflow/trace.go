package workflow

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/budget"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
)

const turnSpanKind = "AGENT"

const (
	budgetStatusEnabled     = "ENABLED"
	budgetStatusDisabled    = "DISABLED"
	budgetStatusUnavailable = "SETTINGS_UNAVAILABLE"
)

func (s *service) traceAttemptLocked(e *execution) *tracing.Attempt {
	if s.tracer == nil {
		return nil
	}
	if e.trace == nil {
		e.trace = s.tracer.Begin(tracing.AttemptInfo{
			ProjectID:     e.issue.ProjectID,
			IssueID:       e.row.IssueID,
			AttemptID:     e.attempt.ID,
			AttemptNumber: e.attempt.Number,
			Name:          traceName(e.issue.Key, e.row.Metadata.Request.Title),
		})
		e.trace.Configuration(configurationFingerprint(e), configurationMetadata(e))
	}
	return e.trace
}

func (s *service) traceAttempt(e *execution) *tracing.Attempt {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.traceAttemptLocked(e)
}

func configurationMetadata(e *execution) map[string]string {
	build := buildinfo.Current()
	assignee, reviewer := e.assignee, e.reviewer
	return map[string]string{
		"harness":          identifierOr(string(assignee.agent.Harness), "unknown"),
		"role":             identifierOr(strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(assignee.agent.Role.Name)), " ", "_"), "unknown"),
		"assignee_model":   identifierOr(assignee.model, "default"),
		"assignee_effort":  identifierOr(assignee.agent.Effort, "default"),
		"reviewer_harness": identifierOr(string(reviewer.agent.Harness), "unknown"),
		"reviewer_model":   identifierOr(reviewer.model, "default"),
		"reviewer_effort":  identifierOr(reviewer.agent.Effort, "default"),
		"app_revision":     identifierOr(build.Revision, "unknown"),
		"app_dirty":        strconv.FormatBool(build.Dirty),
		"app_vcs_known":    strconv.FormatBool(build.Known),
	}
}

func configurationFingerprint(e *execution) string {
	assignee, reviewer, request := e.assignee, e.reviewer, e.row.Metadata.Request
	return fmt.Sprintf("%x", tracing.Fingerprint(
		strconv.FormatInt(assignee.agent.ID, 10), string(assignee.agent.Harness), assignee.model,
		strconv.FormatInt(reviewer.agent.ID, 10), string(reviewer.agent.Harness), reviewer.model,
		assignee.agent.Effort, reviewer.agent.Effort,
		string(request.WorkspacePolicy), string(request.CommitPolicy),
		strconv.Itoa(len(e.row.Metadata.Repositories))))
}

func (s *service) traceBudget(ctx context.Context, trace *tracing.Attempt) {
	if trace == nil {
		return
	}
	status, enforcement, limitText := budgetStatusEnabled, "UNKNOWN", "none"
	settings, err := s.desktopSettings(ctx)
	limit := budget.Limit(settings)
	var known *int64
	if err != nil {
		status = budgetStatusUnavailable
	} else {
		enforcement = identifierOr(strings.ToUpper(string(settings.BudgetEnforcement)), "UNKNOWN")
		if limit > 0 {
			known, limitText = &limit, strconv.FormatInt(limit, 10)
		} else {
			status = budgetStatusDisabled
		}
	}
	trace.Budget("start", known, nil, observability.CoverageStatusUnavailable)
	trace.Root().Event(budget.EventPolicy, map[string]string{"status": status, "enforcement": enforcement, "limit_micro_usd": limitText})
}

func (s *service) traceAgentContext(e *execution, build *tracing.Span, m *member, preview exemodels.ContextPreview) {
	trace := s.traceAttempt(e)
	if trace == nil || build == nil {
		return
	}
	span := trace.Start(build, "CONTEXT", "context.agent", observability.SourceAeRuntime, "context:"+string(m.duty),
		map[string]string{"duty": strings.ToUpper(string(m.duty)), "role": identifierOr(m.agent.Role.Name, "unknown")})
	traceContext(trace, span, preview, agent.ContextMetrics{BootstrapBytes: len(preview.EffectiveInstructions)}, false)
	span.End(observability.SpanStatusSucceeded, nil)
}

func traceName(key, title string) string {
	if name := key + " " + title; observability.ValidateText(name) == nil {
		return name
	}
	return key
}

func (s *service) startStep(e *execution, kind, name string, attrs map[string]string) (*tracing.Span, *tracing.Span) {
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

func (s *service) endStep(e *execution, span, parent *tracing.Span, err error) {
	if span == nil {
		return
	}
	if failure := exemodels.AsPreflightError(err); failure != nil {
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
	if failure := exemodels.AsPreflightError(err); failure != nil {
		attributes := map[string]string{"error_code": failure.Code, "failed_phase": exemodels.Phase, "requirement": failure.Key}
		if failure.Repository != "" {
			attributes["repository"] = exemodels.Identifier(failure.Repository)
		}
		return attributes
	}
	return map[string]string{"error_code": "FAILED"}
}

func (s *service) traceRunEnd(e *execution, err error) {
	trace := e.trace
	if trace == nil {
		return
	}
	attrs := map[string]string{"phase": string(e.row.Phase)}
	for k, v := range errorAttributes(err) {
		attrs[k] = v
	}
	if e.row.Metadata.Cause != "" {
		attrs["cause"] = string(e.row.Metadata.Cause)
	}
	status := spanStatus(err)
	if e.row.Phase == models.ExecutionPhaseStopped {
		status = observability.SpanStatusStopped
	}
	e.runSpan.End(status, attrs)
	e.runSpan, e.span = nil, nil
	switch e.row.Phase {
	case models.ExecutionPhaseFailed:
		trace.Finish(observability.TraceStatusFailed)
	case models.ExecutionPhaseStopped:
		trace.Finish(observability.TraceStatusStopped)
	case models.ExecutionPhaseInterrupted:
		trace.Finish(observability.TraceStatusInterrupted)
	}
}

func (s *service) traceAccepted(e *execution) {
	trace := s.traceAttemptLocked(e)
	if trace == nil {
		return
	}
	trace.Finish(observability.TraceStatusSucceeded)
}

func (s *service) TraceResolver(ctx context.Context) tracing.Resolver {
	return func(t observability.Trace) (observability.TraceStatus, bool) {
		s.mu.Lock()
		defer s.mu.Unlock()
		e, err := s.executionLocked(ctx, t.IssueID)
		if err != nil || e == nil {
			return "", false
		}
		if e.attempt.ID != t.AttemptID {
			return observability.TraceStatusStopped, true
		}
		switch e.row.Phase {
		case models.ExecutionPhaseInReview:
			return "", false
		case models.ExecutionPhaseAccepted:
			return observability.TraceStatusSucceeded, true
		case models.ExecutionPhaseFailed:
			return observability.TraceStatusFailed, true
		case models.ExecutionPhaseStopped, models.ExecutionPhaseCancelled:
			return observability.TraceStatusStopped, true
		default:
			return observability.TraceStatusInterrupted, true
		}
	}
}

func identifierOr(value, fallback string) string {
	clean := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' {
			return r
		}
		return '_'
	}, strings.TrimSpace(value))
	if clean == "" {
		return fallback
	}
	return clean
}

func (s *service) turnKey(e *execution) string {
	e.turnSeq++
	return "turn:" + strconv.Itoa(e.attempt.Number) + ":" + strconv.Itoa(e.turnSeq)
}
