package chat_test

import (
	"context"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

// sessionACP is an adapter that gives every conversation key its own native
// session and records what each turn was told, so a test can see which
// conversation a prompt, a session and an approval scope belonged to.
type sessionACP struct {
	mu      sync.Mutex
	live    map[string]string
	prompts []acpclient.Prompt
	resumes []string
	hold    chan struct{}
	started chan struct{}
}

func newSessionACP() *sessionACP { return &sessionACP{live: map[string]string{}} }

func (a *sessionACP) Run(ctx context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	a.mu.Lock()
	session, reused := a.live[prompt.Conversation]
	resumed := !reused && prompt.ResumeSessionID != ""
	switch {
	case resumed:
		session = prompt.ResumeSessionID
	case !reused:
		session = fmt.Sprintf("native-%d", len(a.live)+1)
	}
	a.live[prompt.Conversation] = session
	a.prompts = append(a.prompts, prompt)
	a.resumes = append(a.resumes, prompt.ResumeSessionID)
	hold, started := a.hold, a.started
	a.mu.Unlock()
	onStart(acpclient.Start{Reused: reused, Resumed: resumed})
	emit(acpclient.Update{Text: "Done."})
	if hold != nil && strings.Contains(prompt.Text, "HOLD") {
		close(started)
		select {
		case <-hold:
		case <-ctx.Done():
			return acpclient.Result{}, ctx.Err()
		}
	}
	return acpclient.Result{SessionID: session, SessionReused: reused, SessionResumed: resumed, StopReason: "end_turn"}, nil
}

func (a *sessionACP) Close() error { return nil }

func (a *sessionACP) RespondPermission(string, string, string) error {
	return acpclient.ErrApprovalNotPending
}

func (a *sessionACP) RespondDecision(string, string, acpclient.DecisionAnswer) error {
	return acpclient.ErrApprovalNotPending
}

type lifecycle struct {
	t       *testing.T
	ctx     context.Context
	db      *sqlite.Store
	dir     string
	binary  string
	root    string
	agentID int64
	otherID int64
}

func newLifecycle(t *testing.T) *lifecycle {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	l := &lifecycle{t: t, ctx: ctx, db: db, dir: dir, binary: fakeClaude(t), root: knowledgePack(t)}
	l.agentID = saveChatAgent(t, ctx, db)
	roleID, err := db.SaveRole(ctx, models.Role{Name: "Reviewer", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if l.otherID, err = db.SaveAgent(ctx, models.Agent{Username: "liam", Name: "Liam", RoleID: roleID, Status: models.AgentStatusActive, Harness: models.HarnessClaude}); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *lifecycle) service(acp chat.ACP) chat.Service {
	service := chat.New(chat.Config{Timeout: 30 * time.Second, CacheDir: l.dir}, logr.Discard(), acp, knowledge.BuildKnowledgeContext)
	service.UseHistory(l.db)
	l.t.Cleanup(func() { _ = service.Close() })
	return service
}

func (l *lifecycle) ask(service chat.Service, agentID, conversationID int64, text string) chatapi.ChatResult {
	l.t.Helper()
	return service.RunAgentPrompt(l.ctx, chatapi.ChatAgentPrompt{
		Harness: models.HarnessClaude, BinaryPath: l.binary, AgentID: agentID, ConversationID: conversationID, Author: "Agent", Text: text,
		Knowledge: knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: l.root, Role: "Developer"},
	}, chatapi.ChatEvents{})
}

func (l *lifecycle) list(service chat.Service, agentID int64) []chatapi.ConversationSummary {
	l.t.Helper()
	list, err := service.Conversations(l.ctx, chatapi.ChatKey{AgentID: agentID})
	if err != nil {
		l.t.Fatal(err)
	}
	return list
}

func TestDirectConversationsAreStartedTitledRenamedAndArchived(t *testing.T) {
	l := newLifecycle(t)
	service := l.service(newSessionACP())
	agent := chatapi.ChatKey{AgentID: l.agentID}

	first, err := service.NewConversation(l.ctx, agent)
	if err != nil || first.ID == 0 || first.Title != "New conversation" {
		t.Fatalf("first = %+v, %v", first, err)
	}
	if again, err := service.NewConversation(l.ctx, agent); err != nil || again.ID != first.ID {
		t.Fatalf("an empty conversation must be reused, got %+v, %v", again, err)
	}

	long := "Please investigate why the nightly import job keeps failing after the schema migration on staging"
	if result := l.ask(service, l.agentID, first.ID, long); result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	list := l.list(service, l.agentID)
	if len(list) != 1 || list[0].Messages != 2 || !strings.HasSuffix(list[0].Title, "…") || !strings.HasPrefix(long, strings.TrimSuffix(list[0].Title, "…")) {
		t.Fatalf("an automatic title is the start of the first prompt: %+v", list)
	}

	second, err := service.NewConversation(l.ctx, agent)
	if err != nil || second.ID == first.ID {
		t.Fatalf("a conversation with messages needs a new one, got %+v, %v", second, err)
	}
	if err := service.RenameConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID, ConversationID: second.ID}, "  Staging   import  "); err != nil {
		t.Fatal(err)
	}
	if result := l.ask(service, l.agentID, second.ID, "Something else entirely"); result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	for _, bad := range []string{"", "   ", strings.Repeat("x", 81), "line\nbreak"} {
		if err := service.RenameConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID, ConversationID: second.ID}, bad); err == nil {
			t.Fatalf("title %q must be refused", bad)
		}
	}
	titles := map[int64]string{}
	for _, c := range l.list(service, l.agentID) {
		titles[c.ID] = c.Title
	}
	if titles[second.ID] != "Staging import" {
		t.Fatalf("a manual title must survive later prompts: %+v", titles)
	}

	archived := chatapi.ChatKey{AgentID: l.agentID, ConversationID: first.ID}
	if err := service.ArchiveConversation(l.ctx, archived); err != nil {
		t.Fatal(err)
	}
	if result := l.ask(service, l.agentID, first.ID, "still there?"); !strings.Contains(result.Error, "archived") {
		t.Fatalf("an archived conversation is read-only: %+v", result)
	}
	if err := service.Note(l.ctx, archived, "/help", "text"); err == nil {
		t.Fatal("an archived conversation takes no note")
	}
	if err := service.ChooseRepository(l.ctx, archived, "/tmp/elsewhere"); err == nil {
		t.Fatal("an archived conversation keeps its repository")
	}
	read, err := service.Conversation(l.ctx, archived)
	if err != nil || !read.Archived || len(read.Messages) != 2 || read.ConversationID != first.ID {
		t.Fatalf("an archived conversation is still readable: %+v, %v", read, err)
	}
	latest, err := service.Conversation(l.ctx, agent)
	if err != nil || latest.ConversationID != second.ID {
		t.Fatalf("without an ID the latest active conversation is read: %+v, %v", latest, err)
	}

	if err := service.RestoreConversation(l.ctx, archived); err != nil {
		t.Fatal(err)
	}
	if result := l.ask(service, l.agentID, first.ID, "back again"); result.Error != "" {
		t.Fatalf("a restored conversation continues: %+v", result)
	}
	if read, _ := service.Conversation(l.ctx, archived); read.Archived || len(read.Messages) != 4 {
		t.Fatalf("restored = %+v", read)
	}
}

