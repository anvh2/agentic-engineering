package doctor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// fakeCLI answers native CLI invocations by their joined arguments.
type fakeCLI struct {
	mu        sync.Mutex
	calls     []string
	responses map[string]fakeResponse
	release   chan struct{}
	active    int
}

type fakeResponse struct {
	out   string
	err   error
	block bool
}

func (f *fakeCLI) run(ctx context.Context, dir, path string, args ...string) ([]byte, error) {
	key := filepath.Base(path) + " " + strings.Join(args, " ")
	f.mu.Lock()
	f.calls = append(f.calls, key)
	response, ok := f.responses[key]
	release := f.release
	f.mu.Unlock()
	if !ok {
		return nil, errors.New("unexpected invocation: " + key)
	}
	f.mu.Lock()
	f.active++
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.mu.Unlock()
	}()
	if response.block {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-release:
		}
	}
	return []byte(response.out), response.err
}

func (f *fakeCLI) running() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active
}

func (f *fakeCLI) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func newTestDiscoverer(f *fakeCLI) *Discoverer {
	return &Discoverer{
		Timeout: 2 * time.Second,
		Locate:  func(name string) (string, error) { return "/fake/bin/" + name, nil },
		Run:     f.run,
	}
}

func TestMCPUnsupportedHarness(t *testing.T) {
	result := newTestDiscoverer(&fakeCLI{}).MCP(context.Background(), Request{Harness: "GEMINI"})
	if len(result.Servers) != 0 || len(result.Warnings) != 1 {
		t.Fatalf("unsupported harness: %+v", result)
	}
	plugins := newTestDiscoverer(&fakeCLI{}).Plugins(context.Background(), Request{Harness: "GEMINI"})
	if len(plugins.Plugins) != 0 || len(plugins.Warnings) != 1 {
		t.Fatalf("unsupported harness: %+v", plugins)
	}
}

func TestMCPNativeFailureFallsBackToDeclaredFiles(t *testing.T) {
	home := t.TempDir()
	writeInventoryFixture(t, filepath.Join(home, ".claude.json"), `{"mcpServers":{"global":{"command":"x"}}}`)
	cli := &fakeCLI{responses: map[string]fakeResponse{"claude mcp list": {err: &exec.ExitError{ProcessState: exitedWith(t, 3)}}}}
	result := newTestDiscoverer(cli).MCP(context.Background(), Request{Harness: "CLAUDE", Home: home})
	if len(result.Servers) != 1 || result.Servers[0].Origin != "file" || result.Servers[0].Connection != "unverified" || result.Servers[0].Enabled != "unverified" {
		t.Fatalf("declared fallback must stay unverified: %+v", result.Servers)
	}
	if !strings.Contains(strings.Join(result.Warnings, "|"), "exited with status 3") {
		t.Fatalf("fallback must say why: %v", result.Warnings)
	}
}

func TestMCPCLIUnavailableFallsBackToDeclaredFiles(t *testing.T) {
	codexHome := t.TempDir()
	writeInventoryFixture(t, filepath.Join(codexHome, "config.toml"), "[mcp_servers.node_repl]\ncommand = \"private\"\n")
	d := newTestDiscoverer(&fakeCLI{})
	d.Locate = func(string) (string, error) { return "", errors.New("not found") }
	result := d.MCP(context.Background(), Request{Harness: "CODEX", CodexHome: codexHome})
	if len(result.Servers) != 1 || result.Servers[0].Origin != "file" {
		t.Fatalf("unexpected servers: %+v", result.Servers)
	}
	if !strings.Contains(strings.Join(result.Warnings, "|"), "executable not found") {
		t.Fatalf("missing reason: %v", result.Warnings)
	}
}

func TestMCPTimeoutFallsBackWithoutBlocking(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{"codex mcp list --json": {block: true}}}
	d := newTestDiscoverer(cli)
	d.Timeout = 30 * time.Millisecond
	start := time.Now()
	result := d.MCP(context.Background(), Request{Harness: "CODEX", CodexHome: t.TempDir()})
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Fatalf("timeout was not enforced: %s", elapsed)
	}
	if !strings.Contains(strings.Join(result.Warnings, "|"), "timed out") {
		t.Fatalf("timeout must be reported: %v", result.Warnings)
	}
}

