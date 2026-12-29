package execfixture

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-logr/logr/testr"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/memory"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

const (
	waitTimeout  = 60 * time.Second
	databaseFile = "runtime.sqlite"
)

type Options struct {
	AssigneeHarness    models.Harness
	ReviewerHarness    models.Harness
	AssigneeEffort     string
	ReviewerEffort     string
	Policy             models.WorkspacePolicy
	MCP                bool
	Limits             workflow.TurnLimits
	WriteEvents        func(context.Context, []models.ExecutionEvent) error
	Tracer             *tracing.Recorder
	Title, Description string
	Languages          []string
	Knowledge          []KnowledgeDoc
	Settings           func(next func(context.Context) (models.Settings, error)) func(context.Context) (models.Settings, error)
	Runtime            func(workflow.Runtime) workflow.Runtime
	Records            func(workflow.Store) workflow.Store
	Delivery           *Delivery
	RolePreferences    exemodels.RolePreferences
	// Notify is told when an issue changes, as the composition root tells
	// the plan orchestration.
	Notify func(issueID int64)
}

type Delivery struct {
	Git      delivery.Git
	Provider delivery.Provider
}

type KnowledgeDoc struct {
	ID, Path, Kind, Load, Status, Body string
	Roles, Languages, Capabilities     []string
}

type Seed struct {
	Dir       string        `json:"dir"`
	Repos     []string      `json:"repos"`
	IssueID   int64         `json:"issue_id"`
	Project   int64         `json:"project_id"`
	Assignee  models.Agent  `json:"assignee"`
	Reviewer  models.Agent  `json:"reviewer"`
	Harnesses SeededOptions `json:"harnesses"`
}

type SeededOptions struct {
	AssigneeHarness models.Harness `json:"assignee_harness"`
	ReviewerHarness models.Harness `json:"reviewer_harness"`
}

type Fixture struct {
	Seed

	DB            *sqlite.Store
	Core          coretest.Services
	Service       workflow.Service
	Conversations collaboration.Service
	Launcher      *runtime.Launcher
	Projects      project.Service
	Work          work.Service
	Deliveries    delivery.Service
	Agents        team.Service
	Memory        memory.Service
	Claude        *agentmock.Adapter
	Codex         *agentmock.Adapter

	options  Options
	runner   *runtime.Runner
	events   *store.EventWriter
	endpoint *mcp.Endpoint
	open     bool

	mu      sync.Mutex
	resolve func(harness models.Harness, model string) (string, error)
	version string
}

type settingsStore struct {
	workflow.Store
	read func(context.Context) (models.Settings, error)
}

func (s settingsStore) Settings(ctx context.Context) (models.Settings, error) { return s.read(ctx) }

func New(t *testing.T, options Options) *Fixture {
	t.Helper()
	seed := Create(t, t.TempDir(), options)
	return Open(t, seed, options)
}

func PassthroughLoginShell(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf %s \"$PATH\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", path)
}

