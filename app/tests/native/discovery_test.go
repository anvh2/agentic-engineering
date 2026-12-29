//go:build nativeacceptance

package native_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
)

// nativeDiscoveryEnv opts in to comparing the discovery service with the real
// Claude and Codex CLIs on this machine. It runs only listing commands (no
// model call, no configuration change) and compares names, so no secret is
// read or printed.
const nativeDiscoveryEnv = "ANTRA_NATIVE_DISCOVERY"

func requireNativeDiscovery(t *testing.T) string {
	t.Helper()
	if os.Getenv(nativeDiscoveryEnv) == "" {
		t.Skip(nativeDiscoveryEnv + " is not set")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

func names(servers []string) []string {
	slices.Sort(servers)
	return slices.Compact(servers)
}

func TestNativeDiscoveryMatchesCodexMCPList(t *testing.T) {
	home := requireNativeDiscovery(t)
	path, err := discovery.Locate("codex")
	if err != nil {
		t.Skip("codex is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	raw, err := exec.CommandContext(ctx, path, "mcp", "list", "--json").Output()
	if err != nil {
		t.Fatal(err)
	}
	var listed []struct {
		Name    string `json:"name"`
		Enabled bool   `json:"enabled"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, server := range listed {
		want[server.Name] = server.Enabled
	}
	result := doctor.NewDiscoverer().MCP(ctx, doctor.Request{Harness: "CODEX", Home: home, CodexHome: home + "/.codex"})
	got := map[string]string{}
	for _, server := range result.Servers {
		if server.Origin == "native" {
			got[server.Name] = server.Enabled
		}
	}
	if len(got) != len(want) {
		t.Fatalf("native rows %d, codex lists %d: %v vs %v", len(got), len(want), got, want)
	}
	for name, enabled := range want {
		state, ok := got[name]
		if !ok || (enabled && state != "enabled") || (!enabled && state != "disabled") {
			t.Errorf("%s: codex enabled=%v, discovery says %q (present %v)", name, enabled, state, ok)
		}
	}
}

var claudeLine = regexp.MustCompile(`^(.+?): .* - (.+)$`)

func TestNativeDiscoveryMatchesClaudeMCPList(t *testing.T) {
	home := requireNativeDiscovery(t)
	path, err := discovery.Locate("claude")
	if err != nil {
		t.Skip("claude is not installed")
	}
	ctx, cancel := context.WithTimeout(context.Background(), doctor.DefaultNativeTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "mcp", "list")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "PATH="+agent.ResolvedPATH())
	raw, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for line := range strings.SplitSeq(string(raw), "\n") {
		if match := claudeLine.FindStringSubmatch(strings.TrimSpace(line)); match != nil {
			want = append(want, match[1])
		}
	}
	started := time.Now()
	result := doctor.NewDiscoverer().MCP(ctx, doctor.Request{Harness: "CLAUDE", Home: home})
	t.Logf("discovery took %s for %d native rows", time.Since(started).Round(time.Second), len(result.Servers))
	var got []string
	for _, server := range result.Servers {
		if server.Origin == "native" {
			got = append(got, server.Name)
		}
	}
	if !slices.Equal(names(got), names(want)) {
		t.Fatalf("discovery rows differ from claude mcp list:\n got  %v\n want %v", names(got), names(want))
	}
}
