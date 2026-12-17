//go:build nativechat

package chat_test

// Authenticated native check of direct chat conversations. It starts the real
// Claude or Codex adapter and spends real inference, so it runs only when asked:
//
//	AE_NATIVE_HARNESS=CLAUDE AE_NATIVE_MODEL=haiku AE_NATIVE_BUDGET_USD=0.8 \
//	  go test -tags nativechat -run TestNativeDirectChat -timeout 20m ./tests/chat/
//
// AE_NATIVE_ADAPTERS names an existing managed adapter directory (read only).
// The database is temporary; the Owner's data is never opened.

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	chatapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	knowledgeapi "github.com/anvh2/agentic-engineering/app/api/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

type spend struct {
	mu     sync.Mutex
	total  float64
	budget float64
	seen   map[string]float64
}

// note records the cumulative cost a session reports and keeps the total.
func (s *spend) note(session string, result chatapi.ChatResult) {
	if result.ACPContext == nil || result.ACPContext.Cost == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.total += result.ACPContext.Cost.Amount - s.seen[session]
	s.seen[session] = result.ACPContext.Cost.Amount
}

func (s *spend) left() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.total < s.budget
}

func TestNativeDirectChat(t *testing.T) {
	harness := models.Harness(strings.ToUpper(os.Getenv("AE_NATIVE_HARNESS")))
	if harness != models.HarnessClaude && harness != models.HarnessCodex {
		t.Skip("set AE_NATIVE_HARNESS to CLAUDE or CODEX")
	}
	adapters := os.Getenv("AE_NATIVE_ADAPTERS")
	if adapters == "" {
		t.Skip("set AE_NATIVE_ADAPTERS to the managed adapter directory")
	}
	budget, err := strconv.ParseFloat(os.Getenv("AE_NATIVE_BUDGET_USD"), 64)
	if err != nil || budget <= 0 {
		t.Skip("set AE_NATIVE_BUDGET_USD to the most this run may spend")
	}
	binary, err := exec.LookPath(strings.ToLower(string(harness)))
	if err != nil {
		t.Skip(err)
	}
	model := os.Getenv("AE_NATIVE_MODEL")
	spent := &spend{budget: budget, seen: map[string]float64{}}

	ctx, cancel := context.WithTimeout(context.Background(), 18*time.Minute)
	defer cancel()
	dir := t.TempDir()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "app.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	roleID, err := db.SaveRole(ctx, models.Role{Name: "Developer", Status: models.RoleStatusActive})
	if err != nil {
		t.Fatal(err)
	}
	agentID, err := db.SaveAgent(ctx, models.Agent{Username: "nat", Name: "Nat", RoleID: roleID, Status: models.AgentStatusActive, Harness: harness})
	if err != nil {
		t.Fatal(err)
	}
	manager, err := acpadapter.New(acpadapter.Options{Root: adapters, Manifest: acpadapter.Pinned()})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	pool := acpclient.New(5*time.Minute, logr.Discard())
	pool.SetResolver(acpclient.NewManaged(manager))
	service := chat.New(chat.Config{Timeout: 4 * time.Minute, CacheDir: dir}, logr.Discard(), pool, knowledge.BuildKnowledgeContext)
	service.UseHistory(db)
	defer service.Close()
	root := knowledgePack(t)

	var mu sync.Mutex
	var cards, tools []string
	ask := func(conversationID int64, text string, onEvent func(key chatapi.ChatKey, kind, body string)) chatapi.ChatResult {
		t.Helper()
		if !spent.left() {
			t.Fatalf("stopped: the run reached its budget of $%.2f", spent.budget)
		}
		key := chatapi.ChatKey{AgentID: agentID, ConversationID: conversationID}
		turn, stop := context.WithTimeout(ctx, 5*time.Minute)
		defer stop()
		result := service.RunAgentPrompt(turn, chatapi.ChatAgentPrompt{
			Harness: harness, BinaryPath: binary, Model: model, AgentID: agentID, ConversationID: conversationID, Author: "Nat", Text: text,
			Knowledge: knowledgeapi.KnowledgeContextRequest{AgentID: strconv.FormatInt(agentID, 10), Root: root, Role: "Developer"},
		}, chatapi.ChatEvents{Chat: func(_, kind, body string) {
			if kind == "tool" {
				mu.Lock()
				tools = append(tools, body)
				mu.Unlock()
			}
			if kind == "permission" || kind == "decision" {
				mu.Lock()
				cards = append(cards, kind)
				mu.Unlock()
				if onEvent != nil {
					go onEvent(key, kind, body)
				}
			}
		}})
		spent.note(result.SessionID, result)
		t.Logf("%q -> error=%q session=%s reused=%v resumed=%v output=%q cost-so-far=$%.4f", text, result.Error, result.SessionID, result.SessionReused, result.SessionResumed, result.Output, spent.total)
		return result
	}

	agent := chatapi.ChatKey{AgentID: agentID}
	a, err := service.NewConversation(ctx, agent)
	if err != nil {
		t.Fatal(err)
	}
	first := ask(a.ID, "Remember the codeword heron. Reply with only the word: noted", nil)
	if first.Error != "" || first.SessionID == "" {
		t.Fatalf("first turn = %+v", first)
	}
	b, err := service.NewConversation(ctx, agent)
	if err != nil || b.ID == a.ID {
		t.Fatalf("b = %+v, %v", b, err)
	}
	other := ask(b.ID, "What codeword did I tell you earlier? If I told you none, reply with exactly the word: none", nil)
	if other.Error != "" || other.SessionID == first.SessionID {
		t.Fatalf("a new conversation needs its own native session: %+v vs %q", other, first.SessionID)
	}
	if strings.Contains(strings.ToLower(other.Output), "heron") {
		t.Fatalf("conversation B learned conversation A's codeword: %q", other.Output)
	}
	again := ask(a.ID, "What was the codeword? Reply with one word.", nil)
	if again.Error != "" || !strings.Contains(strings.ToLower(again.Output), "heron") || (!again.SessionReused && !again.SessionResumed) {
		t.Fatalf("conversation A must continue its own session: %+v", again)
	}

	// A permission request is answered from its own conversation only.
	approved := 0
	allow := func(key chatapi.ChatKey, kind, body string) {
		if kind != "permission" {
			return
		}
		var request struct {
			ID      string                      `json:"id"`
			Options []struct{ ID, Kind string } `json:"options"`
		}
		if json.Unmarshal([]byte(body), &request) != nil {
			return
		}
		foreign := chatapi.ChatKey{AgentID: agentID, ConversationID: b.ID}
		if err := service.RespondPermission(ctx, foreign, request.ID, request.Options[0].ID); err == nil {
			t.Error("another conversation answered a permission request")
		}
		for _, option := range request.Options {
			if option.Kind == "allow_once" {
				if err := service.RespondPermission(ctx, key, request.ID, option.ID); err != nil {
					t.Errorf("RespondPermission: %v", err)
				}
				mu.Lock()
				approved++
				mu.Unlock()
				return
			}
		}
	}
	ran := ask(a.ID, "Use the Bash tool to run exactly this command: python3 -c \"open('antra-check.txt','w').write('x')\" . Then reply with only: written", allow)
	if ran.Error != "" || !strings.Contains(strings.ToLower(ran.Output), "written") {
		t.Fatalf("permission turn = %+v", ran)
	}

	if harness == models.HarnessClaude {
		picked := ""
		choose := func(key chatapi.ChatKey, kind, body string) {
			if kind != "decision" {
				return
			}
			var form struct {
				ID     string `json:"id"`
				Fields []struct {
					Key     string                   `json:"key"`
					Options []struct{ Value string } `json:"options"`
				} `json:"fields"`
			}
			if json.Unmarshal([]byte(body), &form) != nil || len(form.Fields) == 0 || len(form.Fields[0].Options) == 0 {
				t.Errorf("decision form = %s", body)
				return
			}
			values := map[string][]string{form.Fields[0].Key: {form.Fields[0].Options[0].Value}}
			picked = form.Fields[0].Options[0].Value
			if err := service.RespondDecision(ctx, key, form.ID, acpclient.DecisionAnswer{Action: "accept", Values: values}); err != nil {
				t.Errorf("RespondDecision: %v", err)
			}
		}
		asked := ask(a.ID, "Use the AskUserQuestion tool to ask me to pick one option: red or blue. Wait for my answer, then reply with only: chose <my answer>", choose)
		if asked.Error != "" || picked == "" || !strings.Contains(strings.ToLower(asked.Output), strings.ToLower(picked)) {
			t.Fatalf("decision turn picked %q: %+v", picked, asked)
		}
	}

	// Everything is stored under its own conversation, once.
	for _, c := range []struct {
		id   int64
		want int
	}{{a.ID, 0}, {b.ID, 2}} {
		read, err := service.Conversation(ctx, chatapi.ChatKey{AgentID: agentID, ConversationID: c.id})
		if err != nil {
			t.Fatal(err)
		}
		seen := map[string]int{}
		for _, m := range read.Messages {
			seen[string(m.SenderType)+m.Content]++
		}
		for key, n := range seen {
			if n > 1 && strings.HasPrefix(key, "HUMAN") {
				t.Fatalf("a prompt was stored %d times in conversation %d: %q", n, c.id, key)
			}
		}
		if c.want > 0 && len(read.Messages) != c.want {
			t.Fatalf("conversation %d holds %d messages, want %d", c.id, len(read.Messages), c.want)
		}
		if read.LatestSession == nil || read.LatestSession.SessionID == "" {
			t.Fatalf("conversation %d did not keep its native session", c.id)
		}
	}
	usage, err := service.Usage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("tools=%q", tools)
	t.Logf("cards=%v approved=%d usage=%+v total reported cost=$%.4f (budget $%.2f)", cards, approved, usage, spent.total, spent.budget)
	if approved == 0 && harness == models.HarnessCodex {
		t.Error("no permission card was raised for the file write")
	}
	if approved == 0 && harness == models.HarnessClaude {
		// Claude's own permission mode decides whether it asks. When it runs the
		// command without asking, no request exists to forward; that is native
		// behaviour, not something the application may override.
		t.Log("Claude ran the command without a permission request: the permission card was not exercised")
	}
	if len(usage.Providers) == 0 {
		t.Error("no usage was recorded")
	}
}
