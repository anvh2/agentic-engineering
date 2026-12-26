package sqlite

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	api "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func seedRoleAgent(t *testing.T, db *Store, username, roleName string) int64 {
	t.Helper()
	ctx := context.Background()
	roles, err := db.Roles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var roleID int64
	for _, role := range roles {
		if role.Name == roleName {
			roleID = role.ID
		}
	}
	if roleID == 0 {
		if roleID, err = db.SaveRole(ctx, models.Role{Name: roleName, Instructions: "work", Status: models.RoleStatusActive}); err != nil {
			t.Fatal(err)
		}
	}
	id, err := db.SaveAgent(ctx, models.Agent{
		Username: username,
		Name:     username,
		RoleID:   roleID,
		Status:   models.AgentStatusActive,
		Harness:  models.HarnessClaude,
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func directConversation(t *testing.T, db *Store, project, agent int64) int64 {
	t.Helper()
	conversation, err := db.CreateConversation(context.Background(), models.Conversation{ProjectID: &project, RefID: strconv.FormatInt(agent, 10), Type: models.ConversationTypeAgent})
	if err != nil {
		t.Fatal(err)
	}
	return conversation.ID
}

func contents(t *testing.T, db *Store, conversation int64) []string {
	t.Helper()
	messages, err := db.ChatMessages(context.Background(), conversation, 100)
	if err != nil {
		t.Fatal(err)
	}
	result := []string{}
	for _, message := range messages {
		result = append(result, message.Content)
	}
	return result
}

func rowCount(t *testing.T, db *Store, table string) int {
	t.Helper()
	var n int
	if err := db.db.QueryRowContext(context.Background(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func assignConversation(t *testing.T, db *Store, objective, conversation int64) {
	t.Helper()
	set := api.SetConversation{ObjectiveID: objective, Version: storedObjective(t, db, objective).Version, ConversationID: conversation, By: byOwner}
	if err := db.SetPrimaryConversation(context.Background(), set); err != nil {
		t.Fatal(err)
	}
}

func TestAnotherConversationChangesOnlyWhereAnObjectiveTalks(t *testing.T) {
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	lead := seedRoleAgent(t, db, "alex", "lead")
	first := directConversation(t, db, project, lead)
	id, _ := approvedObjective(t, db, project, first, "Sessions")
	before := storedObjective(t, db, id)

	assignConversation(t, db, id, 0)
	after := storedObjective(t, db, id)
	fresh := after.Conversation
	if fresh.ID == 0 || fresh.ID == first || fresh.AgentID != lead || fresh.ProjectID != project || !strings.HasPrefix(fresh.Title, "AEP-OBJ-1 · Sessions") || fresh.Archived {
		t.Fatalf("new conversation = %+v", fresh)
	}
	if after.Version != before.Version+1 || after.Stage != before.Stage || after.Orchestration != before.Orchestration || after.FollowUps != before.FollowUps {
		t.Fatalf("after = %+v, before = %+v", after.Summary, before.Summary)
	}
	if !reflect.DeepEqual(after.Issues, before.Issues) || !reflect.DeepEqual(after.Documents, before.Documents) || !reflect.DeepEqual(after.Approval, before.Approval) {
		t.Fatalf("the change touched issues, documents or the approval: %+v", after)
	}
	event := after.Events[len(after.Events)-1]
	if event.Kind != models.ObjectiveEventKindUpdated || event.Actor != models.ActorHuman || event.Metadata.PrimaryConversationID != fresh.ID {
		t.Fatalf("event = %+v", event)
	}
	if old := contents(t, db, first); len(old) != 1 || !strings.Contains(old[0], "another conversation now") {
		t.Fatalf("old conversation = %q", old)
	}
	if arrived := contents(t, db, fresh.ID); len(arrived) != 1 || !strings.Contains(arrived[0], "antra objective status AEP-OBJ-1") {
		t.Fatalf("new conversation = %q", arrived)
	}

	// Going back works, and asking for the current one again changes nothing.
	assignConversation(t, db, id, first)
	back := storedObjective(t, db, id)
	assignConversation(t, db, id, first)
	if again := storedObjective(t, db, id); back.Conversation.ID != first || again.Version != back.Version || len(contents(t, db, first)) != 2 {
		t.Fatalf("a repeated change wrote: %+v, messages %q", again.Summary, contents(t, db, first))
	}
}

func TestAnObjectiveTalksOnlyInAFreeLeadConversationOfItsProject(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	lead := seedRoleAgent(t, db, "alex", "Lead")
	developer := seedRoleAgent(t, db, "dana", "Developer")
	id, _ := approvedObjective(t, db, aep, directConversation(t, db, aep, lead), "Sessions")
	taken := directConversation(t, db, aep, lead)
	approvedObjective(t, db, aep, taken, "Usage")
	foreign := directConversation(t, db, web, lead)
	byDeveloper := directConversation(t, db, aep, developer)
	archived := directConversation(t, db, aep, lead)
	now := time.Now().UTC()
	if err := db.SaveConversationMetadata(ctx, archived, models.ConversationMetadata{ArchivedAt: &now}); err != nil {
		t.Fatal(err)
	}
	before := storedObjective(t, db, id)
	messages, conversations := rowCount(t, db, "messages"), rowCount(t, db, "conversations")

	version := before.Version
	for name, tc := range map[string]struct {
		set    api.SetConversation
		reason string
	}{
		"another project":         {api.SetConversation{ObjectiveID: id, Version: version, ConversationID: foreign}, "project"},
		"not a Lead":              {api.SetConversation{ObjectiveID: id, Version: version, ConversationID: byDeveloper}, "not an active Lead"},
		"a new one, not a Lead":   {api.SetConversation{ObjectiveID: id, Version: version, AgentID: developer}, "not an active Lead"},
		"archived":                {api.SetConversation{ObjectiveID: id, Version: version, ConversationID: archived}, "archived"},
		"another objective's":     {api.SetConversation{ObjectiveID: id, Version: version, ConversationID: taken}, "AEP-OBJ-2"},
		"a stale version":         {api.SetConversation{ObjectiveID: id, Version: version - 1}, ""},
		"an unknown conversation": {api.SetConversation{ObjectiveID: id, Version: version, ConversationID: 999}, ""},
	} {
		tc.set.By = byOwner
		err := db.SetPrimaryConversation(ctx, tc.set)
		var refused store.ConversationRefusedError
		if tc.reason != "" && (!errors.As(err, &refused) || !strings.Contains(refused.Reason, tc.reason)) {
			t.Errorf("%s: err = %v, want a refusal about %q", name, err, tc.reason)
		}
		if tc.reason == "" && !errors.Is(err, store.ErrStale) && !errors.Is(err, store.ErrMissing) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if after := storedObjective(t, db, id); !reflect.DeepEqual(after, before) {
		t.Fatalf("a refused change altered the objective: %+v", after)
	}
	if rowCount(t, db, "messages") != messages || rowCount(t, db, "conversations") != conversations {
		t.Fatal("a refused change wrote a message or a conversation")
	}

	options, err := db.ConversationOptions(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Leads) != 1 || options.Leads[0].ID != lead || len(options.Conversations) != 0 {
		t.Fatalf("options = %+v, want the Lead and no conversation", options)
	}
	free := directConversation(t, db, aep, lead)
	if options, err = db.ConversationOptions(ctx, id); err != nil || len(options.Conversations) != 1 || options.Conversations[0].ID != free {
		t.Fatalf("options = %+v, %v; want conversation %d", options, err, free)
	}
}

func TestASecondPlanWrittenInAConversationGetsItsOwn(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	lead := seedRoleAgent(t, db, "alex", "Lead")
	first := directConversation(t, db, project, lead)
	one := createDocument(t, db, project, models.DocumentTypePlan, "Sessions", "one", first)
	two := createDocument(t, db, project, models.DocumentTypePlan, "Usage", "two", first)
	design := createDocument(t, db, project, models.DocumentTypeDesign, "Audit", "design", first)

	own := storedObjective(t, db, objectiveOf(t, db, two)).Conversation
	if storedObjective(t, db, objectiveOf(t, db, one)).Conversation.ID != first || own.ID == first || own.AgentID != lead || own.ProjectID != project {
		t.Fatalf("own conversation = %+v; the first is %d", own, first)
	}
	ids := func(conversation int64) []int64 {
		shown, err := db.ConversationDocuments(ctx, conversation)
		if err != nil {
			t.Fatal(err)
		}
		result := []int64{}
		for _, s := range shown {
			result = append(result, s.ID)
		}
		return result
	}
	if got := ids(first); !slices.Equal(got, []int64{one, two, design}) {
		t.Fatalf("shown in the first conversation = %v", got)
	}
	if got := ids(own.ID); !slices.Equal(got, []int64{two}) {
		t.Fatalf("shown in its own conversation = %v", got)
	}
}

func TestThePrimaryConversationOfUnfinishedWorkIsNeitherDeletedNorArchived(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	lead := seedRoleAgent(t, db, "alex", "Lead")
	primary := directConversation(t, db, project, lead)
	id, issue := approvedObjective(t, db, project, primary, "Sessions")
	now := time.Now().UTC()
	archived := models.ConversationMetadata{ArchivedAt: &now}

	for name, remove := range map[string]func() error{
		"delete":  func() error { return db.DeleteAgentConversation(ctx, primary) },
		"archive": func() error { return db.ArchiveConversation(ctx, primary, archived) },
	} {
		var refused store.PrimaryConversationError
		if err := remove(); !errors.As(err, &refused) || !slices.Equal(refused.Objectives, []string{"AEP-OBJ-1"}) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if storedObjective(t, db, id).Conversation.Archived {
		t.Fatal("a refused archive archived the conversation")
	}

	finishIssue(t, db, issue)
	if err := db.ArchiveConversation(ctx, primary, archived); err != nil {
		t.Fatalf("archiving the conversation of finished work: %v", err)
	}
	if err := db.DeleteAgentConversation(ctx, primary); err != nil {
		t.Fatalf("deleting the conversation of finished work: %v", err)
	}

	// An objective that lost its conversation gets one once its Lead is named.
	lost := storedObjective(t, db, id)
	if lost.Conversation.ID != 0 {
		t.Fatalf("conversation = %+v after the delete", lost.Conversation)
	}
	set := api.SetConversation{ObjectiveID: id, Version: lost.Version, By: byOwner}
	var refused store.ConversationRefusedError
	if err := db.SetPrimaryConversation(ctx, set); !errors.As(err, &refused) {
		t.Fatalf("a new conversation without a Lead: %v", err)
	}
	set.AgentID = lead
	if err := db.SetPrimaryConversation(ctx, set); err != nil {
		t.Fatal(err)
	}
	if storedObjective(t, db, id).Conversation.ID == 0 {
		t.Fatal("the objective has no conversation")
	}
}
