package cmd

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	configurationapi "github.com/anvh2/agentic-engineering/app/api/configuration"
	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/frontend"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/external/github"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/buildinfo"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/observability/tracer"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
	"github.com/anvh2/agentic-engineering/app/internal/store/duckdb"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
)

type desktopHandlers struct {
	Connection *desktop.AgentConnection
	Knowledge  *desktop.KnowledgeSource
	Console    *desktop.HarnessConsole
	Issues     *desktop.IssueRuntime
	Deliveries *desktop.DeliveryRuntime
	Tracer     *desktop.ExecutionTracer
	Documents  *desktop.ProjectDocuments
	Objectives *desktop.ProjectObjectives
}

type application struct {
	cfg     config.Config
	log     logr.Logger
	session *desktop.Session
	chat    chat.Service
	team    *nativeTeam

	adapters *acpadapter.Manager
	grants   *cli.Grants

	// open builds the issue runtime and release closes one; both are seams
	// for tests.
	open    func(context.Context) (*issueRuntime, error)
	release func(context.Context, *issueRuntime)

	// mu guards the fields below and is a leaf lock: nothing may be held
	// while taking it, and it is never held across startup, shutdown, CLI or
	// store work. Callers copy what they need and release it first.
	mu          sync.RWMutex
	issues      *issueRuntime
	startFailed error
	stopped     bool
	cliServer   *cli.Server
	cliBin      string

	// notify shows the Owner a message to acknowledge; a seam for tests.
	notify func(context.Context, string) error
}

