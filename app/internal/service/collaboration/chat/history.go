package chat

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	historyTimeout  = 10 * time.Second
	maxStoredBytes  = 1 << 20
	maxStoredBlocks = 500
	maxHistory      = 500
	microUSD        = 1_000_000
)

func (h *service) UseHistory(history Store) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.history = history
}

func (h *service) UsePreferences(read RolePreferences) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.preferences = read
}

func (h *service) UseLaunchSettings(read LaunchSettingsReader) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.settings = read
}

func (h *service) store(key api.ChatKey) (Store, error) {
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

func conversationOf(key api.ChatKey) models.Conversation {
	conversation := models.Conversation{Type: models.ConversationTypeHarness, RefID: string(key.Harness)}
	if key.AgentID != 0 {
		conversation.Type, conversation.RefID = models.ConversationTypeAgent, strconv.FormatInt(key.AgentID, 10)
	}
	if key.ProjectID != 0 {
		projectID := key.ProjectID
		conversation.ProjectID = &projectID
	}
	return conversation
}

func (h *service) Conversation(ctx context.Context, key api.ChatKey) (api.ChatConversation, error) {
	logger := h.log.WithName("Chat.Conversation")
	none := api.ChatConversation{ChatKey: key, Messages: []models.Message{}}
	history, err := h.store(key)
	if err != nil {
		return none, err
	}
	found, err := h.resolve(ctx, history, key, false)
	if errors.Is(err, store.ErrMissing) && key.ConversationID > 0 {
		return none, erp.Invalidf("unknown conversation")
	}
	if errors.Is(err, store.ErrMissing) {
		return none, nil
	}
	if err != nil {
		logger.Error(err, "Store.Conversation")
		return none, erp.Internal
	}
	return h.load(ctx, history, key, found)
}

// load reads a resolved conversation with its stored messages.
func (h *service) load(ctx context.Context, history Store, key api.ChatKey, found models.Conversation) (api.ChatConversation, error) {
	logger := h.log.WithName("Chat.load")
	loaded := api.ChatConversation{ChatKey: key, Messages: []models.Message{}}
	if key.AgentID != 0 {
		loaded.ConversationID = found.ID
	}
	loaded.Title, loaded.Archived = found.Metadata.Title, found.Metadata.ArchivedAt != nil
	loaded.RepositoryDir, loaded.LatestSession = found.Metadata.RepositoryDir, found.Metadata.LatestSession
	messages, err := history.ChatMessages(ctx, found.ID, maxHistory)
	if err != nil {
		logger.Error(err, "Store.ChatMessages", "conversation_id", found.ID)
		return loaded, erp.Internal
	}
	loaded.Messages = append(loaded.Messages, messages...)
	return loaded, nil
}

func (h *service) Note(ctx context.Context, key api.ChatKey, prompt, reply string) error {
	logger := h.log.WithName("Chat.Note")
	history, err := h.store(key)
	if err != nil {
		return err
	}
	if strings.TrimSpace(prompt) == "" || len(prompt) > nativePromptLimit || len(reply) > maxStoredBytes {
		return erp.InvalidArgument
	}
	conversation, err := h.resolve(ctx, history, key, true)
	if errors.Is(err, store.ErrMissing) {
		return erp.Invalidf("unknown conversation")
	}
	if err != nil {
		logger.Error(err, "Store.EnsureConversation")
		return erp.Internal
	}
	if conversation.Metadata.ArchivedAt != nil {
		return errArchived
	}
	answer := api.ChatEntry{Message: models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeSystem, Sender: models.UsernameSystem, Content: reply}}
	if err := history.AppendChatMessages(ctx, conversation.ID, []api.ChatEntry{question(prompt), answer}); err != nil {
		logger.Error(err, "Store.AppendChatMessages", "conversation_id", conversation.ID)
		return erp.Internal
	}
	return nil
}

func (h *service) updateMetadata(ctx context.Context, history Store, key api.ChatKey, change func(*models.ConversationMetadata)) error {
	h.metadataMu.Lock()
	defer h.metadataMu.Unlock()
	conversation, err := h.resolve(ctx, history, key, true)
	if err != nil {
		return err
	}
	if conversation.Metadata.ArchivedAt != nil {
		return errArchived
	}
	change(&conversation.Metadata)
	return history.SaveConversationMetadata(ctx, conversation.ID, conversation.Metadata)
}