func Create(t *testing.T, dir string, options Options) Seed {
	t.Helper()
	dir, err := filepath.EvalSymlinks(dir)
	must(t, "resolve fixture directory", err)
	options.AssigneeHarness = cmp.Or(options.AssigneeHarness, models.HarnessClaude)
	options.ReviewerHarness = cmp.Or(options.ReviewerHarness, models.HarnessCodex)
	options.Policy = cmp.Or(options.Policy, models.WorkspacePolicyIsolated)
	seed := Seed{
		Dir:       dir,
		Repos:     []string{filepath.Join(dir, "repo-primary"), filepath.Join(dir, "repo-secondary")},
		Harnesses: SeededOptions{AssigneeHarness: options.AssigneeHarness, ReviewerHarness: options.ReviewerHarness},
	}
	InitRepository(t, seed.Repos[0], map[string]string{".gitignore": ".worktrees/\n", "hello.txt": "before\n"})
	InitRepository(t, seed.Repos[1], map[string]string{".gitignore": ".worktrees/\n", "lib.txt": "v1\n"})
	knowledgeRoot := writeKnowledge(t, filepath.Join(dir, "knowledge-pack"), options.Knowledge)

	ctx := context.Background()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, databaseFile), sqlite.DefaultConfig())
	must(t, "open store", err)
	defer func() { must(t, "close seeding store", db.Close()) }()
	profile := func(name, username, role string, harness models.Harness, effort string) models.Agent {
		roleID, err := db.SaveRole(ctx, models.Role{Name: role, Instructions: "Act as " + role + ".", Status: models.RoleStatusActive})
		must(t, "save role", err)
		member := models.Agent{
			Name:     name,
			Username: username,
			RoleID:   roleID,
			Status:   models.AgentStatusActive,
			Harness:  harness,
			Model:    "Default",
			Effort:   effort,
			Metadata: models.AgentMetadata{KnowledgeRoot: knowledgeRoot, Languages: options.Languages},
		}
		member.ID, err = db.SaveAgent(ctx, member)
		must(t, "save agent", err)
		return member
	}
	seed.Assignee = profile("Dev Agent", "dev", "Developer", options.AssigneeHarness, options.AssigneeEffort)
	seed.Reviewer = profile("Rev Agent", "rev", "Reviewer", options.ReviewerHarness, options.ReviewerEffort)
	seed.Project, err = db.SaveProject(ctx, projectapi.Project{
		Project: models.Project{Name: "Fixture", Key: "FIX", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{
			{Name: "primary", LocalPath: seed.Repos[0]},
			{Name: "secondary", LocalPath: seed.Repos[1]},
		},
	})
	must(t, "save project", err)
	seed.IssueID, err = db.CreateIssue(ctx, models.Issue{
		ProjectID:       seed.Project,
		Title:           cmp.Or(options.Title, "Update greeting"),
		Description:     cmp.Or(options.Description, "Update hello.txt and lib.txt."),
		AssigneeID:      &seed.Assignee.ID,
		ReviewerID:      &seed.Reviewer.ID,
		Priority:        models.IssuePriorityHigh,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: options.Policy,
		CommitPolicy:    models.CommitPolicyNoCommits,
	})
	must(t, "save issue", err)
	return seed
}

func Open(t *testing.T, seed Seed, options Options) *Fixture {
	t.Helper()
	PassthroughLoginShell(t)
	f := &Fixture{
		Seed:    seed,
		Claude:  agentmock.NewClaude(),
		Codex:   agentmock.NewCodex(),
		options: options,
		resolve: func(_ models.Harness, model string) (string, error) {
			if model == "Default" {
				return "", nil
			}
			return model, nil
		},
	}
	f.start(t)
	t.Cleanup(func() { f.Close(t) })
	return f
}

func (f *Fixture) start(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	log := testr.New(t)
	var err error
	f.DB, err = sqlite.OpenStore(ctx, filepath.Join(f.Dir, databaseFile), sqlite.DefaultConfig())
	must(t, "open store", err)
	f.Core = coretest.NewServices(f.DB, log)
	_, err = f.Core.RecoverInterrupted(ctx)
	must(t, "recover interrupted turns", err)
	url := "http://127.0.0.1:1/mcp"
	if f.options.MCP {
		f.endpoint, err = mcp.Start(ctx, f.Core.Runtime, f.Core.Mailbox, memory.NewChats(memory.NewTurns(memory.New(f.DB, log), 0)), log)
		must(t, "start MCP endpoint", err)
		url = f.endpoint.URL
	}
	write := f.options.WriteEvents
	if write == nil {
		write = f.DB.WriteExecutionEvents
	}
	f.events, err = store.StartEventWriter(ctx, store.DefaultEventConfig(), write)
	must(t, "start event writer", err)
	f.runner, err = runtime.Start(ctx, runtime.Config{
		Service:      f.Core.Runtime,
		Participants: f.DB,
		MCPURL:       url,
		EvidenceDir:  filepath.Join(f.Dir, "evidence"),
		CLIDir:       filepath.Join(f.Dir, "bin"),
		Adapters:     []runtime.Adapter{f.Claude, f.Codex},
		Log:          log,
	})
	must(t, "start turn runner", err)
	f.Core.SetMessageNotifier(f.runner.NotifyMessage)
	f.Agents = team.New(f.DB, log)
	turns := workflow.Runtime(f.Core.Runtime)
	if f.options.Runtime != nil {
		turns = f.options.Runtime(turns)
	}
	var records workflow.Store = settingsStore{Store: f.DB, read: f.settingsReader()}
	if f.options.Records != nil {
		records = f.options.Records(records)
	}
	var delivering workflow.Deliveries
	if d := f.options.Delivery; d != nil {
		var git delivery.Git = workspace.Git{}
		if d.Git != nil {
			git = d.Git
		}
		f.Deliveries, err = delivery.New(ctx, delivery.Config{
			Store:    f.DB,
			Git:      git,
			Provider: d.Provider,
			PatchDir: filepath.Join(f.Dir, "evidence"),
			Log:      log,
		})
		must(t, "create delivery service", err)
		delivering = f.Deliveries
	}
	f.Memory = memory.New(f.DB, log)
	f.Service, err = workflow.New(ctx, workflow.Config{
		Deliveries: delivering,
		Turns:      f.runner,
		Runtime:    turns,
		Mailbox:    f.Core.Mailbox,
		Store:      records,
		Events:     f.events,
		Context:    runtime.NewContextBuilder(f.DB, knowledge.BuildKnowledgeContext),
		Launcher:   runtime.NewLauncher(records.Settings, f.options.RolePreferences),
		Harness: func(_ context.Context, harness models.Harness, model string) (agent.Binary, string, error) {
			f.mu.Lock()
			resolve, version := f.resolve, cmp.Or(f.version, "mock-1")
			f.mu.Unlock()
			resolved, err := resolve(harness, model)
			kind := KindOf(harness)
			return agent.Binary{Kind: kind, Path: "/mock/" + version + "/" + string(kind), Version: version}, resolved, err
		},
		EvidenceDir: filepath.Join(f.Dir, "evidence"),
		Notify:      f.options.Notify,
		Limits:      f.options.Limits,
		Log:         log,
		Tracer:      f.options.Tracer,
		Memory:      f.Memory,
	})
	must(t, "start issue service", err)
	f.Conversations = f.Core.Mailbox
	f.Launcher = runtime.NewLauncher(f.settingsReader(), f.options.RolePreferences)
	f.Projects = project.New(f.DB, log)
	f.Work = work.New(f.DB, f.Service, log)
	f.runner.OnMessage(f.Service.ExecutionChanged)
	if f.Deliveries != nil {
		must(t, "start delivery service", f.Deliveries.Start())
	}
	f.open = true
}