func TestLifecycleKeepsConversationsApartAndStableAcrossRestarts(t *testing.T) {
	l := newLifecycle(t)
	pool := newSessionACP()
	service := l.service(pool)
	agent := chatapi.ChatKey{AgentID: l.agentID}
	a, _ := service.NewConversation(l.ctx, agent)
	l.ask(service, l.agentID, a.ID, "Remember heron.")
	b, err := service.NewConversation(l.ctx, agent)
	if err != nil || b.ID == a.ID {
		t.Fatalf("b = %+v, %v", b, err)
	}
	l.ask(service, l.agentID, b.ID, "Remember otter.")
	l.ask(service, l.agentID, a.ID, "Which word?")

	if len(pool.prompts) != 3 {
		t.Fatalf("prompts = %d", len(pool.prompts))
	}
	first, second, third := pool.prompts[0], pool.prompts[1], pool.prompts[2]
	if first.Conversation == second.Conversation || first.Conversation != third.Conversation {
		t.Fatalf("every conversation needs its own native session: %q %q %q", first.Conversation, second.Conversation, third.Conversation)
	}
	if first.ApprovalScope == second.ApprovalScope || first.ApprovalScope != third.ApprovalScope {
		t.Fatalf("a decision belongs to one conversation: %q %q", first.ApprovalScope, second.ApprovalScope)
	}
	if first.Directory == second.Directory {
		t.Fatalf("every conversation needs its own working directory: %q", first.Directory)
	}
	if strings.Contains(second.Text, "heron") || strings.Contains(first.Text, "otter") {
		t.Fatal("one conversation's text must not reach another")
	}
	// The live session is sent only the follow-up; the full text, with its
	// recap, is what a session that must start fresh would receive.
	if third.FollowUp != "Which word?" || strings.Contains(third.FollowUp, "heron") || strings.Contains(third.FollowUp, "otter") {
		t.Fatalf("a live session needs no recap: %q", third.FollowUp)
	}
	if strings.Contains(third.Text, "otter") {
		t.Fatalf("another conversation's words must not enter this recap: %q", third.Text)
	}

	restarted := newSessionACP()
	service = l.service(restarted)
	l.ask(service, l.agentID, b.ID, "And now?")
	l.ask(service, l.agentID, a.ID, "And you?")
	if restarted.resumes[0] != "native-2" || restarted.resumes[1] != "native-1" {
		t.Fatalf("each conversation resumes its own native session: %q", restarted.resumes)
	}
	if !strings.Contains(strings.Join([]string{restarted.prompts[0].FollowUp, restarted.prompts[0].Text}, "\n"), "And now?") || strings.Contains(restarted.prompts[0].FollowUp, "heron") {
		t.Fatalf("a resumed conversation is sent only its follow-up: %q", restarted.prompts[0].FollowUp)
	}
}

