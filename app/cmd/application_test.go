package cmd

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
	"github.com/go-logr/logr"
	_ "modernc.org/sqlite"
)

// deadline bounds every wait so a lock cycle fails the test instead of
// hanging the suite.
const deadline = 10 * time.Second

type testApplication struct {
	*application
	data     string
	released chan *issueRuntime
}

func newTestApplication(t *testing.T, open func(context.Context) (*issueRuntime, error)) *testApplication {
	t.Helper()
	dir, err := os.MkdirTemp("", "aapp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	data := filepath.Join(dir, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	log := logr.Discard()
	adapters, err := acpadapter.New(acpadapter.Options{Root: filepath.Join(dir, "adapters"), Manifest: acpadapter.Pinned()})
	if err != nil {
		t.Fatal(err)
	}
	released := make(chan *issueRuntime, 1)
	app := &application{
		cfg:      config.Config{DataDir: data, ShutdownTimeout: 5 * time.Second, ACPIdle: time.Minute},
		log:      log,
		session:  &desktop.Session{},
		chat:     chat.New(chat.Config{}, log, acpclient.New(time.Minute, log), nil),
		adapters: adapters,
		team:     &nativeTeam{},
		grants:   cli.NewGrants(cli.SocketPath(data)),
		open:     open,
		release:  func(_ context.Context, started *issueRuntime) { released <- started },
	}
	return &testApplication{application: app, data: data, released: released}
}

func readyRuntime(context.Context) (*issueRuntime, error) {
	return &issueRuntime{collaboration: &collaborationRuntime{}}, nil
}

// within fails the test when fn does not return before the deadline.
func within(t *testing.T, name string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(deadline):
		t.Fatalf("%s did not return within %s: the application lock is held", name, deadline)
	}
}

func TestStartPublishesTheRuntimeAndThenServesTheCLI(t *testing.T) {
	app := newTestApplication(t, readyRuntime)
	within(t, "start", func() { app.start(context.Background()) })
	if _, err := app.readyTeam(); err != nil {
		t.Fatalf("readyTeam after start = %v", err)
	}
	if !app.cliReady() {
		t.Fatal("the CLI is not serving after start")
	}
	within(t, "stop", func() { app.stop(context.Background()) })
	if app.cliReady() {
		t.Fatal("the CLI still serves after stop")
	}
	if _, err := app.readyTeam(); !errors.Is(err, erp.NotReady) {
		t.Fatalf("readyTeam after stop = %v", err)
	}
	select {
	case <-app.released:
	default:
		t.Fatal("stop did not release the runtime")
	}
}

func TestDesktopCallsAnswerWhileTheRuntimeOpens(t *testing.T) {
	opening, finish := make(chan struct{}), make(chan struct{})
	app := newTestApplication(t, func(ctx context.Context) (*issueRuntime, error) {
		close(opening)
		<-finish
		return readyRuntime(ctx)
	})
	started := make(chan struct{})
	go func() {
		defer close(started)
		app.start(context.Background())
	}()
	<-opening
	within(t, "readyTeam during start", func() {
		if _, err := app.readyTeam(); !errors.Is(err, erp.NotReady) {
			t.Errorf("readyTeam while opening = %v", err)
		}
		if app.cliReady() {
			t.Error("the CLI serves before the runtime is ready")
		}
	})
	close(finish)
	select {
	case <-started:
	case <-time.After(deadline):
		t.Fatal("start did not finish")
	}
	if !app.cliReady() {
		t.Fatal("the CLI did not start once the runtime was ready")
	}
	app.stop(context.Background())
}

