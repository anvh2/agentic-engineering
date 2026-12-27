package workflow

import (
	"slices"
	"strconv"
	"strings"
	"time"

	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	contextSpanKind       = "CONTEXT"
	contextKindMemory     = "MEMORY"
	contextKindRepository = "REPOSITORY"
	// maxTracedRepositoryCalls bounds the antra repo commands kept per turn.
	maxTracedRepositoryCalls = 100
)

// traceListed records the manifest entries that the prompt named. Their text
// was not sent, and its size is not known here.
func traceListed(t *turnObservation) {
	for _, entry := range t.listed {
		component := observability.ContextComponent{
			ComponentKey:    entryRef(entry),
			Kind:            contextKindMemory,
			Action:          observability.ContextActionAvailable,
			LoadPolicy:      "ON_DEMAND",
			SelectionReason: entry.Status + ": listed in the issue's context",
		}
		if entry.Kind == models.ContextKindCode {
			component.Kind, component.SelectionReason = contextKindRepository, "code: listed in the issue's context"
		}
		t.trace.Context(t.span, component)
	}
}

// discoveryStep is one call of the context discovery stage: a call of a
// context tool or a command of antra repo.
type discoveryStep struct {
	key        string
	action     string
	at         time.Time
	took       time.Duration
	status     observability.SpanStatus
	attributes map[string]string
	components []observability.ContextComponent
}

// traceDiscovery records how the turn found its context as one step that
// holds the calls of the context tools and of antra repo, in time order. They
// are neither turns nor model calls. Searches with the harness's own tools
// stay in the tool list, which cannot tell their purpose.
func traceDiscovery(t *turnObservation, turnID int64, taken *models.TurnContext) {
	if t.trace == nil || turnID == 0 {
		return
	}
	steps := repositorySteps(t.requests.repository)
	attributes := map[string]string{"operation": "discovery"}
	calls, size := len(steps), 0
	for _, tool := range t.requests.repository {
		size += int(tool.ResultBytes)
	}
	if taken != nil && len(taken.Calls) > 0 {
		steps = append(steps, memorySteps(taken)...)
		calls, size = calls+len(taken.Calls)+taken.Omitted, size+taken.Bytes
		attributes["limit"] = strconv.Itoa(taken.Budget)
	}
	if len(steps) == 0 {
		return
	}
	attributes["tool_calls"], attributes["result_bytes"] = strconv.Itoa(calls), strconv.Itoa(size)
	slices.SortStableFunc(steps, func(a, b discoveryStep) int { return a.at.Compare(b.at) })
	started, ended := steps[0].at, steps[0].at
	for _, step := range steps {
		if end := step.at.Add(step.took); end.After(ended) {
			ended = end
		}
	}
	key := "context:" + strconv.FormatInt(turnID, 10)
	stage := t.trace.Past(t.span, contextSpanKind, "context.discovery", key, started, ended.Sub(started), observability.SpanStatusSucceeded, attributes)
	for _, step := range steps {
		span := t.trace.Past(stage, contextSpanKind, "context."+step.action, key+":"+step.key, step.at, step.took, step.status, step.attributes)
		for _, component := range step.components {
			t.trace.Context(span, component)
		}
	}
}

// memorySteps are the calls of the context tools.
func memorySteps(taken *models.TurnContext) []discoveryStep {
	steps := make([]discoveryStep, 0, len(taken.Calls))
	for i, call := range taken.Calls {
		step := discoveryStep{
			key:        strconv.Itoa(i),
			action:     string(call.Action),
			at:         call.At,
			took:       time.Duration(call.DurationUS) * time.Microsecond,
			status:     observability.SpanStatusSucceeded,
			attributes: map[string]string{"operation": string(call.Action), "result_bytes": strconv.Itoa(call.Bytes)},
		}
		if call.Note != "" {
			step.attributes["outcome"] = call.Note
		}
		for _, item := range call.Items {
			for _, state := range item.States(call.Action) {
				size, tokens := int64(state.Bytes), int64(state.Bytes+3)/4
				step.components = append(step.components, observability.ContextComponent{
					ComponentKey:    item.Ref,
					Kind:            contextKindMemory,
					Action:          observability.ContextAction(state.Action),
					LoadPolicy:      state.LoadPolicy,
					ContentBytes:    &size,
					EstimatedTokens: &tokens,
					SelectionReason: state.Reason,
				})
			}
		}
		steps = append(steps, step)
	}
	return steps
}

// repositorySteps are the commands of antra repo. The output reached the
// model as a tool result, so it is retrieved text with a known size. A
// command without a result has no size.
func repositorySteps(tools []agent.ToolRecord) []discoveryStep {
	steps := make([]discoveryStep, 0, len(tools))
	for _, tool := range tools {
		action, _, _ := strings.Cut(tool.Repository, ".")
		step := discoveryStep{
			key:        "repo:" + tool.ID,
			action:     action,
			at:         tool.CalledAt,
			took:       tool.Latency,
			status:     observability.SpanStatusSucceeded,
			attributes: map[string]string{"operation": tool.Repository, "tool_use_id": identifierOr(tool.ID, "unknown")},
		}
		component := observability.ContextComponent{
			ComponentKey:    "repo:" + tool.Repository,
			Kind:            contextKindRepository,
			Action:          observability.ContextActionRetrieved,
			LoadPolicy:      "ON_DEMAND",
			SelectionReason: "output of the command",
		}
		if tool.Completed {
			size, tokens := tool.ResultBytes, (tool.ResultBytes+3)/4
			component.ContentBytes, component.EstimatedTokens = &size, &tokens
			step.attributes["result_bytes"] = strconv.FormatInt(size, 10)
		}
		if !tool.Completed {
			step.status, step.attributes["outcome"] = observability.SpanStatusUnavailable, "no_result"
		}
		if tool.IsError {
			step.status, step.attributes["outcome"] = observability.SpanStatusFailed, "failed"
		}
		if tool.Completed && !tool.IsError {
			step.components = []observability.ContextComponent{component}
		}
		if tool.Timed() && tool.Completed {
			step.attributes["latency_ms"] = strconv.FormatInt(tool.Latency.Milliseconds(), 10)
		}
		steps = append(steps, step)
	}
	return steps
}
