package doctor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"

	doctorapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
)

const (
	// DefaultNativeTimeout bounds one discovery. `claude mcp list` health-checks
	// every approved server, so it is the slowest native call.
	DefaultNativeTimeout = 20 * time.Second

	maxNativeOutput = 4 << 20
	nativeWaitDelay = 2 * time.Second
)

var (
	errCLIUnavailable = errors.New("native CLI unavailable")
	errOutputTooLarge = errors.New("native CLI output exceeds the size limit")
	errUnrecognized   = errors.New("native CLI output not recognized")
	errNativeDisabled = errors.New("native launches are disabled in this build")
)

// Request names one discovery. Home and CodexHome are resolved by the caller
// so the service reads no process environment itself.
type Request struct {
	Harness   string
	Project   string
	Home      string
	CodexHome string
}

// Discoverer lists MCP servers and plugins through the native CLIs and falls
// back to declared configuration files when a CLI is unavailable. It runs only
// when called; identical in-flight requests share one CLI invocation.
type Discoverer struct {
	Timeout time.Duration
	Locate  func(name string) (string, error)
	Run     func(ctx context.Context, dir, path string, args ...string) ([]byte, error)

	flights flightGroup
}

// NewDiscoverer finds the native CLIs on the same search paths as the harness
// scan, without probing their version or login.
func NewDiscoverer() *Discoverer {
	return &Discoverer{Timeout: DefaultNativeTimeout, Locate: discovery.Locate, Run: runNative}
}

// MCP lists MCP servers for the harness. The result always carries the file
// declarations; native output adds enabled and connection state.
func (d *Discoverer) MCP(ctx context.Context, req Request) doctorapi.MCPInventory {
	provider, ok := mcpProviders[req.Harness]
	if !ok {
		return doctorapi.MCPInventory{
			Servers:  []doctorapi.MCPServer{},
			Warnings: []string{"Native MCP discovery is not implemented for this harness"},
		}
	}
	key := strings.Join([]string{"mcp", req.Harness, req.Project, req.Home, req.CodexHome}, "\x00")
	// The shared run and a caller that leaves each read the declared files for
	// themselves: they run on different goroutines and must not share a slice.
	result, err := flightDo(ctx, &d.flights, key, func(ctx context.Context) doctorapi.MCPInventory {
		return d.nativeMCP(ctx, req, provider, provider.declared(req))
	})
	if err != nil {
		declared := provider.declared(req)
		declared.Warnings = append(declared.Warnings, "Native discovery was cancelled; showing declared configuration only")
		return declared
	}
	return result
}

func (d *Discoverer) nativeMCP(ctx context.Context, req Request, p mcpProvider, declared doctorapi.MCPInventory) doctorapi.MCPInventory {
	ctx, cancel := context.WithTimeout(ctx, d.timeout())
	defer cancel()
	out, err := d.output(ctx, firstNonEmpty(req.Project, req.Home), p.binary, p.args...)
	var native []doctorapi.MCPServer
	if err == nil {
		native, err = p.parse(out)
	}
	if err != nil {
		declared.Warnings = append(declared.Warnings, p.fallbackWarning(d.reason(err)))
		return declared
	}
	result := doctorapi.MCPInventory{Servers: mergeMCP(native, declared.Servers, p.unmatched), Warnings: []string{}}
	for _, warning := range declared.Warnings {
		if warning != p.declaredWarning {
			result.Warnings = append(result.Warnings, warning)
		}
	}
	result.Warnings = append(result.Warnings, p.nativeWarning)
	return result
}

// Plugins lists installed plugins for the harness.
func (d *Discoverer) Plugins(ctx context.Context, req Request) doctorapi.PluginInventory {
	var run func(context.Context, Request) doctorapi.PluginInventory
	switch req.Harness {
	case "CLAUDE":
		run = d.claudePlugins
	case "CODEX":
		run = d.codexPlugins
	default:
		return doctorapi.PluginInventory{
			Plugins:  []doctorapi.Plugin{},
			Warnings: []string{"Plugin discovery is not implemented for this harness"},
		}
	}
	key := strings.Join([]string{"plugins", req.Harness, req.Home, req.CodexHome}, "\x00")
	result, err := flightDo(ctx, &d.flights, key, func(ctx context.Context) doctorapi.PluginInventory {
		ctx, cancel := context.WithTimeout(ctx, d.timeout())
		defer cancel()
		return run(ctx, req)
	})
	if err != nil {
		return doctorapi.PluginInventory{
			Plugins:  []doctorapi.Plugin{},
			Warnings: []string{"Native discovery was cancelled"},
		}
	}
	return result
}

