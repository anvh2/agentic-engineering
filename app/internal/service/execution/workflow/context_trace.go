package workflow

import (
	"fmt"
	"strconv"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	observability "github.com/anvh2/agentic-engineering/app/api/observability"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	contextSpanKind       = "CONTEXT"
	contextKindMemory     = "MEMORY"
	contextKindRepository = "REPOSITORY"
	loadPolicyDiscovery   = "DISCOVERY"
)

// contextComponents maps one text of a search or read to the tracer's
// actions. A search discovers a text (SELECTED). A read retrieves it
// (RETRIEVED) and supplies what it returned (INJECTED), which can be a part
// of it or nothing. None of them says that the model used the text.
func contextComponents(action models.ContextAction, item models.ContextItem) []observability.ContextComponent {
	whole := int64(item.Bytes)
	component := observability.ContextComponent{
		ComponentKey:    item.Ref,
		Kind:            contextKindMemory,
		Action:          observability.ContextActionRetrieved,
		LoadPolicy:      "ON_DEMAND",
		ContentBytes:    &whole,
		SelectionReason: item.Status + ": loaded for a read",
	}
	if action == models.ContextActionSearch {
		component.Action, component.LoadPolicy = observability.ContextActionSelected, loadPolicyDiscovery
		component.SelectionReason = item.Status + ": returned by a search"
		return []observability.ContextComponent{component}
	}
	if item.Supplied == 0 {
		return []observability.ContextComponent{component}
	}
	supplied := component
	size := int64(item.Supplied)
	tokens := (size + 3) / 4
	supplied.Action, supplied.ContentBytes, supplied.EstimatedTokens = observability.ContextActionInjected, &size, &tokens
	supplied.SelectionReason = item.Status + ": returned to the turn"
	if item.Supplied < item.Bytes {
		supplied.SelectionReason = fmt.Sprintf("%s: bytes %d to %d of %d returned to the turn", item.Status, item.Offset, item.Offset+item.Supplied, item.Bytes)
	}
	return []observability.ContextComponent{component, supplied}
}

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

// traceMemory records what the turn did with Project Memory as one step that
// holds its searches and reads. They are neither turns nor model calls.
func traceMemory(t *turnObservation, turn executionapi.Turn) {
	taken := turn.Metadata.Context
	if t.trace == nil || taken == nil || len(taken.Calls) == 0 {
		return
	}
	key := "context:" + strconv.FormatInt(turn.ID, 10)
	first, last := taken.Calls[0], taken.Calls[len(taken.Calls)-1]
	ended := last.At.Add(time.Duration(last.DurationUS) * time.Microsecond)
	stage := t.trace.Past(t.span, contextSpanKind, "context.discovery", key, first.At, ended.Sub(first.At), observability.SpanStatusSucceeded, map[string]string{
		"operation": "discovery", "tool_calls": strconv.Itoa(len(taken.Calls) + taken.Omitted),
		"result_bytes": strconv.Itoa(taken.Bytes), "limit": strconv.Itoa(taken.Budget),
	})
	for i, call := range taken.Calls {
		attributes := map[string]string{"operation": string(call.Action), "result_bytes": strconv.Itoa(call.Bytes)}
		if call.Note != "" {
			attributes["outcome"] = call.Note
		}
		took := time.Duration(call.DurationUS) * time.Microsecond
		step := t.trace.Past(stage, contextSpanKind, "context."+string(call.Action), key+":"+strconv.Itoa(i), call.At, took, observability.SpanStatusSucceeded, attributes)
		for _, item := range call.Items {
			for _, component := range contextComponents(call.Action, item) {
				t.trace.Context(step, component)
			}
		}
	}
}