func KindOf(harness models.Harness) agent.Kind {
	if harness == models.HarnessCodex {
		return agent.Codex
	}
	return agent.Claude
}

func (f *Fixture) settingsReader() func(context.Context) (models.Settings, error) {
	if f.options.Settings == nil {
		return f.DB.Settings
	}
	return f.options.Settings(f.DB.Settings)
}

func (f *Fixture) SetBudget(t *testing.T, cents int64, enforcement models.BudgetEnforcement) {
	t.Helper()
	f.saveDesktop(t, func(desktop *models.DesktopSettings) {
		desktop.BudgetCents, desktop.BudgetEnforcement = cents, enforcement
	})
}

func (f *Fixture) SetNativeProfile(t *testing.T, profile models.NativeProfile) {
	t.Helper()
	f.saveDesktop(t, func(desktop *models.DesktopSettings) { desktop.NativeProfile = profile })
}

// SetClaudeIsolation stores the Owner's native harness choice through the
// configuration service, the same path the Settings page uses.
func (f *Fixture) SetClaudeIsolation(t *testing.T, mode models.ClaudeIsolation, levers ...string) {
	t.Helper()
	_, err := configuration.New(f.DB, testr.New(t)).SaveClaudeIsolation(context.Background(), mode, levers)
	must(t, "save native harness choice", err)
}

// SetLaunchPolicy stores the Owner's launch policies through the configuration service.
func (f *Fixture) SetLaunchPolicy(t *testing.T, requireExclusions, inlineChatKnowledge bool) {
	t.Helper()
	_, err := configuration.New(f.DB, testr.New(t)).SaveLaunchPolicy(context.Background(), requireExclusions, inlineChatKnowledge)
	must(t, "save launch policy", err)
}

func (f *Fixture) saveDesktop(t *testing.T, change func(*models.DesktopSettings)) {
	t.Helper()
	_, err := f.DB.UpdateSettings(context.Background(), func(settings *models.Settings) error {
		if settings.Metadata.Desktop.Currency == "" {
			settings.Metadata.Desktop = models.DefaultDesktopSettings()
		}
		change(&settings.Metadata.Desktop)
		return nil
	})
	must(t, "save desktop settings", err)
}

// SetVersion updates the installed harnesses, which also moves their binaries.
func (f *Fixture) SetVersion(version string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.version = version
}

