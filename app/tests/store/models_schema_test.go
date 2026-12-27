package store_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	gormsqlite "gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

var (
	at     = time.Date(2026, 12, 13, 9, 30, 15, 123456000, time.UTC)
	later  = at.Add(time.Minute)
	number = int64(7)
)

type graph struct {
	repository   models.Repository
	project      models.Project
	link         models.ProjectRepository
	role         models.Role
	agent        models.Agent
	reviewer     models.Agent
	knowledge    models.Knowledge
	settings     models.Settings
	issue        models.Issue
	comment      models.IssueComment
	activity     models.IssueActivity
	execution    models.Execution
	attempt      models.ExecutionAttempt
	participant  models.ExecutionParticipant
	session      models.ExecutionSession
	turn         models.ExecutionTurn
	event        models.ExecutionEvent
	conversation models.Conversation
	message      models.Message
	turnUsage    models.Usage
	delivery     models.Delivery
	deliveryRepo models.DeliveryRepository
	deliveryLog  models.DeliveryEvent
}

type creator interface{ Create(*gorm.DB) error }

func openSchema(t *testing.T) (*sql.DB, *gorm.DB) {
	t.Helper()
	ctx := context.Background()
	raw, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "schema.db"))
	if err != nil {
		t.Fatalf("open the target schema: %v", err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	orm, err := gorm.Open(gormsqlite.Dialector{DriverName: "sqlite", Conn: raw}, &gorm.Config{
		SkipDefaultTransaction: true,
		Logger:                 logger.Discard,
	})
	if err != nil {
		t.Fatalf("bind gorm to the connection: %v", err)
	}
	return raw, orm
}

func create(t *testing.T, orm *gorm.DB, rows ...creator) {
	t.Helper()
	for _, row := range rows {
		if err := row.Create(orm); err != nil {
			t.Fatalf("insert %T: %v", row, err)
		}
	}
}

func seed(t *testing.T, orm *gorm.DB) graph {
	t.Helper()
	var g graph
	g.repository = models.Repository{Name: "api", LocalPath: "/work/api", CreatedAt: at, UpdatedAt: later}
	g.project = models.Project{
		Name:           "Antra",
		Description:    "Agentic engineering",
		Key:            "AEP",
		DeliveryPolicy: models.DeliveryPolicyPullRequests,
		Metadata: models.ProjectMetadata{
			Profile:      models.ProjectProfile{Application: "desktop", Languages: "Go"},
			Knowledge:    map[string]string{"pack": "engineering"},
			Sources:      map[string][]string{"docs": {"https://example.com/spec"}},
			Tools:        map[string]models.ProjectTool{"github": {Enabled: true, Notes: "PRs only"}},
			Environments: []models.ProjectEnvironment{{Name: "staging", Access: models.EnvironmentAccessReadOnly, Target: "https://staging.example.com"}},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	g.role = models.Role{
		Name:         "Developer",
		Instructions: "Verify changes before delivery",
		Status:       models.RoleStatusActive,
		Metadata: models.RoleMetadata{
			Import:          &models.RoleImport{SourceID: "pack", StableID: "developer", Version: "1.0.0", Checksum: "ab12"},
			SkillExclusions: map[models.Harness][]string{models.HarnessClaude: {"review"}},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.repository, &g.project, &g.role)

	g.link = models.ProjectRepository{ProjectID: g.project.ID, RepositoryID: g.repository.ID, CreatedAt: at}
	g.agent = models.Agent{
		Username: "emma",
		Name:     "Emma",
		RoleID:   g.role.ID,
		Status:   models.AgentStatusActive,
		Harness:  models.HarnessClaude,
		Model:    "sonnet",
		Effort:   "high",
		Metadata: models.AgentMetadata{
			KnowledgeRoot:  "/knowledge",
			Languages:      []string{"go"},
			Assigned:       []string{"standards.go.STANDARD.md"},
			AssignedGroups: []string{"quality"},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	g.reviewer = models.Agent{Username: "rita", Name: "Rita", RoleID: g.role.ID, Status: models.AgentStatusActive, Harness: models.HarnessCodex, CreatedAt: at, UpdatedAt: later}
	g.knowledge = models.Knowledge{Name: "Release checklist", Status: models.KnowledgeStatusDraft, Content: "# Release", CreatedAt: at, UpdatedAt: later}
	g.settings = models.Settings{
		ID:        1,
		ProjectID: &g.project.ID,
		Metadata: models.SettingsMetadata{
			Desktop: models.DesktopSettings{
				BudgetCents:       1000,
				Currency:          "USD",
				BudgetEnforcement: models.BudgetEnforcementHard,
				NativeProfile:     models.NativeProfileLean,
				KnowledgeLoading:  models.KnowledgeLoadingManifestFirst,
			},
			HarnessPaths:    map[models.Harness]string{models.HarnessClaude: "/usr/local/bin/claude"},
			KnowledgeSource: &models.KnowledgeSource{Root: "/knowledge", Ref: "main", Manifest: "manifest.json"},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.link, &g.agent, &g.reviewer, &g.knowledge, &g.settings)

	g.issue = models.Issue{
		Key:             "AEP-12",
		ProjectID:       g.project.ID,
		AssigneeID:      &g.agent.ID,
		ReviewerID:      &g.reviewer.ID,
		Title:           "Add retry handling",
		Description:     "Retry transient failures",
		Priority:        models.IssuePriorityHigh,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyAllowCommits,
		DependsOn:       []int64{41},
		Version:         1,
		CreatedAt:       at,
		UpdatedAt:       later,
	}
	create(t, orm, &g.issue)

	commentKey := "req-1"
	g.comment = models.IssueComment{IssueID: g.issue.ID, Key: &commentKey, Actor: models.ActorHuman, Content: "Please verify retry safety", CreatedAt: at}
	g.activity = models.IssueActivity{
		IssueID:   g.issue.ID,
		Kind:      models.IssueActivityKindStatusChanged,
		Actor:     models.ActorHuman,
		Metadata:  models.IssueActivityMetadata{From: models.IssueStatusTodo, To: models.IssueStatusDone, Override: true, Reason: "done elsewhere"},
		CreatedAt: at,
	}
	g.execution = models.Execution{
		IssueID: g.issue.ID,
		Phase:   models.ExecutionPhaseRunning,
		Version: 1,
		Metadata: models.ExecutionMetadata{
			Request: models.ExecutionRequest{
				Title:           "Add retry handling",
				AssigneeID:      g.agent.ID,
				ReviewerID:      g.reviewer.ID,
				WorkspacePolicy: models.WorkspacePolicyIsolated,
				CommitPolicy:    models.CommitPolicyAllowCommits,
			},
			Repositories: []models.ExecutionRepository{{RepositoryID: g.repository.ID, Base: "8a1b", Dir: "/work/api", Branch: "ae/aep-12"}},
			Cause:        models.ExecutionCauseBudget,
			Verdict:      models.ReviewVerdictApproved,
			CommentReceipts: map[string]models.CommentReceipt{
				"req-1": {Checksum: "c1", Delivery: models.MessageDeliveryQueued, Recipients: []string{"emma"}},
			},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.comment, &g.activity, &g.execution)

	attemptKey := "start-1"
	g.attempt = models.ExecutionAttempt{ExecutionID: g.execution.ID, Number: 1, Key: &attemptKey, Status: models.AttemptStatusInProgress, CreatedAt: at, UpdatedAt: later}
	g.participant = models.ExecutionParticipant{
		ExecutionID: g.execution.ID,
		AgentID:     g.agent.ID,
		Username:    "emma",
		Harness:     models.HarnessClaude,
		Duty:        models.DutyAssignee,
		Workdir:     "/work/api",
		Metadata: models.ParticipantMetadata{
			AgentName:   "Emma",
			Role:        "Developer",
			Model:       "sonnet",
			ContextText: "bootstrap",
			Context:     models.ParticipantContext{LoadedDocuments: []string{"a.md"}, RoleBytes: 120, KnowledgeBytes: 900, BuiltAt: at},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.attempt, &g.participant)

	g.session = models.ExecutionSession{
		ParticipantID:   g.participant.ID,
		NativeSessionID: "b2c1d4",
		Status:          models.SessionStatusActive,
		Workdir:         "/work/api",
		Metadata:        models.SessionMetadata{BinaryPath: "/usr/local/bin/claude", BinaryVersion: "2.1.59"},
		CreatedAt:       at,
		UpdatedAt:       later,
	}
	create(t, orm, &g.session)

	exit := 0
	g.turn = models.ExecutionTurn{
		SessionID: g.session.ID,
		AttemptID: g.attempt.ID,
		Trigger:   models.TurnTriggerStart,
		Status:    models.TurnStatusSucceeded,
		Prompt:    "Implement it",
		FinalText: "Done",
		Metadata: models.TurnMetadata{
			Launch:   models.TurnLaunch{Model: "sonnet", Effort: "high", AssignedGroups: []string{"quality"}},
			ExitCode: &exit,
			LogPath:  "/logs/1",
		},
		CreatedAt: at,
		UpdatedAt: later,
		EndedAt:   &later,
	}
	create(t, orm, &g.turn)

	g.event = models.ExecutionEvent{
		TurnID:     g.turn.ID,
		Sequence:   1,
		Kind:       "item.completed",
		Payload:    []models.ExecutionObservation{{Kind: models.ObservationKindCommand, Command: "go test ./...", ExitCode: &exit, Succeeded: true}},
		OccurredAt: at,
	}
	g.conversation = models.Conversation{
		RefID: strconv.FormatInt(g.issue.ID, 10),
		Type:  models.ConversationTypeIssue,
		Metadata: models.ConversationMetadata{
			RepositoryDir: "/work/api",
			LatestSession: &models.LatestSession{SessionID: "s-1", Scope: "issue", ContextSize: 200000, ContextUsed: 1200},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.event, &g.conversation)

	messageKey, checksum := "review-1", "sum"
	g.message = models.Message{
		ConversationID: g.conversation.ID,
		ExecutionID:    &g.execution.ID,
		AttemptID:      &g.attempt.ID,
		TurnID:         &g.turn.ID,
		Key:            &messageKey,
		Checksum:       &checksum,
		Type:           models.MessageTypeReview,
		Verdict:        models.ReviewVerdictChangesRequested,
		SenderType:     models.SenderTypeAgent,
		Sender:         "rita",
		Recipient:      "emma",
		Content:        "Two defects",
		Metadata: models.MessageMetadata{
			Review:     &models.MessageReview{Summary: "Two defects", Verification: "go test ./..."},
			Deliveries: []models.MessageDelivery{{Recipient: "emma", Status: models.MessageDeliveryDelivered, TurnID: &g.turn.ID}},
			Blocks:     []models.MessageBlock{{Kind: models.MessageBlockKindTool, ID: "t1", Label: "git diff", Status: models.MessageBlockStatusCompleted}},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.message)

	cost, uncached := int64(3100), int64(1200)
	g.turnUsage = models.Usage{
		TurnID:               &g.turn.ID,
		Harness:              models.HarnessClaude,
		Model:                "sonnet",
		UncachedInput:        &uncached,
		Output:               &number,
		CostMicroUSD:         &cost,
		CostKind:             models.UsageCostKindEstimated,
		Coverage:             models.UsageCoveragePartial,
		NormalizationVersion: 2,
		Metadata:             models.UsageMetadata{Cumulative: &models.UsageCounters{Output: &number, CostMicroUSD: &cost}},
		CreatedAt:            at,
	}
	g.delivery = models.Delivery{
		AttemptID:        g.attempt.ID,
		Policy:           models.DeliveryPolicyPullRequests,
		Status:           models.DeliveryStatusRunning,
		RemoteAuthorized: true,
		PlanRevision:     "9f2c",
		Version:          1,
		Subject:          "AEP-12: Retry",
		CreatedAt:        at,
		UpdatedAt:        later,
	}
	create(t, orm, &g.turnUsage, &g.delivery)

	g.deliveryRepo = models.DeliveryRepository{
		DeliveryID:     g.delivery.ID,
		RepositoryID:   g.repository.ID,
		Status:         models.DeliveryRepositoryStatusRunning,
		Path:           "/work/api",
		BaseCommit:     "8a1b",
		SnapshotCommit: "3f1a",
		PatchChecksum:  "ab12",
		TargetBranch:   "main",
		DeliveryBranch: "delivery/aep-12-a1-api",
		Version:        1,
		Metadata: models.DeliveryRepositoryMetadata{
			Recovery: &models.DeliveryRecovery{Class: models.RecoveryClassRetryable, FailureReason: "remote rejected"},
			Operations: map[models.DeliveryOperationKind]models.DeliveryOperationState{
				models.DeliveryOperationKindPush: {
					Status:    models.DeliveryOperationStatusSucceeded,
					Intent:    models.DeliveryOperationData{Branch: "delivery/aep-12-a1-api", At: at},
					Result:    &models.DeliveryOperationData{Commit: "c7d2", At: later},
					Attempts:  1,
					CreatedAt: at,
					UpdatedAt: later,
				},
			},
		},
		CreatedAt: at,
		UpdatedAt: later,
	}
	create(t, orm, &g.deliveryRepo)

	g.deliveryLog = models.DeliveryEvent{
		DeliveryID:           g.delivery.ID,
		DeliveryRepositoryID: &g.deliveryRepo.ID,
		Kind:                 models.DeliveryEventKindPROpened,
		Actor:                models.ActorRuntime,
		Summary:              "Opened draft pull request #57.",
		CreatedAt:            at,
	}
	create(t, orm, &g.deliveryLog)
	return g
}

func sameJSON(t *testing.T, name string, want, got any) {
	t.Helper()
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	gotJSON, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(wantJSON) != string(gotJSON) {
		t.Errorf("%s did not round-trip\nwant %s\n got %s", name, wantJSON, gotJSON)
	}
}

func TestEveryModelRoundTripsThroughTheTargetSchema(t *testing.T) {
	ctx := context.Background()
	_, orm := openSchema(t)
	g := seed(t, orm)

	var project models.Project
	if err := models.NewProjectQuerySet(ctx, orm).KeyEq("AEP").One(&project); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "project", g.project, project)

	var repository models.Repository
	if err := models.NewRepositoryQuerySet(ctx, orm).IDEq(g.repository.ID).One(&repository); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "repository", g.repository, repository)

	var link models.ProjectRepository
	if err := models.NewProjectRepositoryQuerySet(ctx, orm).IDEq(g.link.ID).One(&link); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "project repository", g.link, link)

	var role models.Role
	if err := models.NewRoleQuerySet(ctx, orm).IDEq(g.role.ID).One(&role); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "role", g.role, role)

	var agent models.Agent
	if err := models.NewAgentQuerySet(ctx, orm).IDEq(g.agent.ID).One(&agent); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "agent", g.agent, agent)

	var knowledge models.Knowledge
	if err := models.NewKnowledgeQuerySet(ctx, orm).IDEq(g.knowledge.ID).One(&knowledge); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "knowledge", g.knowledge, knowledge)

	var settings models.Settings
	if err := models.NewSettingsQuerySet(ctx, orm).IDEq(1).One(&settings); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "settings", g.settings, settings)

	var issue models.Issue
	if err := models.NewIssueQuerySet(ctx, orm).KeyEq("AEP-12").One(&issue); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "issue", g.issue, issue)

	var comment models.IssueComment
	if err := models.NewIssueCommentQuerySet(ctx, orm).IDEq(g.comment.ID).One(&comment); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "issue comment", g.comment, comment)

	var activity models.IssueActivity
	if err := models.NewIssueActivityQuerySet(ctx, orm).IDEq(g.activity.ID).One(&activity); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "issue activity", g.activity, activity)

	var execution models.Execution
	if err := models.NewExecutionQuerySet(ctx, orm).IDEq(g.execution.ID).One(&execution); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "execution", g.execution, execution)

	var attempt models.ExecutionAttempt
	if err := models.NewExecutionAttemptQuerySet(ctx, orm).IDEq(g.attempt.ID).One(&attempt); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "attempt", g.attempt, attempt)

	var participant models.ExecutionParticipant
	if err := models.NewExecutionParticipantQuerySet(ctx, orm).IDEq(g.participant.ID).One(&participant); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "participant", g.participant, participant)

	var session models.ExecutionSession
	if err := models.NewExecutionSessionQuerySet(ctx, orm).IDEq(g.session.ID).One(&session); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "session", g.session, session)

	var turn models.ExecutionTurn
	if err := models.NewExecutionTurnQuerySet(ctx, orm).IDEq(g.turn.ID).One(&turn); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "turn", g.turn, turn)

	var event models.ExecutionEvent
	if err := models.NewExecutionEventQuerySet(ctx, orm).IDEq(g.event.ID).One(&event); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "event", g.event, event)

	var conversation models.Conversation
	if err := models.NewConversationQuerySet(ctx, orm).IDEq(g.conversation.ID).One(&conversation); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "conversation", g.conversation, conversation)

	var message models.Message
	if err := models.NewMessageQuerySet(ctx, orm).IDEq(g.message.ID).One(&message); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "message", g.message, message)

	var usage models.Usage
	if err := models.NewUsageQuerySet(ctx, orm).IDEq(g.turnUsage.ID).One(&usage); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "usage", g.turnUsage, usage)

	var delivery models.Delivery
	if err := models.NewDeliveryQuerySet(ctx, orm).IDEq(g.delivery.ID).One(&delivery); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "delivery", g.delivery, delivery)

	var deliveryRepo models.DeliveryRepository
	if err := models.NewDeliveryRepositoryQuerySet(ctx, orm).IDEq(g.deliveryRepo.ID).One(&deliveryRepo); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "delivery repository", g.deliveryRepo, deliveryRepo)

	var deliveryLog models.DeliveryEvent
	if err := models.NewDeliveryEventQuerySet(ctx, orm).IDEq(g.deliveryLog.ID).One(&deliveryLog); err != nil {
		t.Fatal(err)
	}
	sameJSON(t, "delivery event", g.deliveryLog, deliveryLog)
}

func TestTheTargetSchemaIsConsistent(t *testing.T) {
	raw, orm := openSchema(t)
	seed(t, orm)
	var violations int
	if err := raw.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
		t.Fatal(err)
	}
	if violations != 0 {
		t.Errorf("foreign_key_check reported %d violations", violations)
	}
	var integrity string
	if err := raw.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatal(err)
	}
	if integrity != "ok" {
		t.Errorf("integrity_check = %q", integrity)
	}
}
