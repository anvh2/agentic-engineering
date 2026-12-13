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

const failedProbeTTL = 30 * time.Second

const cliVersionDeadline = 10 * time.Second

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
		return acpadapter.Launch{}, ctx.Err()
	}
	m.mu.Lock()
	m.ready[key] = probeResult{err: err, at: m.now()}
	m.mu.Unlock()
	return launch, err
}

func (m *Managed) Install(harness string, consent bool) configurationapi.Layer {
	return adapterLayer(m.manager.Start(harness, consent))
}

func (m *Managed) Decorate(ctx context.Context, status *configurationapi.Status) {
	state := m.manager.State(status.Name)
	rt := &status.Runtime
	rt.Execution = configurationapi.Layer{
		State:      "NOT_VERIFIED",
		Diagnostic: "Proven by the first chat turn; no inference is run to check it.",
	}
	rt.Adapter = adapterLayer(state)
	rt.Protocol = configurationapi.Layer{State: "WAITING", Diagnostic: "Checked once the adapter is installed."}
	if state.Phase != acpadapter.PhaseInstalled {
		return
	}
	if status.State != "CONNECTED" {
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
		rt.Protocol = configurationapi.Layer{State: "READY", Diagnostic: "The adapter completed the ACP handshake."}
		rt.Ready = true
	case ctx.Err() != nil:
		rt.Protocol = configurationapi.Layer{State: "UNKNOWN", Diagnostic: "The check was cancelled."}
	case isAdapter:
		rt.Protocol = configurationapi.Layer{
			State:      "FAILED",
			Kind:       string(ae.Kind),
			Diagnostic: ae.Public() + ". " + ae.Advice(),
			Retryable:  ae.Retryable(),
		}
		if ae.Kind == acpadapter.KindIncompatible {
			rt.Protocol.State = "INCOMPATIBLE"
		}
	default:
		rt.Protocol = configurationapi.Layer{State: "FAILED", Diagnostic: "The ACP handshake failed."}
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
		layer.State = "INSTALLED"
		layer.Diagnostic = fmt.Sprintf("%s %s is installed in the application data directory.", s.Component, s.Version)
	case acpadapter.PhaseInstalling:
		layer.State = "INSTALLING"
		layer.Diagnostic = fmt.Sprintf("Downloading %s %s from its upstream release.", s.Component, s.Version)
	case acpadapter.PhaseFailed:
		layer.State = "FAILED"
		layer.Diagnostic = s.Error + ". " + s.Advice
		layer.Action = "RETRY"
		if s.Kind == acpadapter.KindConsentRequired {
			layer.State, layer.Action = "CONFIRMATION_NEEDED", "CONFIRM"
		}
		if !s.Retryable && s.Kind != acpadapter.KindConsentRequired {
			layer.Action = ""
		}
	default:
		layer.State = "NOT_INSTALLED"
		layer.Diagnostic = "Installed on first use, or now from Team › Harnesses."
		layer.Action = "INSTALL"
		if s.License == acpadapter.LicensePending {
			layer.Action = "CONFIRM"
		}
	}
	return layer
}
