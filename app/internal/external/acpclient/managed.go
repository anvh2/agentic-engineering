package acpclient

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	configurationapi "github.com/anvh2/agentic-engineering/app/internal/service/configuration/api"
)

// failedProbeTTL keeps a failed handshake from being retried on every status
// refresh; a success is kept until the adapter or the CLI changes.
const failedProbeTTL = 30 * time.Second

// cliVersionDeadline bounds reading the native CLI's version.
const cliVersionDeadline = 10 * time.Second

// Managed resolves adapters through the application-owned installation. It
// installs lazily, checks the native CLI version and completes an ACP
// handshake before it reports an adapter ready.
type Managed struct {
	manager *acpadapter.Manager
	probe   func(ctx context.Context, harness, cliPath string, launch acpadapter.Launch) error
	version func(ctx context.Context, cliPath string) (string, error)
	now     func() time.Time

	mu    sync.Mutex
	ready map[string]probeResult
}

type probeResult struct {
	err error
	at  time.Time
}

// NewManaged wraps an adapter manager.
func NewManaged(manager *acpadapter.Manager) *Managed {
	return &Managed{
		manager: manager,
		probe:   Probe,
		version: cliVersion,
		now:     time.Now,
		ready:   map[string]probeResult{},
	}
}

func cliVersion(ctx context.Context, cliPath string) (string, error) {
	if err := agent.NativeLaunchAllowed(); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, cliVersionDeadline)
	defer cancel()
	out, err := exec.CommandContext(ctx, cliPath, "--version").Output()
	return strings.TrimSpace(string(out)), err
}

// Resolve implements Resolver: the adapter is installed if needed, supported
// by the CLI, and known to complete the ACP handshake.
func (m *Managed) Resolve(ctx context.Context, harness, cliPath string) (acpadapter.Launch, error) {
	inst, err := m.manager.Ensure(ctx, harness, false)
	if err != nil {
		return acpadapter.Launch{}, err
	}
	return m.verify(ctx, inst, cliPath)
}

func (m *Managed) verify(ctx context.Context, inst acpadapter.Installed, cliPath string) (acpadapter.Launch, error) {
	version, err := m.version(ctx, cliPath)
	if err != nil {
		return acpadapter.Launch{}, acpadapter.NewError(inst.Harness, acpadapter.KindIncompatible, fmt.Errorf("the %s version could not be read", inst.Harness))
	}
	if err := m.manager.CheckCLI(inst.Harness, version); err != nil {
		return acpadapter.Launch{}, err
	}
	launch, err := m.manager.Launch(inst, cliPath)
	if err != nil {
		return acpadapter.Launch{}, err
	}
	key := strings.Join([]string{inst.Harness, inst.AdapterVersion, inst.RuntimeVersion, inst.Identity, cliPath, version}, "\x00")
	m.mu.Lock()
	cached, ok := m.ready[key]
	m.mu.Unlock()
	if ok && (cached.err == nil || m.now().Sub(cached.at) < failedProbeTTL) {
		return launch, cached.err
	}
	err = m.probe(ctx, inst.Harness, cliPath, launch)
	if ctx.Err() != nil {
		return acpadapter.Launch{}, ctx.Err() // a cancelled probe says nothing about the adapter
	}
	m.mu.Lock()
	m.ready[key] = probeResult{err: err, at: m.now()}
	m.mu.Unlock()
	return launch, err
}

// Install starts installing the adapter in the background. consent confirms a
// component whose licence review is open. Calling it again retries a failure.
func (m *Managed) Install(harness string, consent bool) configurationapi.Layer {
	return adapterLayer(m.manager.Start(harness, consent))
}

// Decorate fills in status.Runtime. It never installs anything; it reports an
// installation in progress, and verifies an installed adapter against the CLI.
func (m *Managed) Decorate(ctx context.Context, status *configurationapi.Status) {
	state := m.manager.State(status.Name)
	rt := &status.Runtime
	rt.Execution = configurationapi.Layer{
		State:      "Not verified",
		Diagnostic: "Proven by the first chat turn; no inference is run to check it.",
	}
	rt.Adapter = adapterLayer(state)
	rt.Protocol = configurationapi.Layer{State: "Waiting", Diagnostic: "Checked once the adapter is installed."}
	if state.Phase != acpadapter.PhaseInstalled {
		return
	}
	if status.State != "Connected" {
		rt.Protocol.Diagnostic = "Checked once the native CLI is signed in."
		return
	}
	inst, ok := m.manager.Installed(status.Name)
	if !ok {
		return
	}
	_, err := m.verify(ctx, inst, status.Path)
	switch ae, isAdapter := acpadapter.As(err); {
	case err == nil:
		rt.Protocol = configurationapi.Layer{State: "Ready", Diagnostic: "The adapter completed the ACP handshake."}
		rt.Ready = true
	case ctx.Err() != nil:
		rt.Protocol = configurationapi.Layer{State: "Unknown", Diagnostic: "The check was cancelled."}
	case isAdapter:
		rt.Protocol = configurationapi.Layer{
			State:      "Failed",
			Kind:       string(ae.Kind),
			Diagnostic: ae.Public() + ". " + ae.Advice(),
			Retryable:  ae.Retryable(),
		}
		if ae.Kind == acpadapter.KindIncompatible {
			rt.Protocol.State = "Incompatible"
		}
	default:
		rt.Protocol = configurationapi.Layer{State: "Failed", Diagnostic: "The ACP handshake failed."}
	}
}

func adapterLayer(s acpadapter.State) configurationapi.Layer {
	layer := configurationapi.Layer{
		Version:   s.Version,
		Done:      s.Done,
		Total:     s.Total,
		Kind:      string(s.Kind),
		Retryable: s.Retryable,
	}
	if s.License == acpadapter.LicensePending {
		layer.Notice = s.LicenseNote
	}
	switch s.Phase {
	case acpadapter.PhaseInstalled:
		layer.State = "Installed"
		layer.Diagnostic = fmt.Sprintf("%s %s is installed in the application data directory.", s.Component, s.Version)
	case acpadapter.PhaseInstalling:
		layer.State = "Installing"
		layer.Diagnostic = fmt.Sprintf("Downloading %s %s from its upstream release.", s.Component, s.Version)
	case acpadapter.PhaseFailed:
		layer.State = "Failed"
		layer.Diagnostic = s.Error + ". " + s.Advice
		layer.Action = "retry"
		if s.Kind == acpadapter.KindConsentRequired {
			layer.State, layer.Action = "Confirmation needed", "confirm"
		}
		if !s.Retryable && s.Kind != acpadapter.KindConsentRequired {
			layer.Action = ""
		}
	default:
		layer.State = "Not installed"
		layer.Diagnostic = "Installed on first use, or now from Team › Harnesses."
		layer.Action = "install"
		if s.License == acpadapter.LicensePending {
			layer.Action = "confirm"
		}
	}
	return layer
}
