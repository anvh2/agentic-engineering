// Package execfixture drives issue executions end to end with agentmock in
// place of the native CLIs: real SQLite, real Git worktrees, the real turn
// runner and, optionally, the real MCP transport.
package execfixture

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/mcp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/go-logr/logr/testr"
	"github.com/google/uuid"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"

	"github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"

	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"

	wfmodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracing"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"

	"github.com/anvh2/agentic-engineering/app/internal/service/team"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
	"github.com/anvh2/agentic-engineering/app/internal/store"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

const waitTimeout = 60 * time.Second

// Options describe one fixture. Zero values give a Claude assignee, a Codex
// reviewer, two repositories in isolated worktrees and the in-process
// collaboration transport.
type Options struct {
	AssigneeHarness string
	ReviewerHarness string
	AssigneeEffort  string
	ReviewerEffort  string
	Policy          workmodel.WorkspacePolicy
	// MCP serves the real loopback MCP endpoint and makes mock agents use it.
	MCP       bool
	Heartbeat time.Duration
	// Limits bound each native turn; zero fields keep the defaults.
	Limits workflow.TurnLimits
	// WriteEvents replaces the event persistence, to inject failures.
	WriteEvents func(context.Context, []wfmodel.ExecutionEvent) error
	// Tracer records execution telemetry; nil leaves tracing off.
	Tracer *tracing.Recorder
	// Title and Description replace the default issue text. Knowledge
	// selection reads the title and description, so they steer on-demand discovery.
	Title, Description string
	// Languages are applied to both Team agents; standards for a language are
	// only discoverable by agents that work in it.
	Languages []string
	// Knowledge replaces the default one-document pack.
	Knowledge []KnowledgeDoc
	// Settings wraps the desktop settings reader, to inject read failures.
	Settings func(next func(context.Context) (configuration.DesktopSettings, error)) func(context.Context) (configuration.DesktopSettings, error)
	// Store wraps the issue-facing collaboration service for error-path tests.
	Runtime func(workflow.Runtime) workflow.Runtime
	// Durable wraps the execution checkpoint store, to inject write failures.
	Durable func(workflow.Records) workflow.Records
	// Delivery turns on Delivery Management with these boundaries. Nil leaves
	// acceptance without delivery.
	Delivery *Delivery
	// RolePreferences supplies explicit role launch overrides, as the
	// Environment Doctor's role preferences would. Nil keeps native defaults.
	RolePreferences runtimeapi.RolePreferences
}

// Delivery names the boundaries of Delivery Management. A nil Git is the real
// Git; the provider is always supplied, never a real remote.
type Delivery struct {
	Git      delivery.Git
	Provider delivery.Provider
}

// KnowledgeDoc is one document of a fixture knowledge pack.
type KnowledgeDoc struct {
	ID, Path, Kind, Load, Status, Body string
	Roles, Languages, Capabilities     []string
}

// Seed identifies a fixture's durable records so that another process, or a
// restarted application, can open the same data.
type Seed struct {
	Dir       string          `json:"dir"`
	Repos     []string        `json:"repos"`
	IssueID   string          `json:"issueId"`
	Project   string          `json:"project"`
	Assignee  teamapi.Profile `json:"assignee"`
	Reviewer  teamapi.Profile `json:"reviewer"`
	Harnesses seededOptions   `json:"harnesses"`
}

type seededOptions struct {
	AssigneeHarness string `json:"assigneeHarness"`
	ReviewerHarness string `json:"reviewerHarness"`
}

// Fixture is one running application instance over a seeded directory.
type Fixture struct {
	Seed

	DB            *sqlite.Store
	Core          coretest.Services
	Service       *workflow.Service
	Conversations *collaboration.Conversations
	// Launcher previews launches with the same settings and preferences.
	Launcher *runtime.Launcher
	// Projects and Work are the board modules over the same store.
	Projects *project.Service
	Work     *work.Service
	// Deliveries is nil unless Options.Delivery is set.
	Deliveries *delivery.Service
	Agents     *team.Registry
	Claude     *agentmock.Adapter
	Codex      *agentmock.Adapter

	options  Options
	runner   *execruntime.Runner
	events   *store.EventWriter
	endpoint *mcp.Endpoint
	open     bool

	mu      sync.Mutex
	resolve func(harness, model string) (string, error)
}

// New seeds a temporary directory and opens the application over it.
func New(t *testing.T, options Options) *Fixture {
	t.Helper()
	seed := Create(t, t.TempDir(), options)
	return Open(t, seed, options)
}

