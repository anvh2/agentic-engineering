package acpclient

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/acpadapter"
	configurationapi "github.com/anvh2/agentic-engineering/app/internal/service/configuration/api"
)

// managedFixture serves a Claude-like adapter archive and counts handshakes.
type managedFixture struct {
	managed   *Managed
	manager   *acpadapter.Manager
	probes    int
	probeErr  error
	cliOutput string
	cliErr    error
	clock     time.Time
}

func newManagedFixture(t *testing.T, license acpadapter.LicenseStatus) *managedFixture {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	header := &zip.FileHeader{Name: "claude-agent-acp", Method: zip.Deflate}
	header.SetMode(0o755)
	w, err := zw.CreateHeader(header)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = w.Write([]byte("#!/bin/sh\n"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(buf.Bytes()) }))
	t.Cleanup(server.Close)
	manifest := acpadapter.Manifest{
		Adapters: map[string]acpadapter.Adapter{"Claude": {
			Harness: "Claude",
			CLIEnv:  "CLAUDE_CODE_EXECUTABLE",
			MinCLI:  "2.1.328",
			Adapter: acpadapter.Component{
				Name:    "claude-agent-acp",
				Version: "1.0.0",
				Entry:   "claude-agent-acp",
				Only:    []string{"claude-agent-acp"},
				License: license,
				Artifacts: map[string]acpadapter.Artifact{"*": {
					URL:    server.URL,
					Digest: acpadapter.Digest("sha256:" + hex.EncodeToString(sum[:])),
					Format: acpadapter.FormatZip,
				}},
			},
		}},
	}
	manager, err := acpadapter.New(acpadapter.Options{Root: t.TempDir(), Manifest: manifest})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(manager.Close)
	f := &managedFixture{manager: manager, cliOutput: "2.1.400 (Claude Code)", clock: time.Unix(1000, 0)}
	f.managed = NewManaged(manager)
	f.managed.probe = func(context.Context, string, string, acpadapter.Launch) error { f.probes++; return f.probeErr }
	f.managed.version = func(context.Context, string) (string, error) { return f.cliOutput, f.cliErr }
	f.managed.now = func() time.Time { return f.clock }
	return f
}

func (f *managedFixture) install(t *testing.T) {
	t.Helper()
	if _, err := f.manager.Ensure(context.Background(), "Claude", false); err != nil {
		t.Fatal(err)
	}
}

func TestManagedResolveInstallsLazilyAndCachesTheHandshake(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	for range 3 {
		launch, err := f.managed.Resolve(context.Background(), "Claude", "/usr/bin/claude")
		if err != nil || launch.Executable == "" || launch.Executable[0] != '/' {
			t.Fatalf("launch = %+v, %v", launch, err)
		}
	}
	if f.probes != 1 {
		t.Fatalf("handshakes = %d, want 1 for an unchanged adapter and CLI", f.probes)
	}
}

func TestManagedResolveRefusesAnIncompatibleOrUnreadableCLI(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	f.cliOutput = "2.0.1 (Claude Code)"
	_, err := f.managed.Resolve(context.Background(), "Claude", "/usr/bin/claude")
	if ae, ok := acpadapter.As(err); !ok || ae.Kind != acpadapter.KindIncompatible {
		t.Fatalf("old CLI: %v", err)
	}
	f.cliErr = errors.New("exec failed")
	_, err = f.managed.Resolve(context.Background(), "Claude", "/usr/bin/claude")
	if ae, ok := acpadapter.As(err); !ok || ae.Kind != acpadapter.KindIncompatible {
		t.Fatalf("unreadable CLI: %v", err)
	}
	if f.probes != 0 {
		t.Fatal("no handshake may run against an unsupported CLI")
	}
}

func TestManagedFailedHandshakeIsRememberedBrieflyThenRetried(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	f.probeErr = acpadapter.NewError("Claude", acpadapter.KindProtocol, errors.New("bad handshake"))
	for range 2 {
		if _, err := f.managed.Resolve(context.Background(), "Claude", "/c"); err == nil {
			t.Fatal("a failed handshake must fail resolution")
		}
	}
	if f.probes != 1 {
		t.Fatalf("handshakes = %d, want 1 within the retry window", f.probes)
	}
	f.clock = f.clock.Add(failedProbeTTL + time.Second)
	f.probeErr = nil
	if _, err := f.managed.Resolve(context.Background(), "Claude", "/c"); err != nil || f.probes != 2 {
		t.Fatalf("after the window: err=%v probes=%d", err, f.probes)
	}
}

