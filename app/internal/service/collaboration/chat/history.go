package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"

	model "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"
)

const (
	historyTimeout  = 10 * time.Second
	maxStoredBytes  = 1 << 20
	maxStoredBlocks = 500
	directorAuthor  = "You"
)

// History stores conversations. It is the only record of them.
type History interface {
	ChatConversation(context.Context, chatapi.Key) (chatapi.Conversation, error)
	// ChatRecollection is ChatConversation without tool output and with each
	// text cut to a number of characters.
	ChatRecollection(ctx context.Context, key chatapi.Key, bodyLimit int) (chatapi.Conversation, error)
	AppendChatMessages(context.Context, chatapi.Key, ...chatapi.Message) error
	SaveChatSession(context.Context, chatapi.Key, json.RawMessage) error
	SaveChatRepository(context.Context, chatapi.Key, string) error
	// ChatUsage totals the stored usage of Director Chat replies.
	ChatUsage(context.Context) (chatapi.UsageSummary, error)
}

// UseHistory installs the store once it is open. Prompts are refused before.
func (h *Service) UseHistory(history History) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = history
}

// UsePreferences installs the role preference store Working turns read, so
// an agent's Chat launches with the same explicit skill exclusions. Without
// one every native default is inherited.
func (h *Service) UsePreferences(read chatapi.RolePreferences) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.preferences = read
}

func (h *Service) store(key chatapi.Key) (History, error) {
	if !key.Valid() {
		return nil, erp.InvalidArgument
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.history == nil {
		return nil, erp.NotReady
	}
	return h.history, nil
}

// Conversation returns one stored conversation.
func (h *Service) Conversation(ctx context.Context, key chatapi.Key) (chatapi.Conversation, error) {
	history, err := h.store(key)
	if err != nil {
		return chatapi.Conversation{}, err
	}
	conversation, err := history.ChatConversation(ctx, key)
	if err != nil {
		h.log.Error(err, "read chat history")
		return chatapi.Conversation{}, erp.Internal
	}
	return conversation, nil
}

// Note stores an exchange the application answered itself, such as /help.
func (h *Service) Note(ctx context.Context, key chatapi.Key, prompt, reply string) error {
	history, err := h.store(key)
	if err != nil {
		return err
	}
	if strings.TrimSpace(prompt) == "" || len(prompt) > nativePromptLimit || len(reply) > maxStoredBytes {
		return erp.InvalidArgument
	}
	question := chatapi.Message{
		Role:   model.Director,
		Author: directorAuthor,
		Body:   prompt,
	}
	answer := chatapi.Message{
		Role:   model.System,
		Author: "System",
		Body:   reply,
	}
	if err := history.AppendChatMessages(ctx, key, question, answer); err != nil {
		h.log.Error(err, "save chat note")
		return erp.Internal
	}
	return nil
}

// ChooseRepository stores the working directory of a conversation.
func (h *Service) ChooseRepository(ctx context.Context, key chatapi.Key, directory string) error {
	history, err := h.store(key)
	if err != nil {
		return err
	}
	if len(directory) > 4096 {
		return erp.InvalidArgument
	}
	if err := history.SaveChatRepository(ctx, key, directory); err != nil {
		h.log.Error(err, "save chat repository")
		return erp.Internal
	}
	return nil
}

// recorded runs one native prompt between its two history writes: the
// Director's message before anything starts, and the reply however the run
// ends, including a stop or a failure. An agent's run receives the conversation
// as stored before this prompt; a console prompt is independent and gets none.
func (h *Service) recorded(ctx context.Context, key chatapi.Key, author, prompt string, events chatapi.Events,
	run func(chatapi.Events, chatapi.Conversation) runResult) chatapi.Result {
	history, err := h.store(key)
	if err != nil {
		return chatapi.Result{Error: "Chat history is unavailable"}
	}
	write := func(work func(context.Context) error) error {
		// A stopped run still has to be saved.
		writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), historyTimeout)
		defer cancel()
		return work(writeCtx)
	}
	var earlier chatapi.Conversation
	if key.AgentID != "" {
		// A failed read only costs the agent its memory, so the prompt still runs.
		if earlier, err = history.ChatRecollection(ctx, key, maxRecapMessageBytes+1); err != nil {
			h.log.Error(err, "read chat history for recap")
		}
	}
	question := chatapi.Message{
		Role:   model.Director,
		Author: directorAuthor,
		Body:   prompt,
	}
	if err := write(func(ctx context.Context) error { return history.AppendChatMessages(ctx, key, question) }); err != nil {
		h.log.Error(err, "save chat prompt")
		return chatapi.Result{Error: "The message could not be saved, so it was not sent"}
	}

	transcript := &transcript{}
	forward := events.Chat
	events.Chat = func(name, kind, body string) {
		transcript.add(kind, body)
		if forward != nil {
			forward(name, kind, body)
		}
	}
	result := run(events, earlier)
	stopped := ctx.Err() != nil

	reply := chatapi.Message{
		Role:   model.Agent,
		Author: author,
		Body:   bounded(result.Output),
		Blocks: transcript.blocks,
		Error:  result.Error,
		Usage:  replyUsage(result),
	}
	err = write(func(ctx context.Context) error {
		if err := history.AppendChatMessages(ctx, key, reply); err != nil {
			return err
		}
		if result.SessionID == "" {
			return nil
		}
		// A resumed session that fails on its own is not resumed again.
		if result.SessionResumed && result.Error != "" && ctx.Err() == nil && !stopped {
			return history.SaveChatSession(ctx, key, json.RawMessage("{}"))
		}
		report := sessionReport{
			SessionID:  result.SessionID,
			Scope:      result.scope,
			Commands:   result.Commands,
			ACPUsage:   result.ACPUsage,
			ACPContext: result.ACPContext,
		}
		session, err := json.Marshal(report)
		if err != nil {
			return err
		}
		return history.SaveChatSession(ctx, key, session)
	})
	if err != nil {
		h.log.Error(err, "save chat reply")
		result.Error = errors.Join(errors.New("the reply could not be saved"), errorOf(result.Error)).Error()
	}
	return result.Result
}