func TestMCPCallerCancellationReturnsDeclaredFiles(t *testing.T) {
	cli := &fakeCLI{responses: map[string]fakeResponse{"codex mcp list --json": {block: true}}}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		result := newTestDiscoverer(cli).MCP(ctx, Request{Harness: "CODEX", CodexHome: t.TempDir()})
		if !strings.Contains(strings.Join(result.Warnings, "|"), "cancelled") {
			t.Errorf("cancellation must be reported: %v", result.Warnings)
		}
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled discovery did not return")
	}
}

func TestMCPCoalescesIdenticalInFlightRequests(t *testing.T) {
	cli := &fakeCLI{
		release:   make(chan struct{}),
		responses: map[string]fakeResponse{"codex mcp list --json": {out: `[]`, block: true}},
	}
	d := newTestDiscoverer(cli)
	req := Request{Harness: "CODEX", CodexHome: t.TempDir()}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d.MCP(context.Background(), req)
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(cli.release)
	wg.Wait()
	if got := cli.callCount(); got != 1 {
		t.Fatalf("concurrent identical refreshes must share one CLI run, got %d", got)
	}
	cli.release = nil
	cli.responses["codex mcp list --json"] = fakeResponse{out: `[]`}
	d.MCP(context.Background(), req)
	if got := cli.callCount(); got != 2 {
		t.Fatalf("a later refresh must run again, not read a cache; got %d runs", got)
	}
}

// One caller leaving must not turn the run another caller still waits for
// into a "cancelled" result: the waiting caller gets the native answer.
func TestMCPOneCallerLeavingDoesNotCancelTheSharedRun(t *testing.T) {
	cli := &fakeCLI{
		release:   make(chan struct{}),
		responses: map[string]fakeResponse{"codex mcp list --json": {out: `[{"name":"docs","enabled":true,"transport":{"type":"streamable_http","url":"https://example.invalid/mcp"}}]`, block: true}},
	}
	d := newTestDiscoverer(cli)
	req := Request{Harness: "CODEX", CodexHome: t.TempDir()}
	leaver, leave := context.WithCancel(context.Background())
	var left, stayed doctorapi.MCPInventory
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); left = d.MCP(leaver, req) }()
	time.Sleep(20 * time.Millisecond)
	go func() { defer wg.Done(); stayed = d.MCP(context.Background(), req) }()
	time.Sleep(20 * time.Millisecond)
	leave()
	time.Sleep(20 * time.Millisecond)
	close(cli.release)
	wg.Wait()
	if !strings.Contains(strings.Join(left.Warnings, "|"), "cancelled") {
		t.Fatalf("the caller that left must be told: %v", left.Warnings)
	}
	if strings.Contains(strings.Join(stayed.Warnings, "|"), "cancelled") || len(stayed.Servers) != 1 {
		t.Fatalf("the caller that stayed must get the native result, got %+v", stayed)
	}
	if got := cli.callCount(); got != 1 {
		t.Fatalf("the callers must have shared one CLI run, got %d", got)
	}
}

// When every caller has left, the native process is stopped and a later call
// starts a fresh run instead of joining the abandoned one.
func TestMCPRunIsStoppedWhenEveryCallerLeaves(t *testing.T) {
	cli := &fakeCLI{
		release:   make(chan struct{}),
		responses: map[string]fakeResponse{"codex mcp list --json": {block: true}},
	}
	d := newTestDiscoverer(cli)
	d.Timeout = time.Minute // only the callers' departure may stop the run
	req := Request{Harness: "CODEX", CodexHome: t.TempDir()}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); d.MCP(ctx, req) }()
	deadline := time.Now().Add(time.Second)
	for cli.running() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	for cli.running() != 0 && time.Now().Before(deadline.Add(time.Second)) {
		time.Sleep(5 * time.Millisecond)
	}
	if cli.running() != 0 {
		t.Fatal("the native CLI run kept going after its only caller left")
	}
	cli.mu.Lock()
	cli.responses["codex mcp list --json"] = fakeResponse{out: `[]`}
	cli.mu.Unlock()
	result := d.MCP(context.Background(), req)
	if strings.Contains(strings.Join(result.Warnings, "|"), "cancelled") || cli.callCount() != 2 {
		t.Fatalf("a later call must start its own run: calls %d, %+v", cli.callCount(), result)
	}
}

