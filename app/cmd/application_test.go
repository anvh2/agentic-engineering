package cmd

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/acpclient"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/internal/handler/desktop"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration/chat"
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
