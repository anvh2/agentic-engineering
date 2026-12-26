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

	api "github.com/anvh2/agentic-engineering/app/api/document"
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
	id, err := db.SaveAgent(ctx, models.Agent{Username: username, Name: username, RoleID: roleID, Status: models.AgentStatusActive, Harness: models.HarnessClaude})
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

func storedPlan(t *testing.T, db *Store, id int64) api.Document {
	t.Helper()
	document, err := db.Document(context.Background(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	return document
}

func homeOf(t *testing.T, db *Store, id int64) int64 {
	t.Helper()
	document := storedPlan(t, db, id)
	if document.ConversationID == nil {
		return 0
	}
	return *document.ConversationID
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

// approvedPlan creates a plan from conversation with its revision approved and
// one linked issue.
func approvedPlan(t *testing.T, db *Store, project, conversation int64, title string) (int64, int64) {
	t.Helper()
	ctx := context.Background()
	id := createDocument(t, db, project, models.DocumentTypePlan, title, "# "+title, conversation)
	if err := db.ApproveDocumentRevision(ctx, id, 1, api.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
	issue, err := db.CreateIssue(ctx, newIssue(project, title+" issue"))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.LinkIssue(ctx, api.IssueLink{DocumentID: id, IssueID: issue}); err != nil {
		t.Fatal(err)
	}
	return id, issue
}

func movePlan(t *testing.T, db *Store, plan, conversation int64) {
	t.Helper()
	home := api.SetHome{DocumentID: plan, Version: storedPlan(t, db, plan).Version, ConversationID: conversation}
	if err := db.SetPlanHome(context.Background(), home); err != nil {
		t.Fatal(err)
	}
}

func TestMovingAPlanChangesOnlyItsHomeAndKeepsItsHistory(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	lead := seedRoleAgent(t, db, "alex", "lead")
	first := directConversation(t, db, project, lead)
	plan, _ := approvedPlan(t, db, project, first, "Sessions")
	before := storedPlan(t, db, plan)

	movePlan(t, db, plan, 0)
	after := storedPlan(t, db, plan)
	home := homeOf(t, db, plan)
	if home == 0 || home == first {
		t.Fatalf("home = %d, want a new conversation", home)
	}
	view, err := db.PlanHome(ctx, home)
	if err != nil || view.AgentID != lead || view.ProjectID != project || !strings.HasPrefix(view.Title, "AEP-PLAN-1 · Sessions") || view.Archived {
		t.Fatalf("new home = %+v, %v", view, err)
	}
	if after.Version != before.Version+1 || after.Revision != before.Revision || after.ApprovedRevision != before.ApprovedRevision ||
		after.Orchestration != before.Orchestration || after.FollowUps != before.FollowUps {
		t.Fatalf("after = %+v, before = %+v", after.Document, before.Document)
	}
	if !reflect.DeepEqual(after.Issues, before.Issues) || !reflect.DeepEqual(after.Revisions, before.Revisions) {
		t.Fatalf("a move changed issues or revisions: %+v", after)
	}
	if len(after.Conversations) != 2 {
		t.Fatalf("shown in %+v, want the old and the new home", after.Conversations)
	}
	if old := contents(t, db, first); len(old) != 1 || !strings.Contains(old[0], "another conversation now") {
		t.Fatalf("old conversation = %q", old)
	}
	if fresh := contents(t, db, home); len(fresh) != 1 || !strings.Contains(fresh[0], "antra documents status AEP-PLAN-1") {
		t.Fatalf("new conversation = %q", fresh)
	}

	// Moving back works, and asking for the current home again changes nothing.
	movePlan(t, db, plan, first)
	if homeOf(t, db, plan) != first {
		t.Fatalf("home = %d, want %d back", homeOf(t, db, plan), first)
	}
	version := storedPlan(t, db, plan).Version
	movePlan(t, db, plan, first)
	if got := storedPlan(t, db, plan).Version; got != version || len(contents(t, db, first)) != 2 {
		t.Fatalf("a repeated move wrote: version %d, messages %q", got, contents(t, db, first))
	}
}

func TestAPlanMovesOnlyToAFreeLeadConversationOfItsProject(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	lead := seedRoleAgent(t, db, "alex", "Lead")
	developer := seedRoleAgent(t, db, "dana", "Developer")
	first := directConversation(t, db, aep, lead)
	plan, _ := approvedPlan(t, db, aep, first, "Sessions")
	otherHome := directConversation(t, db, aep, lead)
	approvedPlan(t, db, aep, otherHome, "Usage")
	foreign := directConversation(t, db, web, lead)
	byDeveloper := directConversation(t, db, aep, developer)
	archived := directConversation(t, db, aep, lead)
	now := time.Now().UTC()
	if err := db.SaveConversationMetadata(ctx, archived, models.ConversationMetadata{ArchivedAt: &now}); err != nil {
		t.Fatal(err)
	}
	design := createDocument(t, db, aep, models.DocumentTypeDesign, "Audit", "# Audit", 0)
	before := storedPlan(t, db, plan)
	messages, conversations := rowCount(t, db, "messages"), rowCount(t, db, "conversations")

	version := before.Version
	for name, tc := range map[string]struct {
		home   api.SetHome
		reason string
	}{
		"another project":         {api.SetHome{DocumentID: plan, Version: version, ConversationID: foreign}, "not in the plan's project"},
		"not a Lead":              {api.SetHome{DocumentID: plan, Version: version, ConversationID: byDeveloper}, "not an active Lead"},
		"a new one, not a Lead":   {api.SetHome{DocumentID: plan, Version: version, AgentID: developer}, "not an active Lead"},
		"archived":                {api.SetHome{DocumentID: plan, Version: version, ConversationID: archived}, "archived"},
		"another plan's home":     {api.SetHome{DocumentID: plan, Version: version, ConversationID: otherHome}, "AEP-PLAN-2"},
		"a design, not a plan":    {api.SetHome{DocumentID: design, Version: 1, AgentID: lead}, "not a plan"},
		"a stale version":         {api.SetHome{DocumentID: plan, Version: version - 1}, ""},
		"an unknown conversation": {api.SetHome{DocumentID: plan, Version: version, ConversationID: 999}, ""},
	} {
		err := db.SetPlanHome(ctx, tc.home)
		var refused store.HomeRefusedError
		if tc.reason != "" && (!errors.As(err, &refused) || !strings.Contains(refused.Reason, tc.reason)) {
			t.Errorf("%s: err = %v, want a refusal about %q", name, err, tc.reason)
		}
		if tc.reason == "" && !errors.Is(err, store.ErrStale) && !errors.Is(err, store.ErrMissing) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	if after := storedPlan(t, db, plan); !reflect.DeepEqual(after, before) {
		t.Fatalf("a refused move changed the plan: %+v", after)
	}
	if rowCount(t, db, "messages") != messages || rowCount(t, db, "conversations") != conversations {
		t.Fatal("a refused move wrote a message or a conversation")
	}

	options, err := db.PlanHomeOptions(ctx, plan)
	if err != nil {
		t.Fatal(err)
	}
	if len(options.Leads) != 1 || options.Leads[0].ID != lead || len(options.Conversations) != 0 {
		t.Fatalf("options = %+v, want the Lead and no conversation", options)
	}
	free := directConversation(t, db, aep, lead)
	if options, err = db.PlanHomeOptions(ctx, plan); err != nil || len(options.Conversations) != 1 || options.Conversations[0].ID != free {
		t.Fatalf("options = %+v, %v; want conversation %d", options, err, free)
	}
}

func TestASecondPlanWrittenInAHomeGetsItsOwnConversation(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	lead := seedRoleAgent(t, db, "alex", "Lead")
	first := directConversation(t, db, project, lead)
	one := createDocument(t, db, project, models.DocumentTypePlan, "Sessions", "one", first)
	two := createDocument(t, db, project, models.DocumentTypePlan, "Usage", "two", first)
	design := createDocument(t, db, project, models.DocumentTypeDesign, "Audit", "design", first)

	own := homeOf(t, db, two)
	if homeOf(t, db, one) != first || own == first || own == 0 || homeOf(t, db, design) != first {
		t.Fatalf("homes = %d, %d, %d; first conversation %d", homeOf(t, db, one), own, homeOf(t, db, design), first)
	}
	view, err := db.PlanHome(ctx, own)
	if err != nil || view.AgentID != lead || view.ProjectID != project {
		t.Fatalf("own home = %+v, %v", view, err)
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
	if got := ids(own); !slices.Equal(got, []int64{two}) {
		t.Fatalf("shown in its own conversation = %v", got)
	}
}

func TestTheHomeOfAnUnfinishedPlanIsNeitherDeletedNorArchived(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "AEP")
	lead := seedRoleAgent(t, db, "alex", "Lead")
	home := directConversation(t, db, project, lead)
	plan, issue := approvedPlan(t, db, project, home, "Sessions")
	now := time.Now().UTC()
	archived := models.ConversationMetadata{ArchivedAt: &now}

	for name, remove := range map[string]func() error{
		"delete":  func() error { return db.DeleteAgentConversation(ctx, home) },
		"archive": func() error { return db.ArchiveConversation(ctx, home, archived) },
	} {
		var refused store.PlanHomeError
		if err := remove(); !errors.As(err, &refused) || !slices.Equal(refused.Plans, []string{"AEP-PLAN-1"}) {
			t.Fatalf("%s: err = %v", name, err)
		}
	}
	if view, err := db.PlanHome(ctx, home); err != nil || view.Archived {
		t.Fatalf("home = %+v, %v", view, err)
	}

	stored, err := db.Issue(ctx, issue)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CompleteIssueManually(ctx, issue, stored.Version, "done in test"); err != nil {
		t.Fatal(err)
	}
	if err := db.ArchiveConversation(ctx, home, archived); err != nil {
		t.Fatalf("archiving the home of a finished plan: %v", err)
	}
	if err := db.DeleteAgentConversation(ctx, home); err != nil {
		t.Fatalf("deleting the home of a finished plan: %v", err)
	}

	// A plan that lost its home can be given one, once its Lead is named.
	if homeOf(t, db, plan) != 0 {
		t.Fatalf("home = %d after the delete", homeOf(t, db, plan))
	}
	version := storedPlan(t, db, plan).Version
	var refused store.HomeRefusedError
	if err := db.SetPlanHome(ctx, api.SetHome{DocumentID: plan, Version: version}); !errors.As(err, &refused) {
		t.Fatalf("a new home without a Lead: %v", err)
	}
	if err := db.SetPlanHome(ctx, api.SetHome{DocumentID: plan, Version: version, AgentID: lead}); err != nil {
		t.Fatal(err)
	}
	if homeOf(t, db, plan) == 0 {
		t.Fatal("the plan has no home")
	}
}