func TestPluginsUnavailableCLIFallsBackToRegistry(t *testing.T) {
	home := t.TempDir()
	writeInventoryFixture(t, filepath.Join(home, ".claude", "plugins", "installed_plugins.json"), `{"version":2,"plugins":{"sample@market":[{"scope":"user"}]}}`)
	d := newTestDiscoverer(&fakeCLI{})
	d.Locate = func(string) (string, error) { return "", errors.New("not found") }
	result := d.Plugins(context.Background(), Request{Harness: "CLAUDE", Home: home})
	if len(result.Plugins) != 1 || result.Plugins[0].Origin != "file" || result.Plugins[0].Enabled != "unverified" {
		t.Fatalf("registry fallback: %+v", result.Plugins)
	}
	if !strings.Contains(strings.Join(result.Warnings, "|"), "executable not found") {
		t.Fatalf("missing reason: %v", result.Warnings)
	}
}

// writeScript creates a stand-in CLI. Builds that forbid native launches
// (agentmock) cannot run it, so those builds skip the process tests.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	if err := agent.NativeLaunchAllowed(); err != nil {
		t.Skip(err)
	}
	path := filepath.Join(t.TempDir(), "cli")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func exitedWith(t *testing.T, code int) *os.ProcessState {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exit "+strconv.Itoa(code))
	_ = cmd.Run()
	return cmd.ProcessState
}

func TestRunNativeReturnsStdout(t *testing.T) {
	out, err := runNative(context.Background(), t.TempDir(), writeScript(t, `echo '[]'; echo noise >&2`))
	if err != nil || strings.TrimSpace(string(out)) != "[]" {
		t.Fatalf("out=%q err=%v", out, err)
	}
}

func TestRunNativeReportsExitStatus(t *testing.T) {
	_, err := runNative(context.Background(), t.TempDir(), writeScript(t, `exit 7`))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 7 {
		t.Fatalf("expected exit status 7, got %v", err)
	}
}

func TestRunNativeBoundsOutput(t *testing.T) {
	_, err := runNative(context.Background(), t.TempDir(), writeScript(t, `head -c 5000000 /dev/zero`))
	if !errors.Is(err, errOutputTooLarge) {
		t.Fatalf("oversized output must be rejected, got %v", err)
	}
}

func TestRunNativeKillsProcessGroupOnCancellation(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	script := writeScript(t, `sleep 60 &
echo $! > `+pidFile+`
wait`)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	// Cancel only once the script has started its child, so the test does not
	// depend on how quickly a loaded machine starts a shell.
	go func() {
		for ctx.Err() == nil {
			if raw, err := os.ReadFile(pidFile); err == nil && strings.HasSuffix(string(raw), "\n") {
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	start := time.Now()
	_, err := runNative(ctx, t.TempDir(), script)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > 20*time.Second {
		t.Fatalf("process was not stopped promptly: %s", elapsed)
	}
	raw, readErr := os.ReadFile(pidFile)
	if readErr != nil {
		t.Fatal(readErr)
	}
	pid, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil {
		t.Fatal(convErr)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(pid, 0) != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	_ = syscall.Kill(pid, syscall.SIGKILL)
	t.Fatal("child started by the CLI outlived the cancellation")
}

func TestRunNativeReportsTimeout(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, err := runNative(ctx, t.TempDir(), writeScript(t, `sleep 60`)); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline exceeded, got %v", err)
	}
}

func TestReasonDoesNotExposeOutput(t *testing.T) {
	d := &Discoverer{Timeout: time.Second}
	got := d.reason(errors.New("secret-token in output"))
	if strings.Contains(got, "secret-token") {
		t.Fatalf("reason leaked output: %q", got)
	}
}