func (h *service) ChooseRepository(ctx context.Context, key api.ChatKey, directory string) error {
	logger := h.log.WithName("Chat.ChooseRepository")
	history, err := h.store(key)
	if err != nil {
		return err
	}
	if len(directory) > 4096 {
		return erp.InvalidArgument
	}
	err = h.updateMetadata(ctx, history, key, func(metadata *models.ConversationMetadata) { metadata.RepositoryDir = directory })
	if errors.Is(err, errArchived) || errors.Is(err, store.ErrMissing) {
		return err
	}
	if err != nil {
		logger.Error(err, "Store.SaveConversationMetadata")
		return erp.Internal
	}
	return nil
}

// turnStarter registers the turn of a resolved conversation and returns the
// context that stops it. A nil one runs the turn under the caller's context.
type turnStarter func(ctx context.Context, key api.ChatKey) (context.Context, func(), error)

func (h *service) recorded(ctx context.Context, key api.ChatKey, author, prompt string, meta models.MessageMetadata, events api.ChatEvents, begin turnStarter,
	run func(context.Context, api.ChatEvents, api.ChatConversation) runResult) api.ChatResult {
	logger := h.log.WithName("Chat.recorded")
	history, err := h.store(key)
	if err != nil {
		return api.ChatResult{Error: "Chat history is unavailable"}
	}
	writeCtx := func() (context.Context, context.CancelFunc) {
		return context.WithTimeout(context.WithoutCancel(ctx), historyTimeout)
	}
	saveCtx, cancelSave := writeCtx()
	defer cancelSave()
	conversation, err := h.resolve(saveCtx, history, key, true)
	if errors.Is(err, store.ErrMissing) {
		return api.ChatResult{Error: "This conversation no longer exists. Start a new one."}
	}
	if err != nil {
		logger.Error(err, "resolve the conversation")
		return api.ChatResult{Error: "The message could not be saved, so it was not sent"}
	}
	if key.AgentID != 0 {
		key.ConversationID = conversation.ID
		// A turn holds its conversation: it cannot be archived while it runs,
		// and an archived one is read again now that it is held.
		if !h.markBusy(conversation.ID) {
			return api.ChatResult{Error: "A turn is already running in this conversation"}
		}
		defer h.releaseBusy(conversation.ID)
		if conversation, err = h.resolve(saveCtx, history, key, false); err != nil {
			logger.Error(err, "resolve the held conversation")
			return api.ChatResult{Error: "The message could not be saved, so it was not sent"}
		}
		if conversation.Metadata.ArchivedAt != nil {
			return api.ChatResult{Error: errArchived.Error()}
		}
	}
	if begin != nil {
		// The turn starts only once its conversation is known, and before the
		// message is saved: a turn over the cap leaves no message behind.
		turnCtx, finish, err := begin(ctx, key)
		if err != nil {
			return api.ChatResult{Error: err.Error()}
		}
		defer finish()
		ctx = turnCtx
	}
	var earlier api.ChatConversation
	if key.AgentID != 0 {
		if earlier, err = h.load(ctx, history, key, conversation); err != nil {
			logger.Info("the earlier conversation is not recapped", "error", err.Error())
		}
	}
	err = history.AppendChatMessages(saveCtx, conversation.ID, []api.ChatEntry{questionWith(prompt, meta)})
	if err != nil {
		logger.Error(err, "Store.AppendChatMessages")
		return api.ChatResult{Error: "The message could not be saved, so it was not sent"}
	}
	if key.AgentID != 0 && conversation.Metadata.Title == "" && !strings.HasPrefix(strings.TrimSpace(prompt), "/") {
		err = h.updateMetadata(saveCtx, history, key, func(metadata *models.ConversationMetadata) {
			if metadata.Title == "" {
				metadata.Title, metadata.TitleSource = titleOf(prompt), models.TitleSourceAuto
			}
		})
		if err != nil {
			logger.Info("the conversation is not titled", "error", err.Error())
		}
	}

	transcript := &transcript{}
	forward, turn := events.Chat, events.Turn
	events.Chat = func(name, kind, body string) {
		transcript.add(kind, body)
		if forward != nil {
			forward(name, kind, body)
		}
		if turn != nil {
			turn(key, name, kind, body)
		}
	}
	// The turn's own context: Stop, Close, the time limit and the silence
	// watchdog reach the run through it.
	result := run(ctx, events, earlier)
	stopped := ctx.Err() != nil

	replyCtx, cancelReply := writeCtx()
	defer cancelReply()
	reply := api.ChatEntry{
		Message: models.Message{
			Type:       models.MessageTypeText,
			SenderType: models.SenderTypeAgent,
			Sender:     author,
			Content:    bounded(result.Output),
			Metadata:   models.MessageMetadata{Blocks: transcript.blocks, Error: result.Error, Run: messageRun(result, stopped)},
		},
		Usage: h.replyUsage(replyCtx, history, conversation.ID, result),
	}
	err = history.AppendChatMessages(replyCtx, conversation.ID, []api.ChatEntry{reply})
	if err == nil && result.SessionID != "" {
		var latest *models.LatestSession
		if !result.SessionResumed || result.Error == "" || stopped {
			latest = latestSession(result)
		}
		err = h.updateMetadata(replyCtx, history, key, func(metadata *models.ConversationMetadata) { metadata.LatestSession = latest })
	}
	if err != nil {
		logger.Error(err, "save the chat reply", "conversation_id", conversation.ID)
		result.Error = errors.Join(errors.New("the reply could not be saved"), errorOf(result.Error)).Error()
	}
	return result.ChatResult
}