// PassthroughLoginShell makes the shell whose PATH the Codex preflight probes
// print the PATH it receives. Scenarios then do not depend on a developer
// machine's /etc/paths.d reordering the toolchain; a scenario that tests the
// reordering sets its own SHELL afterwards.
func PassthroughLoginShell(t *testing.T) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nprintf %s \"$PATH\"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", path)
}

// Create writes repositories, knowledge, Team, project and issue records.
func Create(t *testing.T, dir string, options Options) Seed {
	t.Helper()
	// Git reports canonical paths, and macOS temporary directories are links.
	dir, err := filepath.EvalSymlinks(dir)
	must(t, "resolve fixture directory", err)
	if options.AssigneeHarness == "" {
		options.AssigneeHarness = teammodel.HarnessClaude
	}
	if options.ReviewerHarness == "" {
		options.ReviewerHarness = teammodel.HarnessCodex
	}
	if options.Policy == "" {
		options.Policy = workmodel.Isolated
	}
	seed := Seed{
		Dir:       dir,
		Repos:     []string{filepath.Join(dir, "repo-primary"), filepath.Join(dir, "repo-secondary")},
		IssueID:   uuid.NewString(),
		Project:   "project-" + uuid.NewString(),
		Harnesses: seededOptions{AssigneeHarness: options.AssigneeHarness, ReviewerHarness: options.ReviewerHarness},
	}
	InitRepository(t, seed.Repos[0], map[string]string{".gitignore": ".worktrees/\n", "hello.txt": "before\n"})
	InitRepository(t, seed.Repos[1], map[string]string{".gitignore": ".worktrees/\n", "lib.txt": "v1\n"})
	knowledgeRoot := writeKnowledge(t, filepath.Join(dir, "knowledge-pack"), options.Knowledge)

	ctx := context.Background()
	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "runtime.sqlite"), sqlite.DefaultConfig())
	must(t, "open store", err)
	defer func() { must(t, "close seeding store", db.Close()) }()
	profile := func(name, username, role, harness string) teamapi.Profile {
		return teamapi.Profile{
			ID:             uuid.NewString(),
			Name:           name,
			Username:       username,
			Role:           role,
			Harness:        harness,
			Model:          "Default",
			KnowledgeRoot:  knowledgeRoot,
			Languages:      append([]string{}, options.Languages...),
			Assigned:       []string{},
			AssignedGroups: []string{},
		}
	}
	seed.Assignee = profile("Dev Agent", "dev", "Developer", options.AssigneeHarness)
	seed.Reviewer = profile("Rev Agent", "rev", "Reviewer", options.ReviewerHarness)
	seed.Assignee.Effort, seed.Reviewer.Effort = options.AssigneeEffort, options.ReviewerEffort
	must(t, "save Team", db.SaveTeamAgents(ctx, []teamapi.Profile{seed.Assignee, seed.Reviewer}))
	created := projectapi.Project{
		ID:   seed.Project,
		Name: "Fixture",
		Repositories: []projectapi.Repository{
			{ID: "repo-primary-" + seed.Project, Name: "primary", Path: seed.Repos[0]},
			{ID: "repo-secondary-" + seed.Project, Name: "secondary", Path: seed.Repos[1]},
		},
		DefaultRepository: "repo-primary-" + seed.Project,
	}
	must(t, "save project", db.SaveWorkingProjects(ctx, []projectapi.Project{created}))
	issue := workapi.Issue{
		ID:              seed.IssueID,
		IssueKey:        "FIX",
		Project:         seed.Project,
		Title:           cmpOr(options.Title, "Update greeting"),
		Description:     cmpOr(options.Description, "Update hello.txt and lib.txt."),
		Assignee:        seed.Assignee.ID,
		Reviewer:        seed.Reviewer.ID,
		Priority:        workmodel.High,
		Status:          workmodel.Todo,
		WorkspacePolicy: options.Policy,
		CommitPolicy:    workmodel.NoCommits,
	}
	must(t, "save issue", db.SaveWorkingIssue(ctx, issue))
	return seed
}