func (f *Fixture) SetResolver(resolve func(harness models.Harness, model string) (string, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolve = resolve
}

func (f *Fixture) Close(t *testing.T) {
	t.Helper()
	if !f.open {
		return
	}
	f.open = false
	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
	f.runner.Drain()
	if err := f.Service.Close(ctx); err != nil {
		t.Errorf("close issue service: %v", err)
	}
	if f.Deliveries != nil {
		if err := f.Deliveries.Close(ctx); err != nil {
			t.Errorf("close delivery service: %v", err)
		}
		f.Deliveries = nil
	}
	f.runner.Close()
	if f.endpoint != nil {
		if err := f.endpoint.Close(ctx); err != nil {
			t.Errorf("close MCP endpoint: %v", err)
		}
		f.endpoint = nil
	}
	if err := f.events.Close(ctx); err != nil && f.options.WriteEvents == nil {
		t.Errorf("close event writer: %v", err)
	}
	if err := f.DB.Close(); err != nil {
		t.Errorf("close store: %v", err)
	}
}

func (f *Fixture) Restart(t *testing.T) {
	t.Helper()
	f.Close(t)
	f.start(t)
}

func (f *Fixture) AssigneeAdapter() *agentmock.Adapter { return f.adapter(f.Harnesses.AssigneeHarness) }

func (f *Fixture) ReviewerAdapter() *agentmock.Adapter { return f.adapter(f.Harnesses.ReviewerHarness) }

func (f *Fixture) adapter(harness models.Harness) *agentmock.Adapter {
	if harness == models.HarnessCodex {
		return f.Codex
	}
	return f.Claude
}

func (f *Fixture) Start(t *testing.T) executionapi.Execution {
	t.Helper()
	view, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID})
	must(t, "start issue", err)
	return view
}

func (f *Fixture) View(t *testing.T) executionapi.Execution {
	t.Helper()
	return f.ViewIssue(t, f.IssueID)
}

func (f *Fixture) ViewIssue(t *testing.T, issueID int64) executionapi.Execution {
	t.Helper()
	view, err := f.Service.Get(context.Background(), issueID)
	must(t, "get execution", err)
	return view
}

func (f *Fixture) StartIssue(t *testing.T, issueID int64, fresh bool) executionapi.Execution {
	t.Helper()
	view, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: issueID, Fresh: fresh})
	must(t, "start issue", err)
	return view
}

func (f *Fixture) Wait(t *testing.T, want models.ExecutionPhase) executionapi.Execution {
	t.Helper()
	return f.WaitIssue(t, f.IssueID, want)
}

func (f *Fixture) WaitIssue(t *testing.T, issueID int64, want models.ExecutionPhase) executionapi.Execution {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		view := f.ViewIssue(t, issueID)
		if !view.Active {
			if view.Phase != want {
				t.Fatalf("phase = %s (error %q), want %s; messages=%q", view.Phase, view.Metadata.Error, want, f.Contents(t, issueID))
			}
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("execution still active in %s: %s", view.Phase, view.Metadata.Detail)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *Fixture) WaitIdle(t *testing.T) executionapi.Execution {
	t.Helper()
	return f.WaitIssueIdle(t, f.IssueID)
}

func (f *Fixture) WaitIssueIdle(t *testing.T, issueID int64) executionapi.Execution {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		view := f.ViewIssue(t, issueID)
		if !view.Active {
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("execution of issue %d still active in %s: %s", issueID, view.Phase, view.Metadata.Detail)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func (f *Fixture) Conversation(t *testing.T, issueID int64, attempt int) []collaborationapi.Message {
	t.Helper()
	page, err := f.Conversations.Conversation(context.Background(), f.projectOf(t, issueID),
		collaborationapi.ConversationQuery{IssueID: issueID, AttemptNumber: attempt, Limit: collaborationapi.MaxReadLimit})
	must(t, "read conversation", err)
	return page.Messages
}

func (f *Fixture) Contents(t *testing.T, issueID int64) []string {
	t.Helper()
	messages := f.Conversation(t, issueID, 0)
	out := make([]string, len(messages))
	for i, message := range messages {
		out[i] = message.Sender + " to " + message.Recipient + ": " + message.Content
	}
	return out
}

type Note struct{ Kind, Text string }

func (f *Fixture) Notes(t *testing.T, issueID int64) []Note {
	t.Helper()
	var out []Note
	for _, message := range f.Conversation(t, issueID, 0) {
		if message.SenderType != models.SenderTypeSystem || message.Key == nil {
			continue
		}
		_, kind, _ := strings.Cut(*message.Key, ":")
		if end := strings.IndexAny(kind, "-:"); end >= 0 {
			kind = kind[:end]
		}
		out = append(out, Note{Kind: kind, Text: message.Content})
	}
	return out
}

func (f *Fixture) Reviews(t *testing.T, issueID int64) []collaborationapi.Message {
	t.Helper()
	var out []collaborationapi.Message
	for _, message := range f.Conversation(t, issueID, 0) {
		if message.Type == models.MessageTypeReview {
			out = append(out, message)
		}
	}
	return out
}

func Completions(issue workapi.Issue) []models.IssueActivity {
	var out []models.IssueActivity
	for _, activity := range issue.Activities {
		if activity.Kind == models.IssueActivityKindCompletedManually {
			out = append(out, activity)
		}
	}
	return out
}

func (f *Fixture) projectOf(t *testing.T, issueID int64) int64 {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), issueID)
	must(t, "read issue", err)
	return issue.ProjectID
}

func (f *Fixture) Issue(t *testing.T) models.Issue {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), f.IssueID)
	must(t, "read issue", err)
	return issue.Issue
}

