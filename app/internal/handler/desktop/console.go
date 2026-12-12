package desktop

import (
	"context"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	record "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/model"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
)

type HarnessConsole struct {
	session           *Session
	service           *chat.Service
	currentRepository func(context.Context) (string, error)
	resolveRepository func(context.Context, string) (string, error)
}

func NewHarnessConsole(
	session *Session,
	service *chat.Service,
	currentRepository func(context.Context) (string, error),
	resolveRepository func(context.Context, string) (string, error),
) *HarnessConsole {
	return &HarnessConsole{
		session:           session,
		service:           service,
		currentRepository: currentRepository,
		resolveRepository: resolveRepository,
	}
}

func (h *HarnessConsole) BrowseRepository() (string, error) {
	ctx, err := h.session.get()
	if err != nil {
		return "", err
	}
	return runtime.OpenDirectoryDialog(ctx, runtime.OpenDialogOptions{Title: "Choose local repository"})
}

func (h *HarnessConsole) CurrentRepository() string {
	ctx, err := h.session.get()
	if err != nil {
		return ""
	}
	path, err := h.currentRepository(ctx)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(path)
}

func (h *HarnessConsole) RunPrompt(name, path, dir, prompt string) chat.Result {
	return h.prompt(chat.Prompt{Harness: name, BinaryPath: path, Directory: dir, Text: prompt})
}

func (h *HarnessConsole) prompt(input chat.Prompt) chat.Result {
	ctx, err := h.session.get()
	if err != nil {
		return chat.Result{Error: err.Error()}
	}
	return h.service.RunPrompt(ctx, input, chatEvents(ctx))
}

func (h *HarnessConsole) StopPrompt(name string) {
	h.service.StopPrompt(name)
}

func (h *HarnessConsole) OpenTerminal(name, path, dir string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	if err := h.service.OpenTerminal(ctx, name, path, dir); err != nil {
		if reason := erp.Public(err); reason != erp.Internal {
			return reason
		}
		return erp.TerminalFailed
	}
	return nil
}

// RunAgentContextChat sends one message to a Team agent and stores both sides.
func (h *HarnessConsole) RunAgentContextChat(name, path, model, projectID, author string, request knowledge.KnowledgeContextRequest, prompt string) chat.Result {
	ctx, err := h.session.get()
	if err != nil {
		return chat.Result{Error: err.Error()}
	}
	input := chat.AgentPrompt{
		Harness:    name,
		BinaryPath: path,
		Model:      model,
		ProjectID:  projectID,
		Author:     author,
		Knowledge:  request,
		Text:       prompt,
	}
	return h.service.RunAgentPrompt(ctx, input, chatEvents(ctx))
}

// ChatHistory returns the stored conversation of an agent or harness console.
func (h *HarnessConsole) ChatHistory(key record.Key) (record.Conversation, error) {
	ctx, err := h.session.get()
	if err != nil {
		return record.Conversation{}, err
	}
	return h.service.Conversation(ctx, key)
}

// ChatUsage totals the usage of Director Chat replies, apart from issue spend.
func (h *HarnessConsole) ChatUsage() (record.UsageSummary, error) {
	ctx, err := h.session.get()
	if err != nil {
		return record.UsageSummary{}, err
	}
	return h.service.Usage(ctx)
}

// RecordChatNote stores an exchange the application answered itself.
func (h *HarnessConsole) RecordChatNote(key record.Key, prompt, reply string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.Note(ctx, key, prompt, reply)
}

// SaveChatRepository stores a conversation's working directory.
func (h *HarnessConsole) SaveChatRepository(key record.Key, directory string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.ChooseRepository(ctx, key, directory)
}

func chatEvents(ctx context.Context) chat.Events {
	return chat.Events{
		Chat: func(name, kind, body string) {
			runtime.EventsEmit(ctx, "native-chat", map[string]string{"name": name, "kind": kind, "body": body})
		},
		Knowledge: func(event knowledge.KnowledgeTraceEvent) {
			runtime.EventsEmit(ctx, "native-knowledge", event)
		},
	}
}