// Open starts an application instance over seeded data, recovering whatever a
// previous instance left behind.
func Open(t *testing.T, seed Seed, options Options) *Fixture {
	t.Helper()
	PassthroughLoginShell(t)
	t.Helper()
	f := &Fixture{
		Seed:    seed,
		Claude:  agentmock.NewClaude(),
		Codex:   agentmock.NewCodex(),
		options: options,
		resolve: func(_, model string) (string, error) {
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
	f.DB, err = sqlite.OpenStore(ctx, filepath.Join(f.Dir, "runtime.sqlite"), sqlite.DefaultConfig())
	must(t, "open store", err)
	f.Core = coretest.NewServices(f.DB, log)
	_, err = f.Core.RecoverInterrupted(ctx)
	must(t, "recover interrupted turns", err)
	url := "http://127.0.0.1:1/mcp"
	if f.options.MCP {
		f.endpoint, err = mcp.Start(ctx, f.Core.Runtime, f.Core.Mailbox, log)
		must(t, "start MCP endpoint", err)
		url = f.endpoint.URL
	}
	write := f.options.WriteEvents
	if write == nil {
		write = f.DB.WriteExecutionEvents
	}
	f.events, err = store.StartEventWriter(ctx, store.DefaultEventConfig(), write)
	must(t, "start event writer", err)
	runtimeConfig := execruntime.Config{
		Service:     f.Core,
		MCPURL:      url,
		EvidenceDir: filepath.Join(f.Dir, "evidence"),
		Adapters:    []execruntime.Adapter{f.Claude, f.Codex},
		Log:         log,
	}
	f.runner, err = execruntime.Start(ctx, runtimeConfig)
	must(t, "start turn runner", err)
	f.Core.SetMessageNotifier(f.runner.NotifyMessage)
	f.Agents = team.NewRegistry(f.DB, log)
	turns := workflow.Runtime(f.Core.Runtime)
	if f.options.Runtime != nil {
		turns = f.options.Runtime(turns)
	}
	var durable workflow.Records = f.DB
	if f.options.Durable != nil {
		durable = f.options.Durable(durable)
	}
	var delivering workflow.Deliveries
	if d := f.options.Delivery; d != nil {
		var git delivery.Git = workspace.Git{}
		if d.Git != nil {
			git = d.Git
		}
		deliveryConfig := delivery.Config{
			Store:    f.DB,
			Git:      git,
			Provider: d.Provider,
			PatchDir: filepath.Join(f.Dir, "evidence"),
			Log:      log,
		}
		f.Deliveries, err = delivery.New(ctx, deliveryConfig)
		must(t, "create delivery service", err)
		delivering = f.Deliveries
	}
	builder := runtime.NewContextBuilder(f.DB, knowledge.BuildKnowledgeContext)
	workflowConfig := workflow.Config{
		Deliveries: delivering,
		Turns:      f.runner,
		Runtime:    turns,
		Mailbox:    f.Core.Mailbox,
		Board:      f.DB,
		Durable:    durable,
		Events:     f.events,
		Agents:     f.Agents,
		Context:    builder,
		Knowledge:  builder.LoadAgentKnowledge,
		Harness: func(_ context.Context, harness, model string) (agent.Binary, string, error) {
			f.mu.Lock()
			resolve := f.resolve
			f.mu.Unlock()
			resolved, err := resolve(harness, model)
			kind := agent.Claude
			if harness == teammodel.HarnessCodex {
				kind = agent.Codex
			}
			return agent.Binary{Kind: kind, Path: "/mock/" + string(kind), Version: "mock-1"}, resolved, err
		},
		EvidenceDir: filepath.Join(f.Dir, "evidence"),
		Heartbeat:   f.options.Heartbeat,
		Limits:      f.options.Limits,
		Log:         log,
		Tracer:      f.options.Tracer,
		Settings:    f.settingsReader(),

		RolePreferences: f.options.RolePreferences,
	}
	f.Service, err = workflow.New(ctx, workflowConfig)
	must(t, "start issue service", err)
	f.Conversations = collaboration.NewConversations(f.DB, log)
	f.Launcher = runtime.NewLauncher(f.settingsReader(), f.options.RolePreferences)
	f.Projects = project.New(f.DB, log)
	f.Work = work.New(f.DB, f.Service, log)
	// The application wires the runner's message observer to the issue service
	// (cmd/issues.go); tests must run the same wiring.
	f.runner.OnMessage(f.Service.ObjectiveChanged)
	if f.Deliveries != nil {
		f.Deliveries.Hold(f.Service.Quarantined()...)
		must(t, "start delivery service", f.Deliveries.Start())
	}
	f.open = true
}

func (f *Fixture) settingsReader() func(context.Context) (configuration.DesktopSettings, error) {
	if f.options.Settings == nil {
		return f.DB.DesktopSettings
	}
	return f.options.Settings(f.DB.DesktopSettings)
}

// SetBudget saves the Director's budget the way the settings screen does.
func (f *Fixture) SetBudget(t *testing.T, cents int64, enforcement configuration.BudgetEnforcement) {
	t.Helper()
	must(t, "save budget", f.DB.SaveDesktopSettings(context.Background(),
		configuration.DesktopSettings{
			BudgetCents:       cents,
			Currency:          configuration.CurrencyUSD,
			BudgetEnforcement: enforcement,
		}))
}

// SetNativeProfile saves the native harness profile the way the settings screen does.
func (f *Fixture) SetNativeProfile(t *testing.T, profile configuration.NativeProfile) {
	t.Helper()
	must(t, "save native profile", f.DB.SaveDesktopSettings(context.Background(),
		configuration.DesktopSettings{Currency: configuration.CurrencyUSD, NativeProfile: profile}))
}

// SetResolver replaces the harness preflight.
func (f *Fixture) SetResolver(resolve func(harness, model string) (string, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.resolve = resolve
}

// Close shuts the instance down in the application's order.
func (f *Fixture) Close(t *testing.T) {
	t.Helper()
	if !f.open {
		return
	}
	f.open = false
	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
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

// Restart closes the instance and opens a new one over the same data. The mock
// adapters keep their recorded specs and queued responses.
func (f *Fixture) Restart(t *testing.T) {
	t.Helper()
	f.Close(t)
	f.start(t)
}

// AssigneeAdapter is the mock adapter of the assignee's harness.
func (f *Fixture) AssigneeAdapter() *agentmock.Adapter { return f.adapter(f.Harnesses.AssigneeHarness) }

// ReviewerAdapter is the mock adapter of the reviewer's harness.
func (f *Fixture) ReviewerAdapter() *agentmock.Adapter { return f.adapter(f.Harnesses.ReviewerHarness) }

func (f *Fixture) adapter(harness string) *agentmock.Adapter {
	if harness == teammodel.HarnessCodex {
		return f.Codex
	}
	return f.Claude
}

// Start begins or retries the issue.
func (f *Fixture) Start(t *testing.T) workflowapi.Execution {
	t.Helper()
	view, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: f.IssueID})
	must(t, "start issue", err)
	return view
}

// View returns the issue's current execution.
func (f *Fixture) View(t *testing.T) workflowapi.Execution {
	t.Helper()
	return f.ViewIssue(t, f.IssueID)
}

// ViewIssue returns the current execution of any issue of the fixture.
func (f *Fixture) ViewIssue(t *testing.T, issueID string) workflowapi.Execution {
	t.Helper()
	view, err := f.Service.Get(context.Background(), issueID)
	must(t, "get execution", err)
	return view
}

// StartIssue begins or retries any issue of the fixture.
func (f *Fixture) StartIssue(t *testing.T, issueID string, fresh bool) workflowapi.Execution {
	t.Helper()
	view, err := f.Service.Start(context.Background(), workflowapi.StartRequest{IssueID: issueID, Fresh: fresh})
	must(t, "start issue", err)
	return view
}

// Wait blocks until no worker runs the issue and checks the phase it ended in.
func (f *Fixture) Wait(t *testing.T, want workflowapi.Phase) workflowapi.Execution {
	t.Helper()
	return f.WaitIssue(t, f.IssueID, want)
}

// WaitIssue is Wait for any issue of the fixture.
func (f *Fixture) WaitIssue(t *testing.T, issueID string, want workflowapi.Phase) workflowapi.Execution {
	t.Helper()
	deadline := time.Now().Add(waitTimeout)
	for {
		view := f.ViewIssue(t, issueID)
		if !view.Active {
			if view.Phase != want {
				t.Fatalf("phase = %s (error %q), want %s; activity=%+v", view.Phase, view.Error, want, view.Activity)
			}
			return view
		}
		if time.Now().After(deadline) {
			t.Fatalf("execution still active in %s: %s", view.Phase, view.Detail)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// IssueStatus is the board status of the fixture issue.
func (f *Fixture) IssueStatus(t *testing.T) workmodel.Status {
	t.Helper()
	issue, err := f.DB.WorkingIssue(context.Background(), f.IssueID)
	must(t, "read issue", err)
	return issue.Status
}

// RunConfiguration is the agent configuration a native run launched with,
// read from the records that hold it: the participant, its session and the
// execution run.
func (f *Fixture) RunConfiguration(t *testing.T, turnID string) map[string]any {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
	must(t, "open configuration reader", err)
	defer func() { must(t, "close configuration reader", db.Close()) }()
	var raw string
	must(t, "read run configuration", db.QueryRow(`SELECT json_object('agentId', p.agent_id, 'username', p.username,
		'harness', p.agent, 'model', json_extract(t.launch, '$.model'), 'instructionsDigest', se.context_digest,
		'assignedGroups', json(coalesce(json_extract(t.launch, '$.assignedGroups'), '[]')))
		FROM execution_turns t JOIN execution_sessions se ON se.id = t.session_id JOIN execution_participants p ON p.id = se.participant_id
		WHERE t.id = ?`, turnID).Scan(&raw))
	var decoded map[string]any
	must(t, "decode run configuration", json.Unmarshal([]byte(raw), &decoded))
	return decoded
}

// Lifecycle is the stored state of an objective and of its sessions.
type Lifecycle struct {
	Status   string
	Sessions map[string]int // session state -> count
	Turns    int
}

// ObjectiveLifecycle reads an objective's status, the states of its sessions and
// how many turns it still holds, through a separate read-only connection.
func (f *Fixture) ObjectiveLifecycle(t *testing.T, objectiveID string) Lifecycle {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
	must(t, "open lifecycle reader", err)
	defer func() { must(t, "close lifecycle reader", db.Close()) }()
	out := Lifecycle{Sessions: map[string]int{}}
	must(t, "read objective status", db.QueryRow(`SELECT CASE WHEN e.generation <> ?1 THEN 'CANCELLED' WHEN e.accepted_at IS NOT NULL THEN 'DONE' ELSE 'ACTIVE' END
		FROM executions e WHERE e.id = (SELECT execution_id FROM execution_participants WHERE generation = ?1 LIMIT 1)`, objectiveID).Scan(&out.Status))
	rows, err := db.Query(`SELECT s.state, COUNT(*) FROM execution_sessions s JOIN execution_participants p ON p.id = s.participant_id WHERE p.generation = ? GROUP BY s.state`, objectiveID)
	must(t, "read session states", err)
	defer func() { must(t, "close session rows", rows.Close()) }()
	for rows.Next() {
		var state string
		var n int
		must(t, "scan session state", rows.Scan(&state, &n))
		out.Sessions[state] = n
	}
	must(t, "iterate session states", rows.Err())
	must(t, "count turns", db.QueryRow(`SELECT COUNT(*) FROM execution_turns t JOIN execution_sessions s ON s.id = t.session_id JOIN execution_participants p ON p.id = s.participant_id WHERE p.generation = ?`, objectiveID).Scan(&out.Turns))
	return out
}

// ReopenObjective rewrites an objective and its sessions as an earlier app
// version left them (ACTIVE), to test that recovery settles them again.
func (f *Fixture) ReopenObjective(t *testing.T, objectiveID string) {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(f.Dir, "runtime.sqlite"))
	must(t, "open lifecycle writer", err)
	defer func() { must(t, "close lifecycle writer", db.Close()) }()
	_, err = db.Exec(`UPDATE execution_sessions SET state = 'ACTIVE', closed_at = NULL WHERE participant_id IN (SELECT id FROM execution_participants WHERE generation = ?)`, objectiveID)
	must(t, "reopen sessions", err)
	_, err = db.Exec(`UPDATE executions SET accepted_at = NULL WHERE generation = ?`, objectiveID)
	must(t, "reopen objective", err)
}

// InitRepository creates a Git repository with one commit.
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

// Git runs a Git command in dir and returns its output.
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
			"id": doc.ID, "path": doc.Path, "kind": doc.Kind, "load": doc.Load, "status": cmpOr(doc.Status, "approved"),
			"roles": nonNil(doc.Roles), "languages": nonNil(doc.Languages), "capabilities": nonNil(doc.Capabilities),
		})
	}
	manifest := map[string]any{"schemaVersion": 1, "id": "engineering-knowledge", "version": "1.0.0", "status": "approved", "entries": entries}
	raw, err := json.Marshal(manifest)
	must(t, "encode manifest", err)
	must(t, "write manifest", os.WriteFile(filepath.Join(root, "manifest.json"), raw, 0o600))
	return root
}

func cmpOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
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