func Run() error {
	if len(os.Args) == 3 && os.Args[1] == agent.WatchProcessesArg {
		return watchProcesses(os.Args[2])
	}
	if isCLI(os.Args) {
		os.Exit(runCLI(os.Args[1:]))
	}
	log := logr.FromSlogHandler(slog.NewTextHandler(os.Stderr, nil))
	build := buildinfo.Current()
	log.Info("starting", "version", build.Version, "revision", build.Label(), "vcsStamped", build.Known, "go", build.GoVersion)
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	// A Finder-launched app has no visible stderr, so the log also goes to a
	// file the Owner can find and send.
	if file, path, err := openLogFile(cfg.DataDir); err != nil {
		log.Error(err, "open the log file; logging to stderr only")
	} else {
		defer file.Close()
		log = logr.FromSlogHandler(slog.NewTextHandler(io.MultiWriter(os.Stderr, file), nil))
		log.Info("starting", "version", build.Version, "revision", build.Label(), "log", path)
	}
	adapters, err := acpadapter.New(acpadapter.Options{Root: filepath.Join(cfg.DataDir, "adapters"), Manifest: acpadapter.Pinned()})
	if err != nil {
		return err
	}
	managed := acpclient.NewManaged(adapters)
	pool := acpclient.New(cfg.ACPIdle, log)
	pool.SetResolver(managed)
	chatConfig := chat.Config{Timeout: cfg.ChatTimeout, Silence: cfg.ChatSilence, Concurrency: cfg.ChatConcurrency, CacheDir: cfg.CacheDir}
	chatConfig, transport := chatRuntime(chatConfig, pool)
	app := &application{
		cfg:      cfg,
		log:      log,
		session:  &desktop.Session{},
		chat:     chat.New(chatConfig, log, transport, knowledge.BuildKnowledgeContext),
		adapters: adapters,
		team:     &nativeTeam{},
		grants:   cli.NewGrants(cli.SocketPath(cfg.DataDir)),
		notify:   showNotice,
	}
	app.open = func(ctx context.Context) (*issueRuntime, error) {
		return startIssues(ctx, app.cfg, app.log, app.team)
	}
	app.release = func(ctx context.Context, started *issueRuntime) {
		started.close(ctx, app.cfg.ShutdownTimeout, app.log)
	}
	app.chat.UseAgentAccess(chat.AgentAccess{Ready: app.cliReady, Issue: app.agentAccess, Memory: app.chatMemory})
	cache := filepath.Join(cfg.CacheDir, "knowledge")
	discovery.SetTimeouts(discovery.Deadlines{Probe: cfg.ProbeTimeout, ModelCatalog: cfg.ModelCatalogTimeout})
	workspace.SetCommandTimeout(cfg.WorkspaceCommandTimeout)
	git := github.New(cache, cfg.GitTimeout, cfg.GitRefsTimeout).WithMaxBytes(cfg.KnowledgeMaxBytes)
	source := knowledge.NewSource(cache, git)
	issueSources := desktop.IssueSources{
		Issues:         app.readyIssues,
		Records:        app.readyRecords,
		Conversations:  app.readyConversations,
		Previews:       app.readyPreviews,
		Launcher:       app.readyLauncher,
		Projects:       app.readyProjects,
		Work:           app.readyWork,
		Team:           app.readyTeam,
		Settings:       app.readySettings,
		Library:        app.readyLibrary,
		ConfigurePaths: app.team.configure,
	}
	handlers := desktopHandlers{
		Connection: desktop.WithEnvironmentHealth(desktop.NewAgentConnection(app.session, func(ctx context.Context, name, path string) configurationapi.Status {
			status := discovery.Scan(ctx, name, path)
			managed.Decorate(ctx, &status)
			return status
		}, discovery.ListModels, managed.Install), app.environmentHealth, cfg.DataDir, cfg.CacheDir),
		Knowledge: desktop.NewKnowledgeSource(app.session, source, log),
		Console: desktop.NewHarnessConsole(app.session, app.chat, desktop.FolderGit{
			Current:       workspace.Current,
			Resolve:       workspace.Resolve,
			Initialize:    workspace.Initialize,
			CommitInitial: workspace.CommitInitial,
			FirstCommit:   workspace.FirstCommitPending,
		}),
		Issues:     desktop.NewIssueRuntime(app.session, issueSources, log),
		Deliveries: desktop.NewDeliveryRuntime(app.session, app.readyDeliveries),
		Tracer:     desktop.NewExecutionTracer(app.session, app.readyTracer, app.chat),
		Documents:  desktop.NewProjectDocuments(app.session, app.readyDocuments),
		Objectives: desktop.NewProjectObjectives(app.session, app.readyObjectives),
	}
	settings := &options.App{
		Title:          "Antra",
		ErrorFormatter: func(err error) any { return erp.Public(err).Error() },
		Bind:           wailsBindings(handlers),
		OnStartup:      app.start,
		OnShutdown: func(ctx context.Context) {
			desktop.CloseWorkspaceTerminalRuntime(handlers.Issues)
			app.stop(ctx)
		},
		Width:            1200,
		Height:           850,
		MinWidth:         760,
		MinHeight:        540,
		AssetServer:      &assetserver.Options{Assets: frontend.Assets()},
		BackgroundColour: &options.RGBA{R: 17, G: 17, B: 19, A: 255},
		Mac:              &mac.Options{TitleBar: mac.TitleBarHidden()},
	}
	return wails.Run(settings)
}

// start opens the issue runtime without holding mu, so desktop calls made
// meanwhile answer "not ready" instead of waiting for the store. The runtime,
// the session and the CLI become available in that order, and the CLI only
// after the services it reads are published.
func (a *application) start(ctx context.Context) {
	started, err := a.open(ctx)
	if err != nil {
		a.log.Error(err, "start issue runtime")
		failure := startFailure(err)
		a.mu.Lock()
		a.startFailed = failure
		a.mu.Unlock()
		a.session.Fail(failure)
		return
	}
	a.chat.UseHistory(started.collaboration.store)
	a.chat.UsePreferences(chat.RolePreferences(started.preferences))
	a.chat.UseLaunchSettings(started.launcher.Settings)
	a.mu.Lock()
	if a.stopped {
		a.mu.Unlock()
		a.release(ctx, started)
		return
	}
	a.issues = started
	a.session.Set(ctx)
	a.mu.Unlock()
	a.startCLI()
	// The notice waits for the Owner, so it must not hold up the start.
	go a.tellSetAside(ctx)
}

// current returns the started issue runtime, or why there is none.
func (a *application) current() (*issueRuntime, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	switch {
	case a.issues != nil:
		return a.issues, nil
	case a.startFailed != nil:
		return nil, a.startFailed
	}
	return nil, erp.NotReady
}

