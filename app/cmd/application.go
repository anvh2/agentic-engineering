package cmd

import (
	"context"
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
}

type application struct {
	cfg     config.Config
	log     logr.Logger
	session *desktop.Session
	chat    chat.Service
	team    *nativeTeam

	adapters    *acpadapter.Manager
	grants      *cli.Grants
	mu          sync.RWMutex
	issues      *issueRuntime
	startFailed bool
	cliServer   *cli.Server
	cliBin      string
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
	log.Info("starting", "revision", build.Label(), "vcsStamped", build.Known, "go", build.GoVersion)
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	adapters, err := acpadapter.New(acpadapter.Options{Root: filepath.Join(cfg.DataDir, "adapters"), Manifest: acpadapter.Pinned()})
	if err != nil {
		return err
	}
	managed := acpclient.NewManaged(adapters)
	pool := acpclient.New(cfg.ACPIdle, log)
	pool.SetResolver(managed)
	chatConfig := chat.Config{Timeout: cfg.ChatTimeout, CacheDir: cfg.CacheDir}
	chatConfig, transport := chatRuntime(chatConfig, pool)
	app := &application{
		cfg:      cfg,
		log:      log,
		session:  &desktop.Session{},
		chat:     chat.New(chatConfig, log, transport, knowledge.BuildKnowledgeContext),
		adapters: adapters,
		team:     &nativeTeam{},
		grants:   cli.NewGrants(cli.SocketPath(cfg.DataDir)),
	}
	app.chat.UseAgentAccess(chat.AgentAccess{Ready: app.cliReady, Issue: app.agentAccess})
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
		Knowledge:  desktop.NewKnowledgeSource(app.session, source, log),
		Console:    desktop.NewHarnessConsole(app.session, app.chat, workspace.Current, workspace.Resolve),
		Issues:     desktop.NewIssueRuntime(app.session, issueSources, log),
		Deliveries: desktop.NewDeliveryRuntime(app.session, app.readyDeliveries),
		Tracer:     desktop.NewExecutionTracer(app.session, app.readyTracer),
	}
	settings := &options.App{
		Title:            "Agentic Engineering",
		ErrorFormatter:   func(err error) any { return erp.Public(err).Error() },
		Bind:             wailsBindings(handlers),
		OnStartup:        app.start,
		OnShutdown:       app.stop,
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

func (a *application) start(ctx context.Context) {
	a.mu.Lock()
	defer a.mu.Unlock()
	started, err := startIssues(ctx, a.cfg, a.log, a.team)
	if err != nil {
		a.log.Error(err, "start issue runtime")
		a.startFailed = true
		return
	}
	a.issues = started
	a.chat.UseHistory(started.collaboration.store)
	a.chat.UsePreferences(chat.RolePreferences(started.preferences))
	a.session.Set(ctx)
	a.startCLI()
}

func (a *application) readyIssues() (desktop.IssueService, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.service, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyRecords() (desktop.Records, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.collaboration.store, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyConversations() (collaboration.Service, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.collaboration.mailbox, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyPreviews() (*runtime.Previews, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.previews, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyLauncher() (*runtime.Launcher, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.launcher, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyProjects() (project.Service, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.projects, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyWork() (work.Service, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.board, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyDeliveries() (desktop.DeliveryService, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues != nil {
		return a.issues.deliveries, nil
	}
	if a.startFailed {
		return nil, erp.IssueExecutionFailed
	}
	return nil, erp.NotReady
}

func (a *application) readyTracer() (desktop.TraceService, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues == nil {
		if a.startFailed {
			return nil, erp.IssueExecutionFailed
		}
		return nil, erp.NotReady
	}
	var reader tracer.Reader
	telemetry := a.issues.collaboration.observability
	if store := telemetry.reader(); store != nil {
		reader = store
	}
	return tracer.New(reader, a.issues.service).WithHealth(telemetry.health, telemetry.pipeline), nil
}

func (a *application) readyTeam() (team.Service, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues == nil {
		return nil, erp.NotReady
	}
	return a.issues.agents, nil
}

func (a *application) readySettings() (configuration.Service, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues == nil {
		return nil, erp.NotReady
	}
	return a.issues.settings, nil
}

func (a *application) readyLibrary() (knowledge.Library, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues == nil {
		return nil, erp.NotReady
	}
	return a.issues.library, nil
}

func (a *application) stop(ctx context.Context) {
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
		issueRuntime.close(ctx, a.cfg.ShutdownTimeout, a.log)
	}
}

func (a *application) environmentHealth() []doctorapi.Check {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.issues == nil {
		if a.startFailed {
			return []doctorapi.Check{{
				Name:   "SQLite migrations",
				State:  "NOT_VERIFIED",
				Detail: "Application runtime startup failed; migration failure is not established",
				Action: "Inspect application startup diagnostics",
			}}
		}
		return nil
	}
	checks := []doctorapi.Check{{
		Name:   "SQLite migrations",
		State:  "Runtime ready",
		Detail: "Application runtime opened its store; integrity check not performed",
	}}
	if a.issues.collaboration.observability.reader() != nil {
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
