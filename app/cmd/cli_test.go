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
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
)

func TestTheBinaryActsAsTheCLIByNameOrCommand(t *testing.T) {
	cases := map[string]struct {
		args []string
		want bool
	}{
		"antra link":        {[]string{"/usr/local/bin/antra"}, true},
		"antra with args":   {[]string{"antra", "issue", "list"}, true},
		"windows":           {[]string{`antra.exe`, "version"}, true},
		"issue command":     {[]string{"/Applications/Antra.app/Contents/MacOS/Antra", "issue", "get", "1"}, true},
		"version command":   {[]string{"agentic-engineering", "version"}, true},
		"desktop":           {[]string{"agentic-engineering"}, false},
		"desktop with flag": {[]string{"agentic-engineering", "-psn_0_12345"}, false},
		"help":              {[]string{"/Applications/Antra.app/Contents/MacOS/Antra", "--help"}, true},
		"short help":        {[]string{"agentic-engineering", "-h"}, true},
		"watcher":           {[]string{"agentic-engineering", agent.WatchProcessesArg, "x"}, false},
		"empty":             {nil, false},
	}
	for name, c := range cases {
		if got := isCLI(c.args); got != c.want {
			t.Errorf("%s: isCLI(%v) = %v", name, c.args, got)
		}
	}
}

func TestTheCLIServerFollowsTheApplicationLifecycle(t *testing.T) {
	dir, err := os.MkdirTemp("", "acmd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	data := filepath.Join(dir, "data")
	if err := os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	app := &application{
		cfg:    config.Config{DataDir: data, ShutdownTimeout: 5 * time.Second},
		log:    logr.Discard(),
		grants: cli.NewGrants(cli.SocketPath(data)),
	}
	app.startCLI()
	if app.cliServer != nil {
		t.Fatal("the CLI server started before the runtime was published")
	}
	app.issues = &issueRuntime{}
	app.startCLI()
	if app.cliServer == nil {
		t.Fatal("the CLI server did not start")
	}
	if got := app.CLIBinDir(); got != filepath.Join(data, "bin") {
		t.Fatalf("bin dir = %s", got)
	}
	if _, err := os.Readlink(filepath.Join(data, "bin", cli.BinaryName)); err != nil {
		t.Fatalf("antra link = %v", err)
	}
	creds, revoke := app.CLIGrants().Issue(cli.Scope{AgentID: 1, ProjectID: 1}, time.Minute)
	defer revoke()
	client := cli.NewClient(creds.Socket, creds.Token)
	var public *cli.Error
	app.stopCLI(context.Background())
	if _, err := os.Stat(creds.Socket); !os.IsNotExist(err) {
		t.Fatalf("socket after stop = %v", err)
	}
	if _, err := client.ListIssues(context.Background(), cli.ListRequest{}); !errors.As(err, &public) || public.Code != cli.CodeNotRunning {
		t.Fatalf("after stop = %v", err)
	}
	app.notifyIssue(1)
}
