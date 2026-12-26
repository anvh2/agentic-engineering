package sqlite

import (
	"context"
	"slices"
	"testing"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestAnObjectiveNoteIsWrittenOnceAndFollowsTheConversation(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	first := directConversation(t, db, project, seedRoleAgent(t, db, "sam", "Lead"))
	id := objectiveOf(t, db, createDocument(t, db, project, models.DocumentTypePlan, "Plan", "first", first))
	uid := storedObjective(t, db, id).UID
	record := func(key string) bool {
		t.Helper()
		note := models.Message{
			Type:       models.MessageTypeText,
			SenderType: models.SenderTypeSystem,
			Sender:     models.UsernameSystem,
			Content:    key,
			Metadata:   models.MessageMetadata{ObjectiveEvent: &models.MessageObjectiveEvent{Key: uid + key, Kind: "reviewed"}},
		}
		written, err := db.RecordNote(ctx, id, note)
		if err != nil {
			t.Fatal(err)
		}
		return written
	}
	if !record(":10:reviewed") || record(":10:reviewed") {
		t.Fatal("a note is written once")
	}
	if _, err := db.RecordNote(ctx, id, models.Message{Content: "no key"}); err == nil {
		t.Fatal("a note without a key was written")
	}
	// In another conversation a note already written is not repeated.
	moved := directConversation(t, db, project, seedRoleAgent(t, db, "alex", "Lead"))
	assignConversation(t, db, id, moved)
	if record(":10:reviewed") || !record(":20:failed") {
		t.Fatal("the move repeated a note or lost the next one")
	}
	keys := func(messages []models.Message) []string {
		var found []string
		for _, message := range messages {
			if e := message.Metadata.ObjectiveEvent; e != nil {
				found = append(found, e.Key)
			}
		}
		return found
	}
	for conversation, want := range map[int64]string{first: uid + ":10:reviewed", moved: uid + ":20:failed"} {
		messages, err := db.ChatMessages(ctx, conversation, 100)
		if err != nil || !slices.Equal(keys(messages), []string{want}) {
			t.Fatalf("notes in conversation %d = %v, %v", conversation, keys(messages), err)
		}
	}
	if notes, err := db.ObjectiveNotes(ctx, uid, 1); err != nil || !slices.Equal(keys(notes), []string{uid + ":20:failed"}) {
		t.Fatalf("latest note = %v, %v", keys(notes), err)
	}
	if notes, err := db.ObjectiveNotes(ctx, uid, 10); err != nil || !slices.Equal(keys(notes), []string{uid + ":10:reviewed", uid + ":20:failed"}) {
		t.Fatalf("notes oldest first = %v, %v", keys(notes), err)
	}

	// Carriers are the objective's in either conversation, each with the error
	// of the reply that followed it there, whatever objective it names.
	carry := func(into int64, objective, key, replyError string) {
		t.Helper()
		prompt := models.Message{
			Type:       models.MessageTypeText,
			SenderType: models.SenderTypeHuman,
			Sender:     models.UsernameHuman,
			Content:    "go",
			Metadata:   models.MessageMetadata{FollowUp: &models.MessageFollowUp{Objective: objective, Automatic: true, Carries: []string{key}}},
		}
		reply := models.Message{Type: models.MessageTypeText, SenderType: models.SenderTypeAgent, Sender: "alex", Metadata: models.MessageMetadata{Error: replyError}}
		if err := db.AppendChatMessages(ctx, into, []collaborationapi.ChatEntry{{Message: prompt}, {Message: reply}}); err != nil {
			t.Fatal(err)
		}
	}
	carry(first, "AEP-OBJ-1", uid+":10:reviewed", "")
	carry(moved, "AEP-OBJ-1", uid+":20:failed", "stopped")
	carry(moved, "AEP-OBJ-9", "other:10:reviewed", "")
	carry(moved, "AEP-OBJ-9", uid+":30:done", "")
	carriers, err := db.NoteCarriers(ctx, uid, 10)
	if err != nil || len(carriers) != 3 {
		t.Fatalf("carriers = %+v, %v", carriers, err)
	}
	if carriers[0].ReplyError != "" || carriers[1].ReplyError != "stopped" || carriers[2].FollowUp.Carries[0] != uid+":30:done" || carriers[0].At.IsZero() {
		t.Fatalf("carriers = %+v", carriers)
	}
}
