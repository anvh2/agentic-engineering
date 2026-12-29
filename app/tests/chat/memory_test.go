package chat_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/go-logr/logr"
	"github.com/google/uuid"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

// toolACP keeps one native session, as the pool does: it opens the session's
// MCP server once and releases it when the session ends.
type toolACP struct {
	sessionACP
	server  *acpclient.MCPServer
	release func()
	texts   []string
	// work is what the agent does in a turn.
	work func(ctx context.Context, server acpclient.MCPServer) error
}

func (a *toolACP) Run(ctx context.Context, prompt acpclient.Prompt, emit func(acpclient.Update), onStart func(acpclient.Start)) (acpclient.Result, error) {
	if a.server == nil && prompt.Tools != nil {
		server, release := prompt.Tools()
		a.server, a.release = &server, release
	}
	a.texts = append(a.texts, prompt.Text)
	if a.server != nil && a.work != nil {
		if err := a.work(ctx, *a.server); err != nil {
			return acpclient.Result{}, err
		}
	}
	return a.sessionACP.Run(ctx, prompt, emit, onStart)
}

type bearer string

func (b bearer) RoundTrip(request *http.Request) (*http.Response, error) {
	clone := request.Clone(request.Context())
	clone.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(clone)
}

// use calls a tool of the server as the native agent would.
func use(ctx context.Context, server acpclient.MCPServer, tool string, arguments map[string]any) (string, error) {
	client := sdk.NewClient(&sdk.Implementation{Name: "agentmock", Version: "1"}, nil)
	session, err := client.Connect(ctx, &sdk.StreamableClientTransport{
		Endpoint:             server.URL,
		HTTPClient:           &http.Client{Transport: bearer(server.Token)},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		return "", err
	}
	result, err := session.CallTool(ctx, &sdk.CallToolParams{Name: tool, Arguments: arguments})
	if err = errors.Join(err, session.Close()); err != nil {
		return "", err
	}
	text := result.Content[0].(*sdk.TextContent).Text
	if result.IsError {
		return "", errors.New(text)
	}
	return text, nil
}

// addProject saves a project with one approved document and returns both.
func (l *lifecycle) addProject(key, content string) (int64, string) {
	l.t.Helper()
	projectID, err := l.db.SaveProject(l.ctx, projectapi.Project{Project: models.Project{Name: key, Key: key, DeliveryPolicy: models.DeliveryPolicyKeepIsolated}})
	if err != nil {
		l.t.Fatal(err)
	}
	id, err := l.db.CreateDocument(l.ctx, documentapi.Create{
		ProjectID: projectID,
		Type:      models.DocumentTypeDecision,
		Title:     "Limits",
		Content:   content,
		Author:    documentapi.Author{Name: "lead", Actor: models.ActorRuntime},
	}, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		l.t.Fatal(err)
	}
	if err := l.db.ApproveDocumentRevision(l.ctx, id, 1, documentapi.OwnerAuthor); err != nil {
		l.t.Fatal(err)
	}
	document, err := l.db.Document(l.ctx, id, 1)
	if err != nil {
		l.t.Fatal(err)
	}
	return projectID, document.Key
}

// withMemory serves the context tools over the real endpoint to a chat
// service whose agents also have the CLI.
func (l *lifecycle) withMemory() (chat.Service, *toolACP, *memory.Chats) {
	l.t.Helper()
	log := logr.Discard()
	core := coretest.NewServices(l.db, log)
	chats := memory.NewChats(memory.NewTurns(memory.New(l.db, log), 0))
	endpoint, err := mcp.Start(l.ctx, core.Runtime, core.Mailbox, chats, log)
	if err != nil {
		l.t.Fatal(err)
	}
	l.t.Cleanup(func() {
		if err := endpoint.Close(context.Background()); err != nil {
			l.t.Error(err)
		}
	})
	acp := &toolACP{sessionACP: sessionACP{live: map[string]string{}}}
	service := l.service(acp)
	service.UseAgentAccess(chat.AgentAccess{
		Ready: func() bool { return true },
		Issue: func(int64, int64, int64, string) (map[string]string, func()) {
			return map[string]string{"ANTRA_CLI_TOKEN": "issued"}, func() {}
		},
		Memory: func() (chat.MemoryAccess, bool) { return chat.MemoryAccess{URL: endpoint.URL, Chats: chats}, true },
	})
	return service, acp, chats
}

// A Codex conversation searches and reads its project's memory over the real
// endpoint, and only that, only while it has a turn, and only as long as its
// native session lives.
func TestACodexChatReadsItsProjectMemory(t *testing.T) {
	l := newLifecycle(t)
	projectID, limits := l.addProject("ONE", "Ten results by default.")
	_, foreign := l.addProject("TWO", "Fifty results by default.")
	service, acp, chats := l.withMemory()
	codex := fakeCodex(t)
	ask := func(project, conversation int64, harness models.Harness, binary string) {
		t.Helper()
		result := service.RunAgentPrompt(l.ctx, chatapi.ChatAgentPrompt{
			Harness:        harness,
			BinaryPath:     binary,
			AgentID:        l.agentID,
			ProjectID:      project,
			ConversationID: conversation,
			Author:         "Emma",
			Text:           "Hi",
			Knowledge:      knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(l.agentID, 10), Root: l.root, Role: "Developer"},
		}, chatapi.ChatEvents{})
		if result.Error != "" {
			t.Fatal(result.Error)
		}
	}

	acp.work = func(ctx context.Context, server acpclient.MCPServer) error {
		found, err := use(ctx, server, "search_context", map[string]any{"query": "results default"})
		if err != nil || !strings.Contains(found, limits+"@r1") || strings.Contains(found, foreign) {
			t.Errorf("found %s, %v", found, err)
		}
		if text, err := use(ctx, server, "read_context", map[string]any{"ref": limits}); err != nil || !strings.Contains(text, "Ten results") {
			t.Errorf("read %s, %v", text, err)
		}
		if text, err := use(ctx, server, "read_context", map[string]any{"ref": foreign}); err == nil {
			t.Errorf("read another project's document: %s", text)
		}
		if _, err := use(ctx, server, "submit_review", map[string]any{"verdict": "APPROVED", "summary": "s", "verification": "v"}); err == nil {
			t.Error("a chat submitted a review")
		}
		return nil
	}
	ask(projectID, 0, models.HarnessCodex, codex)
	if overhead := len(acp.texts[0]) - len("Hi"); overhead > initialOverheadLimit || !strings.Contains(acp.texts[0], "search_context") {
		t.Errorf("the first prompt adds %d bytes, limit %d:\n%s", overhead, initialOverheadLimit, acp.texts[0])
	}
	key := chatapi.ChatKey{AgentID: l.agentID, ProjectID: projectID}
	list, err := service.Conversations(l.ctx, key)
	if err != nil || len(list) != 1 {
		t.Fatalf("conversations: %v %v", list, err)
	}
	key.ConversationID = list[0].ID
	view, err := service.Trace(l.ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]int{}
	for _, item := range view.Attempt.Context {
		if !strings.HasPrefix(item.Key, limits+"@r1") {
			t.Errorf("the trace names %s", item.Key)
		}
		actions[item.Action]++
	}
	if actions["SELECTED"] != 1 || actions["RETRIEVED"] != 1 || actions["INJECTED"] != 1 {
		t.Errorf("actions = %v", actions)
	}

	// The turn is over, its session is not.
	if _, err := use(l.ctx, *acp.server, "read_context", map[string]any{"ref": limits}); err == nil {
		t.Error("a session read between its turns")
	}
	// The same session reads again in its next turn.
	reads := 0
	acp.work = func(ctx context.Context, server acpclient.MCPServer) error {
		_, err := use(ctx, server, "read_context", map[string]any{"ref": limits})
		reads++
		return err
	}
	ask(projectID, key.ConversationID, models.HarnessCodex, codex)
	if reads != 1 {
		t.Errorf("%d reads in the next turn", reads)
	}
	acp.release()
	if _, live := chats.Conversation(acp.server.Token); live {
		t.Error("the credential outlived the session")
	}

	// Claude has the CLI, and all projects have no memory of their own.
	acp.server, acp.work = nil, nil
	ask(projectID, 0, models.HarnessClaude, l.binary)
	ask(0, 0, models.HarnessCodex, codex)
	if acp.server != nil || strings.Contains(acp.texts[2], "search_context") || strings.Contains(acp.texts[3], "search_context") {
		t.Error("a chat that needs no context tools got them")
	}
}

