package chat

import (
	"context"
	"fmt"
	"strings"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// maxSideProgressBytes bounds the running turn's output a side question
// carries.
const maxSideProgressBytes = 4000

const sideInstructions = "This is a side question (/btw) from the Director about the conversation below. " +
	"Answer it briefly from that conversation and what you already know. Do not use tools, read or edit files, or run commands. " +
	"Your answer is shown to the Director only; it is not added to the conversation and the work in progress continues without it.\n"

// AskSide answers a side question about a direct conversation, as the
// native /btw does: in a one-shot session of its own, from a recap of the
// conversation and, while a turn runs, its output so far. It never holds the
// harness or the conversation, so it runs while the agent works, and nothing
// is stored. The session asks no one for permission: a request is refused.
func (h *service) AskSide(ctx context.Context, req api.ChatAgentPrompt, inProgress string) api.ChatResult {
	question := strings.TrimSpace(req.Text)
	if question == "" || len(question) > nativePromptLimit {
		return api.ChatResult{Error: "Ask a question after /btw."}
	}
	key := api.ChatKey{AgentID: req.AgentID, ProjectID: req.ProjectID, ConversationID: req.ConversationID}
	history, err := h.store(key)
	if err != nil || key.AgentID == 0 {
		return api.ChatResult{Error: "unknown conversation"}
	}
	ctx, cancel := h.turnContext(ctx)
	defer cancel(nil)
	if !h.addSide(&cancel) {
		return api.ChatResult{Error: "chat is closed"}
	}
	defer h.dropSide(&cancel)

	var messages []models.Message
	if req.ConversationID > 0 {
		found, err := h.resolve(ctx, history, key, false)
		if err != nil {
			return h.failure(erp.Invalidf("unknown conversation"), "read the conversation")
		}
		conversation, err := h.load(ctx, history, key, found)
		if err != nil {
			return h.failure(err, "read the conversation")
		}
		messages = conversation.Messages
	}
	launch, err := h.launch(ctx, req.Harness, req.Knowledge.Role)
	if err != nil {
		return h.failure(err, "resolve the role's launch configuration")
	}
	params := runParams{
		ChatPrompt: api.ChatPrompt{Harness: req.Harness, BinaryPath: req.BinaryPath, Directory: req.Knowledge.RepositoryDir, Text: sidePrompt(question, req.Author, messages, inProgress)},
		launch:     launch,
		model:      req.Model,
	}
	// No conversation key: the session is one-shot and closed after the
	// answer. No events: the answer must not stream into the running turn.
	return h.runHarness(ctx, params, nil)
}

// sidePrompt is what the side session is sent: the rules, a recap of the
// conversation, the running turn's output so far, then the question.
func sidePrompt(question, author string, messages []models.Message, inProgress string) string {
	var prompt strings.Builder
	prompt.WriteString(sideInstructions)
	if body, _ := recapBody(messages, author); body != "" {
		prompt.WriteString("\n--- Conversation ---\n" + body)
	}
	if progress := strings.TrimSpace(inProgress); progress != "" {
		if len(progress) > maxSideProgressBytes {
			progress = "…" + strings.ToValidUTF8(progress[len(progress)-maxSideProgressBytes:], "")
		}
		fmt.Fprintf(&prompt, "\n--- %s's turn in progress (output so far) ---\n%s\n", author, progress)
	}
	prompt.WriteString("\n--- Side question ---\n" + question)
	return prompt.String()
}

func (h *service) addSide(cancel *func(error)) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	if h.sides == nil {
		h.sides = map[*func(error)]struct{}{}
	}
	h.sides[cancel] = struct{}{}
	h.runs.Add(1)
	return true
}

func (h *service) dropSide(cancel *func(error)) {
	h.mu.Lock()
	delete(h.sides, cancel)
	h.mu.Unlock()
	h.runs.Done()
}
