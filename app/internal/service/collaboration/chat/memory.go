package chat

import (
	"fmt"
	"strconv"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	tracerapi "github.com/anvh2/agentic-engineering/app/api/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

const (
	memoryServer = "antra"
	// memoryOpening is for a session whose sandbox can block the CLI.
	memoryOpening = "Your sandbox can block the antra CLI. For this project's documents and the outcomes of finished issues, use the tools search_context and read_context instead.\n"
	memoryKind    = "CONTEXT"
)

// MemoryAccess is how a native session reaches the two read-only tools over
// Project Memory.
type MemoryAccess struct {
	URL   string
	Chats memoryapi.Chats
}

// memoryAccess gives the tools to a Codex conversation of one project. Claude
// uses the CLI, which the read-only sandbox of a Codex chat blocks. A
// conversation over all projects has no project to read.
func memoryAccess(access AgentAccess, req api.ChatAgentPrompt) (MemoryAccess, bool) {
	if access.Memory == nil || req.Harness != models.HarnessCodex || req.ProjectID <= 0 || req.ConversationID <= 0 {
		return MemoryAccess{}, false
	}
	return access.Memory()
}

func (m MemoryAccess) server(conversationID int64) func() (acpclient.MCPServer, func()) {
	return func() (acpclient.MCPServer, func()) {
		token, release := m.Chats.Open(conversationID)
		return acpclient.MCPServer{Name: memoryServer, URL: m.URL, Token: token}, release
	}
}

// addMemory shows what a turn did with Project Memory as one step under the
// turn that holds its searches and reads, as in the trace of an execution.
func addMemory(out *tracerapi.Attempt, turnID string, taken *models.TurnContext, rel func(time.Time) int64) {
	if taken == nil || len(taken.Calls) == 0 {
		return
	}
	step := func(id, parent, name string, start, end time.Time, attributes map[string]string) {
		took := end.Sub(start).Milliseconds()
		out.Spans = append(out.Spans, tracerapi.Span{
			ID:         id,
			ParentID:   parent,
			Name:       name,
			Kind:       memoryKind,
			Status:     statusSucceeded,
			Source:     sourceRuntime,
			StartMS:    rel(start),
			DurationMS: &took,
			Attributes: attributes,
		})
	}
	ended := func(call models.ContextCall) time.Time {
		return call.At.Add(time.Duration(call.DurationUS) * time.Microsecond)
	}
	stage := turnID + "-context"
	step(stage, turnID, "context.discovery", taken.Calls[0].At, ended(taken.Calls[len(taken.Calls)-1]), map[string]string{
		"operation":    "discovery",
		"tool_calls":   strconv.Itoa(len(taken.Calls) + taken.Omitted),
		"result_bytes": strconv.Itoa(taken.Bytes),
		"limit":        strconv.Itoa(taken.Budget),
	})
	for i, call := range taken.Calls {
		id := fmt.Sprintf("%s-%d", stage, i+1)
		attributes := map[string]string{"operation": string(call.Action), "result_bytes": strconv.Itoa(call.Bytes)}
		if call.Note != "" {
			attributes["outcome"] = call.Note
		}
		step(id, stage, "context."+string(call.Action), call.At, ended(call), attributes)
		for n, item := range call.Items {
			for _, state := range item.States(call.Action) {
				size, tokens := int64(state.Bytes), int64(state.Bytes+3)/4
				out.Context = append(out.Context, tracerapi.ContextItem{
					ID:              fmt.Sprintf("%s-%d-%s", id, n+1, state.Action),
					SpanID:          id,
					Key:             item.Ref,
					Kind:            "MEMORY",
					Action:          state.Action,
					LoadPolicy:      state.LoadPolicy,
					Bytes:           &size,
					EstimatedTokens: &tokens,
					Reason:          state.Reason,
					Source:          sourceRuntime,
				})
			}
		}
	}
}