func TestLifecycleRefusesAConversationOfAnotherAgentOrProject(t *testing.T) {
	l := newLifecycle(t)
	service := l.service(newSessionACP())
	mine, _ := service.NewConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID})

	foreign := chatapi.ChatKey{AgentID: l.otherID, ConversationID: mine.ID}
	if _, err := service.Conversation(l.ctx, foreign); err == nil {
		t.Fatal("another agent must not read the conversation")
	}
	if result := l.ask(service, l.otherID, mine.ID, "hi"); result.Error == "" {
		t.Fatal("another agent must not write the conversation")
	}
	for name, err := range map[string]error{
		"rename":  service.RenameConversation(l.ctx, foreign, "stolen"),
		"archive": service.ArchiveConversation(l.ctx, foreign),
		"restore": service.RestoreConversation(l.ctx, foreign),
		"delete":  service.DeleteConversation(l.ctx, foreign),
		"note":    service.Note(l.ctx, foreign, "/help", "text"),
	} {
		if err == nil {
			t.Fatalf("%s through another agent must be refused", name)
		}
	}
	otherProject := chatapi.ChatKey{AgentID: l.agentID, ProjectID: 999, ConversationID: mine.ID}
	if _, err := service.Conversation(l.ctx, otherProject); err == nil {
		t.Fatal("another project's scope must not reach the conversation")
	}
	if err := service.DeleteConversation(l.ctx, otherProject); err == nil {
		t.Fatal("another project must not delete the conversation")
	}
	if err := service.DeleteConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID}); err == nil {
		t.Fatal("deletion needs an explicit conversation ID")
	}
	if err := service.RenameConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID}, "no id"); err == nil {
		t.Fatal("a lifecycle change needs a conversation")
	}
	if err := service.RespondPermission(l.ctx, chatapi.ChatKey{AgentID: l.agentID, ConversationID: mine.ID}, "x", "y"); err == nil {
		t.Fatal("no request is pending")
	}
	if list := l.list(service, l.otherID); len(list) != 0 {
		t.Fatalf("another agent's list must not show it: %+v", list)
	}
	if got := l.list(service, l.agentID); len(got) != 1 || got[0].Title != "stolen" && got[0].Title != "New conversation" {
		t.Fatalf("list = %+v", got)
	}
}

