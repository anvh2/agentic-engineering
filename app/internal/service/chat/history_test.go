package chat

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/go-logr/logr"

	model "github.com/anvh2/agentic-engineering/app/internal/models/chat"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

type memoryHistory struct {
	messages []model.Message
	session  json.RawMessage
	// failAfter rejects appends once this many messages are stored.
	failAfter int
}

func (m *memoryHistory) ChatConversation(context.Context, model.Key) (model.Conversation, error) {
	return model.Conversation{Messages: m.messages}, nil
}

func (m *memoryHistory) AppendChatMessages(ctx context.Context, _ model.Key, messages ...model.Message) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if m.failAfter > 0 && len(m.messages) >= m.failAfter-1 {
		return errors.New("disk full")
	}
	m.messages = append(m.messages, messages...)
	return nil
}

func (m *memoryHistory) SaveChatSession(_ context.Context, _ model.Key, session json.RawMessage) error {
	m.session = session
	return nil
}

func (m *memoryHistory) SaveChatRepository(context.Context, model.Key, string) error { return nil }

func TestRecordedStoresBothSidesOfAPrompt(t *testing.T) {
	key := model.Key{Harness: "Claude"}
	service := func(history History) *Service {
		s := New(Config{}, logr.Discard(), nil)
		if history != nil {
			s.UseHistory(history)
		}
		return s
	}

	t.Run("prompt is stored before the run and the reply after a stop", func(t *testing.T) {
		history := &memoryHistory{}
		ctx, cancel := context.WithCancel(context.Background())
		var forwarded int
		events := Events{Chat: func(string, string, string) { forwarded++ }}
		result := service(history).recorded(ctx, key, "Claude", "hello", events, func(events Events, earlier model.Conversation) Result {
			if len(earlier.Messages) != 0 {
				t.Fatalf("nothing came before this prompt: %+v", earlier)
			}
			if len(history.messages) != 1 || history.messages[0].Role != model.Director || history.messages[0].Body != "hello" {
				t.Fatalf("not stored before the run: %+v", history.messages)
			}
			events.Chat("Claude", "tool", `{"id":"t1","label":"git diff","status":"running","output":""}`)
			events.Chat("Claude", "text", "par")
			events.Chat("Claude", "text", "tial")
			events.Chat("Claude", "tool", `{"id":"t1","label":"","status":"completed","output":"ok"}`)
			events.Chat("Claude", "activity", "Thinking…")
			cancel() // The Director stops the run.
			return Result{Output: "partial", Error: "prompt cancelled or timed out", SessionID: "s-1"}
		})
		if len(history.messages) != 2 || forwarded != 5 || result.Error != "prompt cancelled or timed out" {
			t.Fatalf("messages=%+v forwarded=%d result=%+v", history.messages, forwarded, result)
		}
		reply := history.messages[1]
		want := []model.Block{
			{Kind: "tool", ID: "t1", Label: "git diff", Status: "completed", Output: "ok"},
			{Kind: "text", Text: "partial"},
		}
		if reply.Role != model.Agent || reply.Body != "partial" || reply.Error == "" || len(reply.Blocks) != 2 ||
			reply.Blocks[0] != want[0] || reply.Blocks[1] != want[1] {
			t.Fatalf("reply = %+v", reply)
		}
		if string(history.session) != `{"sessionId":"s-1","commands":null}` {
			t.Fatalf("session = %s", history.session)
		}
	})

	t.Run("nothing is sent when the prompt cannot be stored", func(t *testing.T) {
		for _, history := range []History{nil, &memoryHistory{failAfter: 1}} {
			result := service(history).recorded(context.Background(), key, "Claude", "hello", Events{}, func(Events, model.Conversation) Result {
				t.Fatal("must not run an unrecorded prompt")
				return Result{}
			})
			if result.Error == "" {
				t.Fatal("expected an error")
			}
		}
	})

	t.Run("a lost reply is reported", func(t *testing.T) {
		history := &memoryHistory{failAfter: 2}
		result := service(history).recorded(context.Background(), key, "Claude", "hello", Events{}, func(Events, model.Conversation) Result {
			return Result{Output: "answer"}
		})
		if result.Output != "answer" || result.Error != "the reply could not be saved" {
			t.Fatalf("result = %+v", result)
		}
	})

	t.Run("notes validate their conversation", func(t *testing.T) {
		history := &memoryHistory{}
		s := service(history)
		if err := s.Note(context.Background(), model.Key{AgentID: "a", Harness: "Claude"}, "/help", "x"); !errors.Is(err, erp.InvalidArgument) {
			t.Fatalf("two participants: %v", err)
		}
		if err := s.Note(context.Background(), key, "/help", "commands"); err != nil {
			t.Fatal(err)
		}
		if len(history.messages) != 2 || history.messages[1].Role != model.System {
			t.Fatalf("messages = %+v", history.messages)
		}
	})
}