// Every role finds project context in a chat with either harness: a Codex
// session through the two tools, a Claude session through the CLI. The tools
// do not depend on the role.
func TestEveryRoleFindsContextInAChat(t *testing.T) {
	codex := fakeCodex(t)
	for _, harness := range []models.Harness{models.HarnessClaude, models.HarnessCodex} {
		for _, role := range []string{"Lead", "Architect", "Developer", "Reviewer"} {
			t.Run(string(harness)+"/"+role, func(t *testing.T) {
				l := newLifecycle(t)
				projectID, limits := l.addProject("ONE", "Ten results by default.")
				service, acp, _ := l.withMemory()
				found := false
				acp.work = func(ctx context.Context, server acpclient.MCPServer) error {
					answer, err := use(ctx, server, "search_context", map[string]any{"query": "results default"})
					if err != nil {
						return err
					}
					text, err := use(ctx, server, "read_context", map[string]any{"ref": limits})
					found = strings.Contains(answer, limits+"@r1") && strings.Contains(text, "Ten results")
					return err
				}
				binary := l.binary
				if harness == models.HarnessCodex {
					binary = codex
				}
				result := service.RunAgentPrompt(l.ctx, chatapi.ChatAgentPrompt{
					Harness:    harness,
					BinaryPath: binary,
					AgentID:    l.agentID,
					ProjectID:  projectID,
					Author:     "Emma",
					Text:       "Hi",
					Knowledge:  knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(l.agentID, 10), Root: l.root, Role: role},
				}, chatapi.ChatEvents{})
				if result.Error != "" {
					t.Fatal(result.Error)
				}
				opening := acp.texts[0]
				if !strings.Contains(opening, "as the "+role) || !strings.Contains(opening, "antra guide context-discovery") {
					t.Errorf("opening:\n%s", opening)
				}
				if wantsTools := harness == models.HarnessCodex; found != wantsTools || (acp.server != nil) != wantsTools {
					t.Errorf("found with the tools: %v, server given: %v", found, acp.server != nil)
				}
				environment, release := acp.prompts[0].Environment()
				defer release()
				if environment["ANTRA_CLI_TOKEN"] == "" {
					t.Error("the session has no access to the CLI")
				}
				if overhead := len(opening) - len("Hi"); overhead > initialOverheadLimit {
					t.Errorf("the first prompt adds %d bytes, limit %d:\n%s", overhead, initialOverheadLimit, opening)
				}
			})
		}
	}
}