func TestManagedCancelledHandshakeIsNotRemembered(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	ctx, cancel := context.WithCancel(context.Background())
	f.managed.probe = func(context.Context, string, string, acpadapter.Launch) error { cancel(); return context.Canceled }
	if _, err := f.managed.Resolve(ctx, "Claude", "/c"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	f.managed.probe = func(context.Context, string, string, acpadapter.Launch) error { f.probes++; return nil }
	if _, err := f.managed.Resolve(context.Background(), "Claude", "/c"); err != nil || f.probes != 1 {
		t.Fatalf("err=%v probes=%d", err, f.probes)
	}
}

func TestDecorateReportsEachReadinessLayer(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	status := func() configurationapi.Status {
		s := configurationapi.Status{
			Name:           "Claude",
			Path:           "/c",
			State:          "Connected",
			Authentication: "Authenticated",
		}
		f.managed.Decorate(context.Background(), &s)
		return s
	}
	s := status()
	if s.Runtime.Ready || s.Runtime.Adapter.State != "Not installed" || s.Runtime.Adapter.Action != "install" || s.State != "Connected" {
		t.Fatalf("not installed: %+v", s.Runtime)
	}
	if s.Runtime.Execution.State != "Not verified" {
		t.Fatalf("execution must stay unverified: %+v", s.Runtime.Execution)
	}
	f.install(t)
	if s = status(); !s.Runtime.Ready || s.Runtime.Protocol.State != "Ready" || s.Runtime.Adapter.State != "Installed" {
		t.Fatalf("installed: %+v", s.Runtime)
	}
	f.cliOutput = "2.0.0"
	if s = status(); s.Runtime.Ready || s.Runtime.Protocol.State != "Incompatible" || s.Runtime.Protocol.Diagnostic == "" {
		t.Fatalf("incompatible: %+v", s.Runtime)
	}
	f.cliOutput = "2.1.400"
	f.probeErr = acpadapter.NewError("Claude", acpadapter.KindProtocol, errors.New("secret provider text"))
	s = status()
	if s.Runtime.Ready || s.Runtime.Protocol.State != "Failed" || s.Runtime.Protocol.Kind != string(acpadapter.KindProtocol) {
		t.Fatalf("handshake failed: %+v", s.Runtime)
	}
	if bytes.Contains([]byte(s.Runtime.Protocol.Diagnostic), []byte("secret provider text")) {
		t.Fatal("protocol diagnostics must not expose adapter output")
	}
}

func TestDecorateWaitsForTheNativeLogin(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	f.install(t)
	s := configurationapi.Status{Name: "Claude", Path: "/c", State: "Not authenticated"}
	f.managed.Decorate(context.Background(), &s)
	if s.Runtime.Ready || f.probes != 0 {
		t.Fatalf("a signed-out CLI must not be probed: %+v probes=%d", s.Runtime, f.probes)
	}
}

func TestInstallNeedsConsentForAPendingLicenceAndRetriesFailures(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicensePending)
	layer := f.managed.Install("Claude", false)
	if layer.Action != "confirm" || layer.State != "Confirmation needed" {
		t.Fatalf("without consent: %+v", layer)
	}
	s := configurationapi.Status{Name: "Claude", State: "Connected"}
	f.managed.Decorate(context.Background(), &s)
	if s.Runtime.Adapter.Action != "confirm" {
		t.Fatalf("pending licence must ask for confirmation: %+v", s.Runtime.Adapter)
	}
	f.managed.Install("Claude", true)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := f.manager.Installed("Claude"); ok {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("consented installation did not finish")
}

func TestManagedHandshakeIsRepeatedWhenTheExecutableChanges(t *testing.T) {
	f := newManagedFixture(t, acpadapter.LicenseApproved)
	inst, err := f.manager.Ensure(context.Background(), "Claude", false)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := f.managed.Resolve(context.Background(), "Claude", "/c"); err != nil {
			t.Fatal(err)
		}
	}
	if f.probes != 1 {
		t.Fatalf("probes = %d, want 1", f.probes)
	}
	later := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(inst.Executable, later, later); err != nil {
		t.Fatal(err)
	}
	if _, err := f.managed.Resolve(context.Background(), "Claude", "/c"); err != nil || f.probes != 2 {
		t.Fatalf("a modified adapter must be probed again: err=%v probes=%d", err, f.probes)
	}
	f.cliOutput = "2.1.500 (Claude Code)"
	if _, err := f.managed.Resolve(context.Background(), "Claude", "/c"); err != nil || f.probes != 3 {
		t.Fatalf("a new CLI version must be probed again: err=%v probes=%d", err, f.probes)
	}
	if _, err := f.managed.Resolve(context.Background(), "Claude", "/other/c"); err != nil || f.probes != 4 {
		t.Fatalf("a different CLI path must be probed again: err=%v probes=%d", err, f.probes)
	}
}
