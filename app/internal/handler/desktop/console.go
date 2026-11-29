package desktop

import (
	"context"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/models/apperr"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"github.com/anvh2/agentic-engineering/app/internal/service/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
)

type HarnessConsole struct {
	session           *Session
	service           *chat.Service
	currentRepository func(context.Context) (string, error)
}

func NewHarnessConsole(session *Session, service *chat.Service, currentRepository func(context.Context) (string, error)) *HarnessConsole {
	return &HarnessConsole{session: session, service: service, currentRepository: currentRepository}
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

func (h *HarnessConsole) RunIssuePrompt(name, path, dir, key, prompt string) chat.Result {
	if strings.TrimSpace(key) == "" {
		return chat.Result{Error: "issue repository and key required"}
	}
	input := chat.Prompt{
		Harness:    name,
		BinaryPath: path,
		Directory:  dir,
		IssueKey:   key,
		Text:       prompt,
	}
	return h.prompt(input)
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
		return apperr.TerminalFailed
	}
	return nil
}

func (h *HarnessConsole) RunAgentContextTest(name, path, model string, request knowledge.KnowledgeContextRequest, prompt string) chat.Result {
	return h.agentPrompt(name, path, model, "", request, prompt)
}

func (h *HarnessConsole) RunAgentContextChat(name, path, model, conversationKey string, request knowledge.KnowledgeContextRequest, prompt string) chat.Result {
	if strings.TrimSpace(conversationKey) == "" {
		return chat.Result{Error: "conversation key required"}
	}
	return h.agentPrompt(name, path, model, conversationKey, request, prompt)
}

func (h *HarnessConsole) agentPrompt(name, path, model, conversationKey string, request knowledge.KnowledgeContextRequest, prompt string) chat.Result {
	ctx, err := h.session.get()
	if err != nil {
		return chat.Result{Error: err.Error()}
	}
	input := chat.AgentPrompt{
		Harness:      name,
		BinaryPath:   path,
		Model:        model,
		Conversation: conversationKey,
		Knowledge:    request,
		Text:         prompt,
	}
	return h.service.RunAgentPrompt(ctx, input, chatEvents(ctx))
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
