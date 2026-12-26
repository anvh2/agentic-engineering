package chat

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	maxTitleRunes  = 80
	autoTitleRunes = 48
	untitled       = "New conversation"
)

var errArchived = erp.Invalidf("this conversation is archived; restore it to continue")

// Conversations lists the direct conversations of one agent in a project
// scope, most recently active first. Archived ones are included and marked.
func (h *service) Conversations(ctx context.Context, key api.ChatKey) ([]api.ConversationSummary, error) {
	logger := h.log.WithName("Chat.Conversations")
	history, err := h.agentStore(key)
	if err != nil {
		return nil, err
	}
	rows, err := history.AgentConversations(ctx, key.AgentID, projectOf(key))
	if err != nil {
		logger.Error(err, "Store.AgentConversations")
		return nil, erp.Internal
	}
	list := make([]api.ConversationSummary, 0, len(rows))
	for _, row := range rows {
		list = append(list, summarize(key, row))
	}
	return list, nil
}

// NewConversation starts a direct conversation. An active conversation that
// has no message yet is returned instead of a second empty one.
func (h *service) NewConversation(ctx context.Context, key api.ChatKey) (api.ConversationSummary, error) {
	logger := h.log.WithName("Chat.NewConversation")
	key.ConversationID = 0
	history, err := h.agentStore(key)
	if err != nil {
		return api.ConversationSummary{}, err
	}
	h.metadataMu.Lock()
	defer h.metadataMu.Unlock()
	rows, err := history.AgentConversations(ctx, key.AgentID, projectOf(key))
	if err != nil {
		logger.Error(err, "Store.AgentConversations")
		return api.ConversationSummary{}, erp.Internal
	}
	for _, row := range rows {
		if row.Messages == 0 && row.Metadata.ArchivedAt == nil {
			return summarize(key, row), nil
		}
	}
	created, err := history.CreateConversation(ctx, conversationOf(key))
	if errors.Is(err, store.ErrMissing) {
		return api.ConversationSummary{}, erp.Invalidf("unknown agent or project")
	}
	if err != nil {
		logger.Error(err, "Store.CreateConversation")
		return api.ConversationSummary{}, erp.Internal
	}
	return summarize(key, api.ConversationRow{Conversation: created}), nil
}

// RenameConversation sets a title the Owner chose. It is kept when the first
// prompt would otherwise name the conversation.
func (h *service) RenameConversation(ctx context.Context, key api.ChatKey, title string) error {
	// A title is one line of text: a control character, a line break included,
	// is refused rather than quietly turned into a space.
	if strings.ContainsFunc(title, unicode.IsControl) {
		return erp.Invalidf("a title is one line of text")
	}
	title = strings.Join(strings.Fields(title), " ")
	if title == "" || utf8.RuneCountInString(title) > maxTitleRunes {
		return erp.Invalidf("a title needs 1 to %d characters", maxTitleRunes)
	}
	return h.changeLifecycle(ctx, key, func(metadata *models.ConversationMetadata) error {
		metadata.Title, metadata.TitleSource = title, models.TitleSourceManual
		return nil
	}, Store.SaveConversationMetadata)
}

// ArchiveConversation makes a conversation read-only and takes it out of the
// active list. A conversation with a turn in flight cannot be archived, nor can
// the primary one of an unfinished objective.
func (h *service) ArchiveConversation(ctx context.Context, key api.ChatKey) error {
	return h.changeLifecycle(ctx, key, func(metadata *models.ConversationMetadata) error {
		if metadata.ArchivedAt == nil {
			now := time.Now().UTC()
			metadata.ArchivedAt = &now
		}
		return nil
	}, Store.ArchiveConversation)
}

// RestoreConversation makes an archived conversation active again.
func (h *service) RestoreConversation(ctx context.Context, key api.ChatKey) error {
	return h.changeLifecycle(ctx, key, func(metadata *models.ConversationMetadata) error {
		metadata.ArchivedAt = nil
		return nil
	}, Store.SaveConversationMetadata)
}

// DeleteConversation permanently removes an idle direct conversation and its
// local history. An explicit ID and matching agent/project are required.
func (h *service) DeleteConversation(ctx context.Context, key api.ChatKey) error {
	if key.ConversationID <= 0 {
		return erp.Invalidf("choose a conversation")
	}
	history, err := h.agentStore(key)
	if err != nil {
		return err
	}
	h.metadataMu.Lock()
	defer h.metadataMu.Unlock()
	conversation, err := h.resolve(ctx, history, key, false)
	if err != nil {
		return err
	}
	// Reserve the ID, rather than only checking busy, to prevent a turn
	// from beginning between the check and the database delete.
	if !h.markBusy(conversation.ID) {
		return erp.Conflictf("a turn is running in this conversation; stop it first")
	}
	defer h.releaseBusy(conversation.ID)
	logger := h.log.WithName("Chat.DeleteConversation")
	err = history.DeleteAgentConversation(ctx, conversation.ID)
	var primary store.PrimaryConversationError
	if errors.As(err, &primary) {
		return errPrimary(primary)
	}
	if err != nil {
		logger.Error(err, "Store.DeleteAgentConversation", "conversation_id", conversation.ID)
		return erp.Internal
	}
	return nil
}

