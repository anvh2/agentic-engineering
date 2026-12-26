package desktop

import (
	"context"
	"strings"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"

	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type HarnessConsole struct {
	session           *Session
	service           chat.Service
	currentRepository func(context.Context) (string, error)
	resolveRepository func(context.Context, string) (string, error)
	git               FolderGit
}

// FolderGit is the Git work the desktop does on a folder the Owner links.
// The composition root supplies it, so this handler stays off the Git layer.
type FolderGit struct {
	Current       func(context.Context) (string, error)
	Resolve       func(context.Context, string) (string, error)
	Initialize    func(context.Context, string) (string, int, []string, error)
	CommitInitial func(context.Context, string, string) (string, error)
	// FirstCommit reports whether a repository still needs its first commit:
	// the files it would record, the secret-looking ones it would leave out.
	FirstCommit func(context.Context, string) (int, []string, bool, error)
}

func NewHarnessConsole(session *Session, service chat.Service, git FolderGit) *HarnessConsole {
	return &HarnessConsole{
		session:           session,
		service:           service,
		currentRepository: git.Current,
		resolveRepository: git.Resolve,
		git:               git,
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

func (h *HarnessConsole) RunPrompt(name, path, dir, prompt string) collaborationapi.ChatResult {
	return h.prompt(collaborationapi.ChatPrompt{Harness: models.Harness(name), BinaryPath: path, Directory: dir, Text: prompt})
}

func (h *HarnessConsole) prompt(input collaborationapi.ChatPrompt) collaborationapi.ChatResult {
	ctx, err := h.session.get()
	if err != nil {
		return collaborationapi.ChatResult{Error: err.Error()}
	}
	return h.service.RunPrompt(ctx, input, chatEvents(ctx))
}

// RespondPermission answers a live permission request raised by the agent in
// the conversation identified by key. The option must be one the adapter
// offered for that request.
func (h *HarnessConsole) RespondPermission(key collaborationapi.ChatKey, requestID, optionID string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.RespondPermission(ctx, key, requestID, optionID)
}

// RespondDecision answers a live form the agent asked in the conversation
// identified by key. The answer must fit the form the agent sent.
func (h *HarnessConsole) RespondDecision(key collaborationapi.ChatKey, requestID string, answer collaborationapi.DecisionAnswer) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.RespondDecision(ctx, key, requestID, answer)
}

func (h *HarnessConsole) StopPrompt(name string) {
	h.service.StopPrompt(models.Harness(name))
}

// StopChat stops the turn running in the conversation key names, and no other.
func (h *HarnessConsole) StopChat(key collaborationapi.ChatKey) {
	h.service.StopChat(key)
}

// ChatCapacity is the number of chat turns that may run at once.
func (h *HarnessConsole) ChatCapacity() int {
	return h.service.Capacity()
}

func (h *HarnessConsole) OpenTerminal(name, path, dir string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	err = h.service.OpenTerminal(ctx, models.Harness(name), path, dir)
	if err == nil {
		return nil
	}
	if reason := erp.Public(err); reason != erp.Internal {
		return reason
	}
	return erp.TerminalFailed
}

func (h *HarnessConsole) RunAgentContextChat(name, path, model string, agentID, projectID, conversationID int64, author string, request knowledgeapi.KnowledgeContextRequest, prompt string, attachments []collaborationapi.ChatAttachment, followUp *models.MessageFollowUp) collaborationapi.ChatResult {
	ctx, err := h.session.get()
	if err != nil {
		return collaborationapi.ChatResult{Error: err.Error()}
	}
	input := collaborationapi.ChatAgentPrompt{
		Harness:    models.Harness(name),
		BinaryPath: path,
		Model:      model,
		AgentID:    agentID,
		ProjectID:  projectID,
		Author:     author,

		ConversationID: conversationID,
		Knowledge:      request,
		Text:           prompt,
		Attachments:    attachments,
		FollowUp:       followUp,
	}
	return h.service.RunAgentPrompt(ctx, input, chatEvents(ctx))
}

// AskAgentSide answers a side question (/btw) about a direct conversation
// in a one-shot session; inProgress is the running turn's output so far.
// Nothing is stored and the conversation's session is not touched.
func (h *HarnessConsole) AskAgentSide(name, path, model string, agentID, projectID, conversationID int64, author string, request knowledgeapi.KnowledgeContextRequest, question, inProgress string) collaborationapi.ChatResult {
	ctx, err := h.session.get()
	if err != nil {
		return collaborationapi.ChatResult{Error: err.Error()}
	}
	input := collaborationapi.ChatAgentPrompt{
		Harness:        models.Harness(name),
		BinaryPath:     path,
		Model:          model,
		AgentID:        agentID,
		ProjectID:      projectID,
		ConversationID: conversationID,
		Author:         author,
		Knowledge:      request,
		Text:           question,
	}
	return h.service.AskSide(ctx, input, inProgress)
}

// SteerAgentChat sends a message into the turn running in a direct
// conversation. It fails when no turn runs there or the agent cannot take
// it, and the composer then sends the message when the turn ends.
func (h *HarnessConsole) SteerAgentChat(key collaborationapi.ChatKey, prompt string, attachments []collaborationapi.ChatAttachment, followUp *models.MessageFollowUp) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.SteerAgentPrompt(ctx, key, prompt, attachments, followUp)
}

func (h *HarnessConsole) ChatHistory(key collaborationapi.ChatKey) (collaborationapi.ChatConversation, error) {
	ctx, err := h.session.get()
	if err != nil {
		return collaborationapi.ChatConversation{}, err
	}
	return h.service.Conversation(ctx, key)
}

// ChatConversations lists an agent's direct conversations in a project scope.
func (h *HarnessConsole) ChatConversations(key collaborationapi.ChatKey) ([]collaborationapi.ConversationSummary, error) {
	ctx, err := h.session.get()
	if err != nil {
		return nil, err
	}
	return h.service.Conversations(ctx, key)
}

// NewChatConversation starts a direct conversation, or returns the active one
// that has no message yet.
func (h *HarnessConsole) NewChatConversation(key collaborationapi.ChatKey) (collaborationapi.ConversationSummary, error) {
	ctx, err := h.session.get()
	if err != nil {
		return collaborationapi.ConversationSummary{}, err
	}
	return h.service.NewConversation(ctx, key)
}

func (h *HarnessConsole) RenameChatConversation(key collaborationapi.ChatKey, title string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.RenameConversation(ctx, key, title)
}

func (h *HarnessConsole) ArchiveChatConversation(key collaborationapi.ChatKey) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.ArchiveConversation(ctx, key)
}