func (d *Discoverer) timeout() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}
	return DefaultNativeTimeout
}

// output locates the native CLI and returns its stdout.
func (d *Discoverer) output(ctx context.Context, dir, binary string, args ...string) ([]byte, error) {
	if d.Locate == nil {
		return nil, fmt.Errorf("%w: %s", errCLIUnavailable, binary)
	}
	path, err := d.Locate(binary)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", errCLIUnavailable, binary)
	}
	run := d.Run
	if run == nil {
		run = runNative
	}
	return run(ctx, dir, path, args...)
}

// reason turns an error into a short sentence for the UI. It never includes
// command output, which can carry server arguments or tokens.
func (d *Discoverer) reason(err error) string {
	var exit *exec.ExitError
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out after " + d.timeout().String()
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, errCLIUnavailable):
		return "executable not found"
	case errors.Is(err, errNativeDisabled):
		return "native launches are disabled in this build"
	case errors.Is(err, errOutputTooLarge):
		return "output too large"
	case errors.Is(err, errUnrecognized):
		return "output format not recognized"
	case errors.As(err, &exit):
		return fmt.Sprintf("exited with status %d", exit.ExitCode())
	}
	return "could not run"
}

// runNative executes a read-only listing. The process group is killed on
// timeout or cancellation so MCP servers started by a health check do not
// outlive the listing.
func runNative(ctx context.Context, dir, path string, args ...string) ([]byte, error) {
	if err := agent.NativeLaunchAllowed(); err != nil {
		return nil, errors.Join(errNativeDisabled, err)
	}
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PATH="+agent.ResolvedPATH())
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = nativeWaitDelay
	stdout := &boundedBuffer{limit: maxNativeOutput}
	cmd.Stdout = stdout
	cmd.Stderr = io.Discard
	err := cmd.Run()
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	if stdout.exceeded {
		return nil, errOutputTooLarge
	}
	return stdout.data, nil
}

// boundedBuffer keeps at most limit bytes and remembers whether it dropped any.
type boundedBuffer struct {
	data     []byte
	limit    int
	exceeded bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	consumed := len(p)
	room := b.limit - len(b.data)
	if consumed > room {
		b.exceeded = true
		p = p[:max(room, 0)]
	}
	b.data = append(b.data, p...)
	return consumed, nil
}

// flightGroup lets concurrent identical discoveries share one native CLI run.
type flightGroup struct {
	mu    sync.Mutex
	calls map[string]*flightCall
}

type flightCall struct {
	done    chan struct{}
	value   any
	waiters int
	cancel  context.CancelFunc
}

// flightDo runs fn once per key at a time. The run belongs to the group, not
// to the caller that started it: a caller that leaves does not cancel it for
// the callers still waiting. When the last waiting caller leaves, the run is
// cancelled so its native process does not outlive the listing, and the next
// call starts a new run. Every caller waits for the shared result or for its
// own ctx, whichever ends first.
func flightDo[T any](ctx context.Context, g *flightGroup, key string, fn func(context.Context) T) (T, error) {
	g.mu.Lock()
	if g.calls == nil {
		g.calls = map[string]*flightCall{}
	}
	call, running := g.calls[key]
	if running {
		call.waiters++
	} else {
		runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
		call = &flightCall{done: make(chan struct{}), waiters: 1, cancel: cancel}
		g.calls[key] = call
		go func() {
			defer cancel()
			call.value = fn(runCtx)
			g.mu.Lock()
			if g.calls[key] == call {
				delete(g.calls, key)
			}
			g.mu.Unlock()
			close(call.done)
		}()
	}
	g.mu.Unlock()
	select {
	case <-call.done:
		return call.value.(T), nil
	case <-ctx.Done():
		g.mu.Lock()
		call.waiters--
		if call.waiters == 0 {
			call.cancel()
			if g.calls[key] == call {
				delete(g.calls, key)
			}
		}
		g.mu.Unlock()
		var zero T
		return zero, ctx.Err()
	}
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