// errPrimary names the objectives that keep a conversation and what to do
// first.
func errPrimary(primary store.PrimaryConversationError) error {
	return erp.Conflictf("this is the primary conversation of %s, which is not finished; give it another conversation first, in its Overview", strings.Join(primary.Objectives, ", "))
}

func (h *service) changeLifecycle(ctx context.Context, key api.ChatKey, change func(*models.ConversationMetadata) error,
	save func(Store, context.Context, int64, models.ConversationMetadata) error) error {
	logger := h.log.WithName("Chat.changeLifecycle")
	if key.ConversationID <= 0 {
		return erp.Invalidf("choose a conversation")
	}
	history, err := h.agentStore(key)
	if err != nil {
		return err
	}
	h.metadataMu.Lock()
	defer h.metadataMu.Unlock()
	conversation, err := h.resolve(ctx, history, key, false)
	if err != nil {
		return err
	}
	if h.isBusy(conversation.ID) {
		return erp.Conflictf("a turn is running in this conversation; stop it first")
	}
	if err := change(&conversation.Metadata); err != nil {
		return err
	}
	err = save(history, ctx, conversation.ID, conversation.Metadata)
	var primary store.PrimaryConversationError
	if errors.As(err, &primary) {
		return errPrimary(primary)
	}
	if err != nil {
		logger.Error(err, "Store.SaveConversationMetadata", "conversation_id", conversation.ID)
		return erp.Internal
	}
	return nil
}

func (h *service) agentStore(key api.ChatKey) (Store, error) {
	if key.AgentID <= 0 || !key.Valid() {
		return nil, erp.Invalidf("unknown conversation")
	}
	return h.store(key)
}

// resolve finds the stored conversation a key names. A direct conversation
// is named by ID, which must belong to the key's agent and project: another
// agent's or project's conversation is never reachable through it. Without an
// ID it is the latest active one, created when create is set and there is none.
func (h *service) resolve(ctx context.Context, history Store, key api.ChatKey, create bool) (models.Conversation, error) {
	wanted := conversationOf(key)
	if key.AgentID == 0 {
		if create {
			return history.EnsureConversation(ctx, wanted)
		}
		return history.Conversation(ctx, wanted.Type, wanted.RefID, wanted.ProjectID)
	}
	if key.ConversationID > 0 {
		found, err := history.ConversationByID(ctx, key.ConversationID)
		if err != nil {
			return found, err
		}
		if found.Type != wanted.Type || found.RefID != wanted.RefID || !sameProject(found.ProjectID, wanted.ProjectID) {
			return models.Conversation{}, store.ErrMissing
		}
		return found, nil
	}
	rows, err := history.AgentConversations(ctx, key.AgentID, wanted.ProjectID)
	if err != nil {
		return models.Conversation{}, err
	}
	for _, row := range rows {
		if row.Metadata.ArchivedAt == nil {
			return row.Conversation, nil
		}
	}
	if create {
		return history.CreateConversation(ctx, wanted)
	}
	return models.Conversation{}, store.ErrMissing
}

func sameProject(a, b *int64) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func projectOf(key api.ChatKey) *int64 {
	if key.ProjectID == 0 {
		return nil
	}
	id := key.ProjectID
	return &id
}

func summarize(key api.ChatKey, row api.ConversationRow) api.ConversationSummary {
	title := row.Metadata.Title
	if title == "" {
		title = titleOf(row.FirstPrompt)
	}
	return api.ConversationSummary{
		ID:        row.ID,
		AgentID:   key.AgentID,
		ProjectID: key.ProjectID,
		Title:     title,
		Archived:  row.Metadata.ArchivedAt != nil,
		Messages:  row.Messages,
		CreatedAt: row.CreatedAt,
		UpdatedAt: row.UpdatedAt,
	}
}

// titleOf names a conversation after its first prompt: the whitespace
// collapsed and the text cut at a word boundary. It never calls a model.
func titleOf(prompt string) string {
	words := strings.Fields(prompt)
	if len(words) == 0 {
		return untitled
	}
	title := strings.Join(words, " ")
	if utf8.RuneCountInString(title) <= autoTitleRunes {
		return title
	}
	cut := string([]rune(title)[:autoTitleRunes])
	if space := strings.LastIndex(cut, " "); space > autoTitleRunes/2 {
		cut = cut[:space]
	}
	return strings.TrimSpace(cut) + "…"
}

func (h *service) markBusy(id int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.busy == nil {
		h.busy = map[int64]bool{}
	}
	if h.busy[id] {
		return false
	}
	h.busy[id] = true
	return true
}

func (h *service) releaseBusy(id int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.busy, id)
}

func (h *service) isBusy(id int64) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.busy[id]
}