func TestAConversationWithARunningTurnCannotBeArchived(t *testing.T) {
	l := newLifecycle(t)
	pool := newSessionACP()
	pool.hold, pool.started = make(chan struct{}), make(chan struct{})
	service := l.service(pool)
	c, _ := service.NewConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID})

	done := make(chan chatapi.ChatResult, 1)
	go func() { done <- l.ask(service, l.agentID, c.ID, "HOLD this") }()
	select {
	case <-pool.started:
	case <-l.ctx.Done():
		t.Fatal("the turn never started")
	}
	key := chatapi.ChatKey{AgentID: l.agentID, ConversationID: c.ID}
	if err := service.ArchiveConversation(l.ctx, key); err == nil {
		t.Fatal("a running conversation must not be archived")
	}
	if err := service.DeleteConversation(l.ctx, key); err == nil {
		t.Fatal("a running conversation must not be deleted")
	}
	if result := l.ask(service, l.agentID, c.ID, "second"); !strings.Contains(result.Error, "already running") && !strings.Contains(strings.ToLower(result.Error), "busy") {
		t.Fatalf("a second turn in the same conversation must wait: %+v", result)
	}
	close(pool.hold)
	if result := <-done; result.Error != "" {
		t.Fatalf("result = %+v", result)
	}
	if err := service.ArchiveConversation(l.ctx, key); err != nil {
		t.Fatalf("an idle conversation can be archived: %v", err)
	}
}

func TestLegacyConversationIsTheLatestActiveOne(t *testing.T) {
	l := newLifecycle(t)
	service := l.service(newSessionACP())
	// A prompt without a conversation ID, as before this lifecycle existed,
	// starts the agent's first conversation and continues it afterwards.
	l.ask(service, l.agentID, 0, "first")
	l.ask(service, l.agentID, 0, "second")
	list := l.list(service, l.agentID)
	if len(list) != 1 || list[0].Messages != 4 {
		t.Fatalf("list = %+v", list)
	}
	if err := service.ArchiveConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID, ConversationID: list[0].ID}); err != nil {
		t.Fatal(err)
	}
	l.ask(service, l.agentID, 0, "after archive")
	if list := l.list(service, l.agentID); len(list) != 2 {
		t.Fatalf("an archived conversation is not continued without its ID: %+v", list)
	}
}

func TestDeleteArchivedConversationRemovesHistoryNotOtherConversations(t *testing.T) {
	l := newLifecycle(t)
	service := l.service(newSessionACP())
	first, err := service.NewConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID})
	if err != nil {
		t.Fatal(err)
	}
	key := chatapi.ChatKey{AgentID: l.agentID, ConversationID: first.ID}
	if err := service.Note(l.ctx, key, "/help", "help"); err != nil {
		t.Fatal(err)
	}
	second, err := service.NewConversation(l.ctx, chatapi.ChatKey{AgentID: l.agentID})
	if err != nil || second.ID == first.ID {
		t.Fatalf("second = %+v, %v", second, err)
	}
	if err := service.ArchiveConversation(l.ctx, key); err != nil {
		t.Fatal(err)
	}
	if err := service.DeleteConversation(l.ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Conversation(l.ctx, key); err == nil {
		t.Fatal("deleted conversation must not be readable")
	}
	if messages, err := l.db.ChatMessages(l.ctx, first.ID, 100); err != nil || len(messages) != 0 {
		t.Fatalf("deleted messages = %+v, %v", messages, err)
	}
	if list := l.list(service, l.agentID); len(list) != 1 || list[0].ID != second.ID {
		t.Fatalf("remaining conversations = %+v", list)
	}
	if result := l.ask(service, l.agentID, first.ID, "do not recreate"); result.Error == "" {
		t.Fatal("a deleted conversation must not start a native turn")
	}
}