func (h *HarnessConsole) RestoreChatConversation(key collaborationapi.ChatKey) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.RestoreConversation(ctx, key)
}

func (h *HarnessConsole) DeleteChatConversation(key collaborationapi.ChatKey) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.DeleteConversation(ctx, key)
}

func (h *HarnessConsole) ChatUsage() (collaborationapi.ChatUsageSummary, error) {
	ctx, err := h.session.get()
	if err != nil {
		return collaborationapi.ChatUsageSummary{}, err
	}
	return h.service.Usage(ctx)
}

func (h *HarnessConsole) RecordChatNote(key collaborationapi.ChatKey, prompt, reply string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.Note(ctx, key, prompt, reply)
}

func (h *HarnessConsole) SaveChatRepository(key collaborationapi.ChatKey, directory string) error {
	ctx, err := h.session.get()
	if err != nil {
		return err
	}
	return h.service.ChooseRepository(ctx, key, directory)
}

func chatEvents(ctx context.Context) collaborationapi.ChatEvents {
	return collaborationapi.ChatEvents{
		Turn: func(key collaborationapi.ChatKey, name, kind, body string) {
			runtime.EventsEmit(ctx, "native-chat", map[string]any{"name": name, "kind": kind, "body": body, "key": key})
		},
		Knowledge: func(event knowledgeapi.KnowledgeTraceEvent) {
			runtime.EventsEmit(ctx, "native-knowledge", event)
		},
	}
}
