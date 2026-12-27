package memory

import (
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
)

func TestAChatCredentialEndsWithItsSessionAndReadsOnlyDuringATurn(t *testing.T) {
	db := &fakeStore{source: document("The text.")}
	chats := NewChats(NewTurns(New(db, logr.Discard()), 0))
	first, release := chats.Open(7)
	other, _ := chats.Open(8)
	if first == other || len(first) < 40 {
		t.Fatalf("credentials %q and %q", first, other)
	}
	if id, live := chats.Conversation(first); !live || id != 7 {
		t.Fatalf("the credential belongs to %d, %v", id, live)
	}
	if _, live := chats.Conversation("guess"); live {
		t.Fatal("a guess is live")
	}
	if chats.Turn(7) != nil {
		t.Fatal("a conversation reads before its turn")
	}
	end := chats.Begin(7, 1)
	if chats.Turn(8) != nil {
		t.Fatal("a turn is open in another conversation")
	}
	readText(t, chats.Turn(7), api.TurnRead{Ref: "AEP-DOC-1"})
	if db.ref.Reader != (api.Reader{ConversationID: 7}) {
		t.Fatalf("the reader is %+v", db.ref.Reader)
	}
	if record := end(); record == nil || len(record.Calls) != 1 {
		t.Fatalf("record = %+v", record)
	}
	if chats.Turn(7) != nil {
		t.Fatal("a conversation reads after its turn")
	}
	// The next turn of the same session starts its own record.
	if record := chats.Begin(7, 1)(); record != nil {
		t.Fatalf("a turn without a call left %+v", record)
	}
	release()
	release()
	if _, live := chats.Conversation(first); live {
		t.Fatal("the credential outlived its session")
	}
	if _, live := chats.Conversation(other); !live {
		t.Fatal("ending one session ended another")
	}
}