func (f *Fixture) IssueStatus(t *testing.T) models.IssueStatus {
	t.Helper()
	return f.Issue(t).Status
}

func (f *Fixture) SQL(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.Dir, databaseFile))
	must(t, "open raw reader", err)
	t.Cleanup(func() { must(t, "close raw reader", db.Close()) })
	return db
}

type Lifecycle struct {
	Phase    models.ExecutionPhase
	Status   string
	Sessions map[models.SessionStatus]int
	Turns    int
}

func (f *Fixture) Lifecycle(t *testing.T, executionID int64) Lifecycle {
	t.Helper()
	db := f.SQL(t)
	out := Lifecycle{Sessions: map[models.SessionStatus]int{}}
	must(t, "read execution phase", db.QueryRow(`SELECT phase, CASE phase WHEN 'ACCEPTED' THEN 'DONE' WHEN 'CANCELLED' THEN 'CANCELLED' ELSE 'ACTIVE' END
		FROM executions WHERE id = ?`, executionID).Scan(&out.Phase, &out.Status))
	rows, err := db.Query(`SELECT s.status, COUNT(*) FROM execution_sessions s JOIN execution_participants p ON p.id = s.participant_id
		WHERE p.execution_id = ? GROUP BY s.status`, executionID)
	must(t, "read session states", err)
	defer func() { must(t, "close session rows", rows.Close()) }()
	for rows.Next() {
		var status models.SessionStatus
		var n int
		must(t, "scan session state", rows.Scan(&status, &n))
		out.Sessions[status] = n
	}
	must(t, "iterate session states", rows.Err())
	must(t, "count turns", db.QueryRow(`SELECT COUNT(*) FROM execution_turns t JOIN execution_sessions s ON s.id = t.session_id
		JOIN execution_participants p ON p.id = s.participant_id WHERE p.execution_id = ?`, executionID).Scan(&out.Turns))
	return out
}

func InitRepository(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	must(t, "create repository", os.MkdirAll(dir, 0o700))
	for name, content := range files {
		must(t, "create repository directory", os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o700))
		must(t, "write repository file", os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600))
	}
	Git(t, dir, "init", "--quiet")
	Git(t, dir, "add", ".")
	Git(t, dir, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "init")
}

func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", args...)
	command.Dir = dir
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func writeKnowledge(t *testing.T, root string, docs []KnowledgeDoc) string {
	t.Helper()
	if len(docs) == 0 {
		docs = []KnowledgeDoc{{
			ID:     "dna",
			Path:   "knowledge/ENGINEERING.md",
			Kind:   "engineering",
			Load:   "bootstrap",
			Status: "approved",
			Body:   "# Engineering DNA\nVerify everything.",
		}}
	}
	entries := make([]map[string]any, 0, len(docs))
	for _, doc := range docs {
		full := filepath.Join(root, filepath.FromSlash(doc.Path))
		must(t, "create knowledge directory", os.MkdirAll(filepath.Dir(full), 0o700))
		must(t, "write knowledge document", os.WriteFile(full, []byte(doc.Body), 0o600))
		entries = append(entries, map[string]any{
			"id": doc.ID, "path": doc.Path, "kind": doc.Kind, "load": doc.Load, "status": cmp.Or(doc.Status, "approved"),
			"roles": nonNil(doc.Roles), "languages": nonNil(doc.Languages), "capabilities": nonNil(doc.Capabilities),
		})
	}
	manifest := map[string]any{"schemaVersion": 1, "id": "engineering-knowledge", "version": "1.0.0", "status": "approved", "entries": entries}
	raw, err := json.Marshal(manifest)
	must(t, "encode manifest", err)
	must(t, "write manifest", os.WriteFile(filepath.Join(root, "manifest.json"), raw, 0o600))
	return root
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func must(t *testing.T, step string, err error) {
	t.Helper()
	if err != nil && !errors.Is(err, context.Canceled) {
		t.Fatalf("%s: %v", step, err)
	}
}