func TestACLIFailureLeavesTheDesktopRunning(t *testing.T) {
	app := newTestApplication(t, readyRuntime)
	blocker := filepath.Join(app.data, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	app.cfg.DataDir = blocker
	within(t, "start", func() { app.start(context.Background()) })
	if _, err := app.readyTeam(); err != nil {
		t.Fatalf("readyTeam after a CLI failure = %v", err)
	}
	if app.cliReady() {
		t.Fatal("the CLI reports ready although it failed to start")
	}
	app.stop(context.Background())
}

func TestAFailedStartReportsWhy(t *testing.T) {
	app := newTestApplication(t, func(context.Context) (*issueRuntime, error) { return nil, errors.New("migration failed") })
	within(t, "start", func() { app.start(context.Background()) })
	if _, err := app.readyTeam(); !errors.Is(err, erp.IssueExecutionFailed) {
		t.Fatalf("readyTeam after a failed start = %v", err)
	}
	if _, err := app.readyRecords(); !errors.Is(err, erp.IssueExecutionFailed) {
		t.Fatalf("readyRecords after a failed start = %v", err)
	}
	if app.cliReady() {
		t.Fatal("the CLI started without a runtime")
	}
	if checks := app.environmentHealth(); len(checks) != 1 || checks[0].State != "NOT_VERIFIED" {
		t.Fatalf("environment health = %+v", checks)
	}
}

func TestAStopDuringStartDiscardsTheRuntime(t *testing.T) {
	opening, finish := make(chan struct{}), make(chan struct{})
	opened := &issueRuntime{collaboration: &collaborationRuntime{}}
	app := newTestApplication(t, func(context.Context) (*issueRuntime, error) {
		close(opening)
		<-finish
		return opened, nil
	})
	started := make(chan struct{})
	go func() {
		defer close(started)
		app.start(context.Background())
	}()
	<-opening
	within(t, "stop during start", func() { app.stop(context.Background()) })
	close(finish)
	select {
	case <-started:
	case <-time.After(deadline):
		t.Fatal("start did not finish")
	}
	if got := <-app.released; got != opened {
		t.Fatal("the runtime opened after stop was not released")
	}
	if _, err := app.readyTeam(); !errors.Is(err, erp.NotReady) {
		t.Fatalf("readyTeam after a stopped start = %v", err)
	}
	if app.cliReady() {
		t.Fatal("the CLI started after stop")
	}
}

// A start failure the Owner can act on is named, instead of the generic
// "issue execution failed".
func TestStartFailuresTellTheOwnerWhatToDo(t *testing.T) {
	cfg := config.Config{ShutdownTimeout: 5 * time.Second, ACPIdle: time.Minute, SQLiteMaxOpenConns: 8, SQLiteMaxIdleConns: 2,
		EventBatchSize: 64, EventCapacity: 1024, EventFlushInterval: time.Second}
	start := func(t *testing.T, cfg config.Config) error {
		app := newTestApplication(t, func(ctx context.Context) (*issueRuntime, error) {
			return startIssues(ctx, cfg, logr.Discard(), &nativeTeam{})
		})
		app.start(context.Background())
		_, err := app.readyTeam()
		return err
	}
	t.Run("database from a newer Antra", func(t *testing.T) {
		cfg := cfg
		cfg.DataDir = t.TempDir()
		db, err := sql.Open("sqlite", "file:"+filepath.Join(cfg.DataDir, "collaboration.sqlite"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`CREATE TABLE schema_migrations(version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL, checksum TEXT);
			INSERT INTO schema_migrations VALUES (9999,'9999_future.sql','x','y')`); err != nil {
			t.Fatal(err)
		}
		_ = db.Close()
		if err := start(t, cfg); !errors.Is(err, erp.AppNewerDatabase) {
			t.Fatalf("start failure = %v, want %v", err, erp.AppNewerDatabase)
		}
	})
	t.Run("second instance", func(t *testing.T) {
		cfg := cfg
		cfg.DataDir = t.TempDir()
		held, err := agent.OpenLease(filepath.Join(cfg.DataDir, "runtime.lock"))
		if err != nil {
			t.Fatal(err)
		}
		defer held.Close()
		if err := start(t, cfg); !errors.Is(err, erp.AppAlreadyRunning) {
			t.Fatalf("start failure = %v, want %v", err, erp.AppAlreadyRunning)
		}
	})
	t.Run("any other cause", func(t *testing.T) {
		if got := startFailure(errors.New("disk full")); got != erp.IssueExecutionFailed {
			t.Fatalf("startFailure = %v", got)
		}
	})
}

func TestTheLogFileIsPrivateAndCapped(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	file, path, err := openLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(make([]byte, maxLogBytes+1)); err != nil {
		t.Fatal(err)
	}
	_ = file.Close()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("log file mode = %v, %v", info, err)
	}
	file, _, err = openLogFile(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if info, err := os.Stat(path); err != nil || info.Size() != 0 {
		t.Fatalf("a log over the cap was not rotated: %v %v", info, err)
	}
	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("the previous log was not kept: %v", err)
	}
}

// uiBridgeEnv names the file the bridge writes its address to. The bridge
// is a test tool, not part of the product: it serves the real desktop
// handlers (IssueRuntime, HarnessConsole) over loopback JSON so a frontend
// scenario in frontend/tests/e2e can run the real controller against the real
// backend. It runs only when this variable is set, always on a temporary data
// directory, never the Owner's.
const uiBridgeEnv = "ANTRA_UI_BRIDGE_ADDR_FILE"

func TestServeUIBridge(t *testing.T) {
	addrFile := os.Getenv(uiBridgeEnv)
	if addrFile == "" {
		t.Skip(uiBridgeEnv + " is not set")
	}
	root := t.TempDir()
	data := filepath.Join(root, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AE_DATA_DIR", data)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir, cfg.CacheDir = data, filepath.Join(root, "cache")
	if cfg.DataDir == "" || strings.Contains(cfg.DataDir, "agentic-engineering/v2") {
		t.Fatalf("refusing to use %s", cfg.DataDir)
	}
	log := logr.Discard()
	adapters, err := acpadapter.New(acpadapter.Options{Root: filepath.Join(root, "adapters"), Manifest: acpadapter.Pinned()})
	if err != nil {
		t.Fatal(err)
	}
	app := &application{
		cfg:      cfg,
		log:      log,
		session:  &desktop.Session{},
		chat:     chat.New(chat.Config{CacheDir: cfg.CacheDir}, log, acpclient.New(time.Minute, log), nil),
		adapters: adapters,
		team:     &nativeTeam{},
		grants:   cli.NewGrants(cli.SocketPath(data)),
		notify:   func(context.Context, string) error { return nil },
	}
	app.open = func(ctx context.Context) (*issueRuntime, error) { return startIssues(ctx, app.cfg, app.log, app.team) }
	app.release = func(ctx context.Context, started *issueRuntime) { started.close(ctx, app.cfg.ShutdownTimeout, app.log) }
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	app.start(ctx)
	defer app.stop(context.Background())

	sources := desktop.IssueSources{
		Issues: app.readyIssues, Records: app.readyRecords, Conversations: app.readyConversations,
		Previews: app.readyPreviews, Launcher: app.readyLauncher, Projects: app.readyProjects,
		Work: app.readyWork, Team: app.readyTeam, Settings: app.readySettings, Library: app.readyLibrary,
		ConfigurePaths: app.team.configure,
	}
	bound := wailsBindings(desktopHandlers{
		Console: desktop.NewHarnessConsole(app.session, app.chat, desktop.FolderGit{
			Current: workspace.Current, Resolve: workspace.Resolve, Initialize: workspace.Initialize,
			CommitInitial: workspace.CommitInitial, FirstCommit: workspace.FirstCommitPending,
		}),
		Issues: desktop.NewIssueRuntime(app.session, sources, log),
	})
	objects := map[string]reflect.Value{}
	for _, binding := range bound {
		objects[reflect.TypeOf(binding).Elem().Name()] = reflect.ValueOf(binding)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /call/{object}/{method}", func(w http.ResponseWriter, r *http.Request) {
		result, err := dispatch(objects, r.PathValue("object"), r.PathValue("method"), r)
		w.Header().Set("Content-Type", "application/json")
		if err != nil {
			// The same text Wails gives the page: erp.Public(err).Error().
			_ = json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"result": result})
	})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	if err := os.WriteFile(addrFile, []byte(listener.Addr().String()), 0o600); err != nil {
		t.Fatal(err)
	}
	// Runs until the scenario removes the address file or the deadline passes.
	for ctx.Err() == nil {
		if _, err := os.Stat(addrFile); err != nil {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// dispatch calls one bound method with the JSON arguments of the request and
// returns its first result, or the error Wails would show the page.
func dispatch(objects map[string]reflect.Value, object, name string, r *http.Request) (result any, err error) {
	target, ok := objects[object]
	if !ok {
		return nil, fmt.Errorf("unknown object %s", object)
	}
	method := target.MethodByName(name)
	if !method.IsValid() {
		return nil, fmt.Errorf("unknown method %s.%s", object, name)
	}
	var raw []json.RawMessage
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		return nil, err
	}
	kind := method.Type()
	if len(raw) != kind.NumIn() {
		return nil, fmt.Errorf("%s.%s takes %d arguments, got %d", object, name, kind.NumIn(), len(raw))
	}
	args := make([]reflect.Value, len(raw))
	for i := range raw {
		holder := reflect.New(kind.In(i))
		if err := json.Unmarshal(raw[i], holder.Interface()); err != nil {
			return nil, err
		}
		args[i] = holder.Elem()
	}
	defer func() {
		if recovered := recover(); recovered != nil {
			result, err = nil, fmt.Errorf("%s.%s is not available in the bridge", object, name)
		}
	}()
	out := method.Call(args)
	if n := len(out); n > 0 && !out[n-1].IsNil() && out[n-1].Type().Implements(reflect.TypeFor[error]()) {
		return nil, errors.New(erp.Public(out[n-1].Interface().(error)).Error())
	}
	if len(out) == 0 || out[0].Type().Implements(reflect.TypeFor[error]()) {
		return nil, nil
	}
	return out[0].Interface(), nil
}
