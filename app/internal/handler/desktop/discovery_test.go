package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
)

func useFakeDiscoverer(t *testing.T, run func(ctx context.Context, dir, path string, args ...string) ([]byte, error)) {
	t.Helper()
	previous := nativeDiscoverer
	nativeDiscoverer = &doctor.Discoverer{
		Timeout: time.Second,
		Locate:  func(name string) (string, error) { return "/fake/" + name, nil },
		Run:     run,
	}
	t.Cleanup(func() { nativeDiscoverer = previous })
}

func TestDiscoveryContextWithoutSession(t *testing.T) {
	if discoveryContext(nil) == nil {
		t.Fatal("a missing session must still give a usable context")
	}
	session := &Session{}
	if discoveryContext(session) == nil {
		t.Fatal("a session that is not ready must still give a usable context")
	}
	ctx, cancel := context.WithCancel(context.Background())
	session.Set(ctx)
	cancel()
	if discoveryContext(session).Err() == nil {
		t.Fatal("quitting the app must cancel a running listing")
	}
}

func TestAgentConnectionPluginAndMCPBindingsUseNativeCLIs(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	var calls []string
	useFakeDiscoverer(t, func(_ context.Context, _ string, path string, args ...string) ([]byte, error) {
		calls = append(calls, path[strings.LastIndex(path, "/")+1:]+" "+strings.Join(args, " "))
		if strings.HasPrefix(path, "/fake/claude") && args[0] == "plugin" {
			return []byte(`[{"id":"cc-plugin-privacy@builtin","scope":"user","enabled":true}]`), nil
		}
		return []byte(`[{"name":"cua_repl","enabled":true}]`), nil
	})
	connection := &AgentConnection{}
	plugins := connection.DiscoverUserPlugins("CLAUDE")
	if len(plugins.Plugins) != 1 || plugins.Plugins[0].Origin != "native" || plugins.Plugins[0].Enabled != "enabled" {
		t.Fatalf("plugins: %+v", plugins)
	}
	servers := connection.DiscoverUserMCP("CODEX")
	if len(servers.Servers) != 1 || servers.Servers[0].Name != "cua_repl" || servers.Servers[0].Origin != "native" {
		t.Fatalf("servers: %+v", servers)
	}
	if strings.Join(calls, "|") != "claude plugin list --json|codex mcp list --json" {
		t.Fatalf("native invocations: %v", calls)
	}
}

func TestBindingsReportNativeFailureAndUnsupportedHarness(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("CODEX_HOME", t.TempDir())
	useFakeDiscoverer(t, func(context.Context, string, string, ...string) ([]byte, error) {
		return nil, errors.New("boom")
	})
	connection := &AgentConnection{}
	if result := connection.DiscoverUserMCP("CLAUDE"); len(result.Warnings) == 0 {
		t.Fatalf("a failed native listing must warn: %+v", result)
	}
	if result := connection.DiscoverUserPlugins("GEMINI"); len(result.Plugins) != 0 || len(result.Warnings) != 1 {
		t.Fatalf("unsupported harness: %+v", result)
	}
	if result := (&IssueRuntime{}).DiscoverSelectedWorkspaceMCP("GEMINI"); len(result.Servers) != 0 || len(result.Warnings) != 1 {
		t.Fatalf("unsupported workspace harness: %+v", result)
	}
}