// messageRun keeps what Antra observed about a turn with its reply. A turn
// that never reached an agent records nothing.
func messageRun(result runResult, stopped bool) *models.MessageRun {
	if result.harness == "" {
		return nil
	}
	run := &models.MessageRun{
		Harness:        result.harness,
		SessionID:      result.SessionID,
		SessionReused:  result.SessionReused,
		SessionResumed: result.SessionResumed,
		Stopped:        stopped,
		PeakContext:    result.PeakContextTokens,
		Memory:         result.memory,
	}
	if result.ACPContext != nil {
		run.ContextUsed, run.ContextSize = int64(result.ACPContext.Used), int64(result.ACPContext.Size)
	}
	return run
}

func latestSession(result runResult) *models.LatestSession {
	latest := &models.LatestSession{SessionID: result.SessionID, Scope: result.scope, Commands: sessionCommands(result.Commands)}
	if result.ACPContext != nil {
		latest.ContextSize, latest.ContextUsed = int64(result.ACPContext.Size), int64(result.ACPContext.Used)
	}
	return latest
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

type transcript struct {
	blocks []models.MessageBlock
	size   int
	text   strings.Builder
}

func (t *transcript) add(kind, body string) {
	if kind == "text" {
		if t.size+len(body) > maxStoredBytes {
			return
		}
		n := len(t.blocks)
		if n == 0 || t.blocks[n-1].Kind != models.MessageBlockKindText {
			if n == maxStoredBlocks {
				return
			}
			t.text.Reset()
			t.blocks = append(t.blocks, models.MessageBlock{Kind: models.MessageBlockKindText})
		}
		t.size += len(body)
		t.text.WriteString(body)
		t.blocks[len(t.blocks)-1].Text = t.text.String()
		return
	}
	switch kind {
	case "permission", "permission-resolved", "decision", "decision-resolved":
		t.approval(kind, body)
		return
	case "tool":
	default:
		return
	}
	var tool models.MessageBlock
	if err := json.Unmarshal([]byte(body), &tool); err != nil || tool.ID == "" {
		return
	}
	tool.Kind = models.MessageBlockKindTool
	tool.Status = models.MessageBlockStatus(strings.ToUpper(string(tool.Status)))
	for i := range t.blocks {
		if t.blocks[i].Kind == models.MessageBlockKindTool && t.blocks[i].ID == tool.ID {
			if tool.Label == "" {
				tool.Label = t.blocks[i].Label
			}
			if tool.Output == "" {
				tool.Output = t.blocks[i].Output
			}
			if tool.Status == "" {
				tool.Status = t.blocks[i].Status
			}
			t.blocks[i] = tool
			return
		}
	}
	t.append(tool)
}

// approval records a permission or Decision card and its outcome, so the
// stored conversation shows what the Owner allowed or answered. A card the
// turn ended without resolving is recorded as unanswered.
func (t *transcript) approval(kind, body string) {
	switch kind {
	case "permission":
		var request acpclient.PermissionRequest
		if json.Unmarshal([]byte(body), &request) != nil || request.ID == "" {
			return
		}
		label := "Permission: " + request.Title
		if request.ToolKind != "" {
			label += " (" + request.ToolKind + ")"
		}
		t.append(models.MessageBlock{
			Kind:   models.MessageBlockKindApproval,
			ID:     "permission:" + request.ID,
			Label:  clip(label),
			Status: models.MessageBlockStatusPending,
			Output: "No answer was recorded.",
		})
	case "decision":
		var request acpclient.DecisionRequest
		if json.Unmarshal([]byte(body), &request) != nil || request.ID == "" {
			return
		}
		title := request.Title
		if title == "" {
			title = request.Message
		}
		label := clip("Decision: " + title)
		if request.Confirm {
			// Antra wrote the text of a confirmation, so all of it is kept:
			// it says exactly what the Owner approved or rejected.
			label = "Approval: " + title + "\n" + request.Message
		}
		t.append(models.MessageBlock{
			Kind:   models.MessageBlockKindApproval,
			ID:     "decision:" + request.ID,
			Label:  label,
			Status: models.MessageBlockStatusPending,
			Output: "No answer was recorded.",
		})
	case "permission-resolved":
		var resolved acpclient.PermissionResolution
		if json.Unmarshal([]byte(body), &resolved) != nil {
			return
		}
		outcome := approvalOutcome(resolved.Outcome)
		if resolved.Outcome == acpclient.ApprovalSelected {
			outcome = permissionChoice(resolved.OptionKind)
		}
		t.resolve("permission:"+resolved.ID, resolved.Outcome == acpclient.ApprovalSelected && !resolved.Rejected(), outcome)
	case "decision-resolved":
		var resolved acpclient.DecisionResolution
		if json.Unmarshal([]byte(body), &resolved) != nil {
			return
		}
		outcome := approvalOutcome(resolved.Outcome)
		accepted := resolved.Approved()
		switch {
		case resolved.Confirm && accepted:
			outcome = "Approved by the Owner."
		case resolved.Confirm && resolved.Action == acpclient.DecisionDecline:
			outcome = "Rejected by the Owner. Nothing was changed."
		case accepted:
			outcome = "The Owner answered the form."
		case resolved.Outcome == acpclient.ApprovalSelected && resolved.Action == acpclient.DecisionDecline:
			outcome = "The Owner declined the form."
		}
		t.resolve("decision:"+resolved.ID, accepted, outcome)
	}
}

func (t *transcript) resolve(id string, accepted bool, outcome string) {
	for i := range t.blocks {
		if t.blocks[i].Kind == models.MessageBlockKindApproval && t.blocks[i].ID == id {
			t.blocks[i].Status = models.MessageBlockStatusFailed
			if accepted {
				t.blocks[i].Status = models.MessageBlockStatusCompleted
			}
			t.blocks[i].Output = outcome
			return
		}
	}
}

func permissionChoice(kind string) string {
	switch kind {
	case acpclient.OptionAllowOnce:
		return "The Owner allowed it once."
	case acpclient.OptionAllowAlways:
		return "The Owner always allowed it."
	case acpclient.OptionRejectOnce:
		return "The Owner declined it."
	case acpclient.OptionRejectAlways:
		return "The Owner always declined it."
	}
	return "The Owner chose an option."
}

func approvalOutcome(outcome string) string {
	switch outcome {
	case acpclient.ApprovalStopped:
		return "The turn was stopped before an answer."
	case acpclient.ApprovalTimedOut:
		return "No answer came in time."
	case acpclient.ApprovalDisconnected:
		return "The agent disconnected before an answer."
	case acpclient.ApprovalUnattended:
		return "Nobody was there to answer."
	}
	return "Ended: " + outcome + "."
}

func clip(text string) string {
	if len(text) <= 300 {
		return text
	}
	return strings.ToValidUTF8(text[:300], "") + "…"
}

func (t *transcript) append(block models.MessageBlock) {
	if len(t.blocks) < maxStoredBlocks {
		t.blocks = append(t.blocks, block)
	}
}

func (h *service) Usage(ctx context.Context) (api.ChatUsageSummary, error) {
	logger := h.log.WithName("Chat.Usage")
	none := api.ChatUsageSummary{Providers: []api.ChatUsageRow{}}
	h.mu.Lock()
	history := h.history
	h.mu.Unlock()
	if history == nil {
		return none, erp.NotReady
	}
	rows, unrecorded, err := history.ChatUsage(ctx)
	if err != nil {
		logger.Error(err, "Store.ChatUsage")
		return none, erp.Internal
	}
	none.Providers, none.Unrecorded = append(none.Providers, rows...), unrecorded
	return none, nil
}

// replyUsage is what one reply spent. Tokens are the prompt response's own
// count for the turn. Cost is reported only as the session's cumulative
// cost, so the reply's share is that total less the total last recorded for
// the same native session. A session that ran before without a recorded
// total (reused or resumed), a total that went down, or a cost not reported
// during this turn leaves the share unknown rather than guessed.
func (h *service) replyUsage(ctx context.Context, history Store, conversationID int64, result runResult) *models.Usage {
	logger := h.log.WithName("Chat.replyUsage")
	usage, cumulative := reportedUsage(result)
	if usage == nil || cumulative == nil {
		return usage
	}
	usage.Metadata.SessionID = result.SessionID
	share := *cumulative
	previous, err := history.LastSessionCost(ctx, conversationID, result.SessionID)
	switch {
	case errors.Is(err, store.ErrMissing):
		if result.SessionReused || result.SessionResumed {
			return usage
		}
	case err != nil:
		logger.Error(err, "Store.LastSessionCost", "conversation_id", conversationID)
		return usage
	case previous > *cumulative:
		return usage
	default:
		share = *cumulative - previous
	}
	// The harness reports Claude Code's API-price estimate, not a bill, so
	// it is an estimate here as on the issue path.
	usage.CostMicroUSD, usage.CostKind = &share, models.UsageCostKindEstimated
	return usage
}

func reportedUsage(result runResult) (*models.Usage, *int64) {
	if result.harness != models.HarnessClaude && result.harness != models.HarnessCodex {
		return nil, nil
	}
	usage := &models.Usage{Harness: result.harness, CostKind: models.UsageCostKindUnknown, Coverage: models.UsageCoverageComplete, NormalizationVersion: agent.NormalizationVersion}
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
	if u := result.ACPUsage; u != nil && (u.InputTokens != 0 || u.OutputTokens != 0 || u.TotalTokens != 0) {
		usage.UncachedInput, usage.Output = count(u.InputTokens), count(u.OutputTokens)
		usage.CacheRead, usage.CacheWrite = optional(u.CachedReadTokens), optional(u.CachedWriteTokens)
		reported = true
	}
	if c := result.ACPContext; c != nil {
		if model, ok := c.Meta["_claude/model"].(string); ok {
			usage.Model = model
		}
	}
	var cumulative *int64
	if c := result.ACPContext; result.ACPCostCurrent && c != nil && c.Cost != nil && c.Cost.Currency == "USD" && c.Cost.Amount >= 0 {
		cost := int64(math.Round(c.Cost.Amount * microUSD))
		cumulative = &cost
		usage.Metadata.Cumulative = &models.UsageCounters{CostMicroUSD: cumulative}
		reported = true
	}
	if !reported {
		return nil, nil
	}
	if peak := result.PeakContextTokens; peak > 0 {
		usage.PeakContext = &peak
	}
	return usage, cumulative
}