func errorOf(message string) error {
	if message == "" {
		return nil
	}
	return errors.New(message)
}

func bounded(text string) string {
	if len(text) <= maxStoredBytes {
		return text
	}
	return strings.ToValidUTF8(text[:maxStoredBytes], "") + "…"
}

// transcript assembles the reply blocks from the same events the view renders.
type transcript struct {
	blocks []model.Block
	size   int
	text   strings.Builder // consecutive deltas in the trailing text block
}

func (t *transcript) add(kind, body string) {
	if kind == "text" {
		if t.size+len(body) > maxStoredBytes {
			return
		}
		n := len(t.blocks)
		if n == 0 || t.blocks[n-1].Kind != "text" {
			if n == maxStoredBlocks {
				return
			}
			t.text.Reset()
			t.blocks = append(t.blocks, model.Block{Kind: "text"})
		}
		t.size += len(body)
		t.text.WriteString(body)
		t.blocks[len(t.blocks)-1].Text = t.text.String()
		return
	}
	if kind != "tool" {
		return
	}
	var tool model.Block
	if err := json.Unmarshal([]byte(body), &tool); err != nil || tool.ID == "" {
		return
	}
	tool.Kind = "tool"
	for i := range t.blocks {
		if t.blocks[i].Kind == "tool" && t.blocks[i].ID == tool.ID {
			if tool.Label == "" {
				tool.Label = t.blocks[i].Label
			}
			t.blocks[i] = tool
			return
		}
	}
	t.append(tool)
}

func (t *transcript) append(block model.Block) {
	if len(t.blocks) < maxStoredBlocks {
		t.blocks = append(t.blocks, block)
	}
}

// Usage totals the usage of Director Chat replies, apart from issue spend.
func (h *Service) Usage(ctx context.Context) (chatapi.UsageSummary, error) {
	h.mu.Lock()
	history := h.history
	h.mu.Unlock()
	if history == nil {
		return chatapi.UsageSummary{}, erp.Internal
	}
	summary, err := history.ChatUsage(ctx)
	if err != nil {
		h.log.Error(err, "total chat usage")
		return chatapi.UsageSummary{}, erp.Internal
	}
	return summary, nil
}

// replyUsage is what the harness reported for a reply, nil when it reported
// nothing. A count the harness did not send stays nil: it is never zero.
func replyUsage(result runResult) *chatapi.Usage {
	if result.harness != "CLAUDE" && result.harness != "CODEX" {
		return nil
	}
	usage := &chatapi.Usage{Provider: result.harness, SessionReused: result.SessionReused}
	reported := false
	count := func(value int) *int64 {
		converted := int64(value)
		return &converted
	}
	optional := func(value *int) *int64 {
		if value == nil {
			return nil
		}
		return count(*value)
	}
	switch {
	case result.ACPUsage != nil || result.ACPContext != nil:
		if u := result.ACPUsage; u != nil && (u.InputTokens != 0 || u.OutputTokens != 0 || u.TotalTokens != 0) {
			usage.Input, usage.Output = count(u.InputTokens), count(u.OutputTokens)
			usage.CacheRead, usage.CacheWrite = optional(u.CachedReadTokens), optional(u.CachedWriteTokens)
			reported = true
		}
		if c := result.ACPContext; c != nil && c.Cost != nil && c.Cost.Currency == "USD" && c.Cost.Amount >= 0 {
			cost := c.Cost.Amount
			usage.SessionCost = &cost
			reported = true
		}
	}
	if !reported {
		return nil
	}
	return usage
}
