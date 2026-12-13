package desktop

import (
	"context"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	chatapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat/api"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/api"

	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/wailsapp/wails/v2/pkg/runtime"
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

func (h *HarnessConsole) RunPrompt(name, path, dir, prompt string) chatapi.Result {
	return h.prompt(chatapi.Prompt{Harness: name, BinaryPath: path, Directory: dir, Text: prompt})
}

func (h *HarnessConsole) prompt(input chatapi.Prompt) chatapi.Result {
	ctx, err := h.session.get()
	if err != nil {
		return chatapi.Result{Error: err.Error()}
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
	err = h.service.OpenTerminal(ctx, name, path, dir)
	if err == nil {
		return nil
	}
	if reason := erp.Public(err); reason != erp.Internal {
		return reason
	}
	return erp.TerminalFailed
}

func (h *HarnessConsole) RunAgentContextChat(name, path, model, projectID, author string, request knowledgeapi.KnowledgeContextRequest, prompt string) chatapi.Result {
	ctx, err := h.session.get()
	if err != nil {
		return chatapi.Result{Error: err.Error()}
	}
	input := chatapi.AgentPrompt{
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

func (h *HarnessConsole) ChatHistory(key chatapi.Key) (chatapi.Conversation, error) {
	ctx, err := h.session.get()
	if err != nil {
		return chatapi.Conversation{}, err
	}
	return h.service.Conversation(ctx, key)
}

func (h *HarnessConsole) ChatUsage() (chatapi.UsageSummary, error) {
	ctx, err := h.session.get()
	if err != nil {
		return chatapi.UsageSummary{}, err
	}
	return h.service.Usage(ctx)
}

func (h *HarnessConsole) RecordChatNote(key chatapi.Key, prompt, reply string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.Note(ctx, key, prompt, reply)
}

func (h *HarnessConsole) SaveChatRepository(key chatapi.Key, directory string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.ChooseRepository(ctx, key, directory)
}

func chatEvents(ctx context.Context) chatapi.Events {
	return chatapi.Events{
		Chat: func(name, kind, body string) {
			runtime.EventsEmit(ctx, "native-chat", map[string]string{"name": name, "kind": kind, "body": body})
		},
		Knowledge: func(event knowledgeapi.KnowledgeTraceEvent) {
			runtime.EventsEmit(ctx, "native-knowledge", event)
		},
	}
}