// startFailure names the start failures the Owner can act on: a database
// from a newer Antra, and a runtime held by another instance. Any other cause
// is in the log.
func startFailure(err error) erp.Code {
	switch {
	case errors.Is(err, sqlite.ErrNewerSchema), errors.Is(err, duckdb.ErrNewerSchema):
		return erp.AppNewerDatabase
	case errors.Is(err, errRuntimeOwned):
		return erp.AppAlreadyRunning
	}
	return erp.IssueExecutionFailed
}

func (a *application) readyIssues() (desktop.IssueService, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.service, nil
}

func (a *application) readyDocuments() (desktop.DocumentService, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.documents, nil
}

func (a *application) readyObjectives() (desktop.ObjectiveService, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.objectives, nil
}

func (a *application) readyRecords() (desktop.Records, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.collaboration.store, nil
}

func (a *application) readyConversations() (collaboration.Service, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.collaboration.mailbox, nil
}

func (a *application) readyPreviews() (*runtime.Previews, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.previews, nil
}

func (a *application) readyLauncher() (*runtime.Launcher, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.launcher, nil
}

func (a *application) readyProjects() (project.Service, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.projects, nil
}

func (a *application) readyWork() (work.Service, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.board, nil
}

func (a *application) readyDeliveries() (desktop.DeliveryService, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.deliveries, nil
}

func (a *application) readyTracer() (desktop.TraceService, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	var reader tracer.Reader
	telemetry := started.collaboration.observability
	if store := telemetry.reader(); store != nil {
		reader = store
	}
	return tracer.New(reader, started.service).WithHealth(telemetry.health, telemetry.pipeline), nil
}

func (a *application) readyTeam() (team.Service, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.agents, nil
}

func (a *application) readySettings() (configuration.Service, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.settings, nil
}

func (a *application) readyLibrary() (knowledge.Library, error) {
	started, err := a.current()
	if err != nil {
		return nil, err
	}
	return started.library, nil
}

// stop shuts the application down in the reverse order of start: the CLI
// first so no request reaches a closing runtime, then the session, then the
// runtime itself. Marking the application stopped makes a start that is still
// running discard what it built.
func (a *application) stop(ctx context.Context) {
	a.mu.Lock()
	a.stopped = true
	a.mu.Unlock()
	a.stopCLI(ctx)
	a.session.Clear()
	a.adapters.Close()
	if err := a.chat.Close(); err != nil {
		a.log.Error(err, "close native chat")
	}
	a.mu.Lock()
	issueRuntime := a.issues
	a.issues = nil
	a.mu.Unlock()
	if issueRuntime != nil {
		a.release(ctx, issueRuntime)
	}
}

func (a *application) environmentHealth() []doctorapi.Check {
	a.mu.RLock()
	started, failed := a.issues, a.startFailed
	a.mu.RUnlock()
	if started == nil {
		if failed != nil {
			return []doctorapi.Check{{
				Name:   "SQLite migrations",
				State:  "NOT_VERIFIED",
				Detail: "Application runtime startup failed: " + failed.Error(),
				Action: "Read antra.log in the Antra data folder",
			}}
		}
		return nil
	}
	checks := []doctorapi.Check{{
		Name:   "SQLite migrations",
		State:  "Runtime ready",
		Detail: "Application runtime opened its store; integrity check not performed",
	}}
	checks = append(checks, a.setAsideChecks()...)
	if started.collaboration.observability.reader() != nil {
		checks = append(checks, doctorapi.Check{
			Name:   "DuckDB",
			State:  "Reader available",
			Detail: "Telemetry reader initialized; integrity and write health not tested",
		})
	} else {
		checks = append(checks, doctorapi.Check{
			Name:   "DuckDB",
			State:  "UNAVAILABLE",
			Detail: "Telemetry reader is not available",
			Action: "Inspect observability startup diagnostics",
		})
	}
	return checks
}

// maxLogBytes caps antra.log; at start a larger log is kept as antra.log.1.
const maxLogBytes = 5 << 20

func openLogFile(dataDir string) (*os.File, string, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, "", err
	}
	path := filepath.Join(dataDir, "antra.log")
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogBytes {
		_ = os.Rename(path, path+".1")
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	return file, path, err
}
