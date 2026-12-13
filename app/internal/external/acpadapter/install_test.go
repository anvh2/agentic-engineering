package acpadapter

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func zipOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range files {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetMode(0o755)
		f, err := w.CreateHeader(header)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func tgzOf(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func sha256Of(b []byte) Digest {
	sum := sha256.Sum256(b)
	return Digest("sha256:" + hex.EncodeToString(sum[:]))
}

func sha512Of(b []byte) Digest {
	sum := sha512.Sum512(b)
	return Digest("sha512-" + base64.StdEncoding.EncodeToString(sum[:]))
}

// fixture serves the artifacts of a Claude-like (single binary, zip) and a
// Codex-like (script plus runtime, tar.gz) adapter and counts the requests.
type fixture struct {
	server   *httptest.Server
	hits     atomic.Int32
	claude   []byte
	codex    []byte
	node     []byte
	manifest Manifest
	handler  func(w http.ResponseWriter, r *http.Request, body []byte) bool // optional override
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		claude: zipOf(t, map[string]string{"claude-agent-acp": "#!/bin/sh\necho claude\n", "claude": "not needed"}),
		codex: tgzOf(t, map[string]string{"package/dist/index.js": "console.log(1)", "package/LICENSE": "Apache-2.0", "package/package.json": "{}",
			"package/extra.txt": "skipped"}),
		node: tgzOf(t, map[string]string{"node-v1/bin/node": "#!/bin/sh\n", "node-v1/LICENSE": "MIT", "node-v1/lib/big": "skipped"}),
	}
	bodies := map[string][]byte{"/claude.zip": f.claude, "/codex.tgz": f.codex, "/node.tgz": f.node}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		body, ok := bodies[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if f.handler != nil && f.handler(w, r, body) {
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(f.server.Close)
	u := f.server.URL
	platform := PlatformKey()
	f.manifest = Manifest{
		Adapters: map[string]Adapter{
			"CLAUDE": {
				Harness: "CLAUDE",
				CLIEnv:  "CLAUDE_CODE_EXECUTABLE",
				MinCLI:  "2.1.328",
				Adapter: Component{
					Name:      "claude-agent-acp",
					Version:   "1.0.0",
					Entry:     "claude-agent-acp",
					Only:      []string{"claude-agent-acp"},
					License:   LicenseApproved,
					Artifacts: map[string]Artifact{platform: {URL: u + "/claude.zip", Digest: sha256Of(f.claude), Size: int64(len(f.claude)), Format: FormatZip}},
				},
			},
			"CODEX": {
				Harness: "CODEX",
				CLIEnv:  "CODEX_PATH",
				MinCLI:  "0.172.0",
				Adapter: Component{
					Name:      "codex-acp",
					Version:   "2.0.0",
					Strip:     1,
					Entry:     "dist/index.js",
					Notices:   []string{"LICENSE"},
					Only:      []string{"dist/index.js", "LICENSE", "package.json"},
					License:   LicenseApproved,
					Artifacts: map[string]Artifact{"*": {URL: u + "/codex.tgz", Digest: sha512Of(f.codex), Format: FormatTarGz}},
				},
				Runtime: &Component{
					Name:      "node",
					Version:   "22.0.0",
					Strip:     1,
					Entry:     "bin/node",
					Notices:   []string{"LICENSE"},
					Only:      []string{"bin/node", "LICENSE"},
					License:   LicenseApproved,
					Artifacts: map[string]Artifact{platform: {URL: u + "/node.tgz", Digest: sha256Of(f.node), Format: FormatTarGz}},
				},
			},
		},
	}
	return f
}

func (f *fixture) manager(t *testing.T, root string) *Manager {
	t.Helper()
	if root == "" {
		root = t.TempDir()
	}
	m, err := New(Options{Root: root, Manifest: f.manifest})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m
}

func leftovers(t *testing.T, m *Manager, harness string) []string {
	t.Helper()
	var found []string
	entries, _ := os.ReadDir(m.harnessDir(harness))
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".staging-") || strings.HasPrefix(e.Name(), ".trash-") {
			found = append(found, e.Name())
		}
	}
	return found
}

func TestFreshInstallResolvesAbsolutePathsAndRepeatedInstallDownloadsNothing(t *testing.T) {
	f := newFixture(t)
	m := f.manager(t, "")
	ctx := context.Background()

	claude, err := m.Ensure(ctx, "CLAUDE", false)
	if err != nil || !filepath.IsAbs(claude.Executable) || len(claude.Args) != 0 {
		t.Fatalf("claude install: %+v, %v", claude, err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(claude.Executable), "claude")); !os.IsNotExist(err) {
		t.Fatalf("the bundled CLI copy must not be unpacked: %v", err)
	}
	codex, err := m.Ensure(ctx, "CODEX", false)
	if err != nil || !filepath.IsAbs(codex.Executable) || len(codex.Args) != 1 || !filepath.IsAbs(codex.Args[0]) || codex.RuntimeVersion != "22.0.0" {
		t.Fatalf("codex install: %+v, %v", codex, err)
	}
	for _, notice := range codex.Notices {
		if _, err := os.Stat(notice); err != nil {
			t.Fatalf("licence file was not kept: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(codex.Args[0]), "..", "extra.txt")); !os.IsNotExist(err) {
		t.Fatal("entries outside Only were unpacked")
	}
	hits := f.hits.Load()
	if _, err := m.Ensure(ctx, "CODEX", false); err != nil || f.hits.Load() != hits {
		t.Fatalf("a repeated install must not download: %d -> %d, %v", hits, f.hits.Load(), err)
	}
	if got := m.State("CODEX"); got.Phase != PhaseInstalled {
		t.Fatalf("state = %+v", got)
	}
	launch, err := m.Launch(codex, "/usr/local/bin/codex")
	if err != nil || launch.Executable != codex.Executable || launch.Env["CODEX_PATH"] != "/usr/local/bin/codex" {
		t.Fatalf("launch = %+v, %v", launch, err)
	}
	if _, err := m.Launch(codex, "codex"); err == nil {
		t.Fatal("a relative CLI path must be refused")
	}
	if left := leftovers(t, m, "CODEX"); len(left) != 0 {
		t.Fatalf("staging was left behind: %v", left)
	}
}

func TestCorruptedArtifactIsRejectedDiscardedAndRetried(t *testing.T) {
	f := newFixture(t)
	f.handler = func(w http.ResponseWriter, _ *http.Request, body []byte) bool {
		if f.hits.Load() == 1 {
			_, _ = w.Write(append([]byte("tampered"), body[8:]...))
			return true
		}
		return false
	}
	m := f.manager(t, "")
	_, err := m.Ensure(context.Background(), "CLAUDE", false)
	if !errors.Is(err, ErrIntegrity) {
		t.Fatalf("expected an integrity failure: %v", err)
	}
	if _, ok := m.Installed("CLAUDE"); ok || len(leftovers(t, m, "CLAUDE")) != 0 {
		t.Fatal("a corrupt download must leave nothing installed or staged")
	}
	if state := m.State("CLAUDE"); state.Phase != PhaseFailed || state.Kind != KindIntegrity || !state.Retryable || state.Advice == "" {
		t.Fatalf("state = %+v", state)
	}
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if state := m.State("CLAUDE"); state.Phase != PhaseInstalled {
		t.Fatalf("state after retry = %+v", state)
	}
}

func TestInterruptedDownloadIsDiscardedAndRetried(t *testing.T) {
	f := newFixture(t)
	f.handler = func(w http.ResponseWriter, _ *http.Request, body []byte) bool {
		if f.hits.Load() != 1 {
			return false
		}
		w.Header().Set("Content-Length", "99999999")
		_, _ = w.Write(body[:len(body)/2])
		w.(http.Flusher).Flush()
		hijacked, _, _ := w.(http.Hijacker).Hijack()
		_ = hijacked.Close()
		return true
	}
	m := f.manager(t, "")
	_, err := m.Ensure(context.Background(), "CLAUDE", false)
	if !errors.Is(err, ErrDownload) {
		t.Fatalf("expected a download failure: %v", err)
	}
	if len(leftovers(t, m, "CLAUDE")) != 0 {
		t.Fatal("a partial download was left behind")
	}
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); err != nil {
		t.Fatalf("retry: %v", err)
	}
}

func TestOfflineIsReportedAsOfflineAndRetryable(t *testing.T) {
	f := newFixture(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	adapter := f.manifest.Adapters["CLAUDE"]
	art := adapter.Adapter.Artifacts[PlatformKey()]
	art.URL = "http://" + addr + "/claude.zip"
	adapter.Adapter.Artifacts[PlatformKey()] = art
	m := f.manager(t, "")
	_, err = m.Ensure(context.Background(), "CLAUDE", false)
	e, ok := As(err)
	if !errors.Is(err, ErrOffline) || !ok || !e.Retryable() || !strings.Contains(e.Advice(), "connection") {
		t.Fatalf("offline = %v", err)
	}
}

func TestIncompatibleCLIVersionsAreRefused(t *testing.T) {
	m := newFixture(t).manager(t, "")
	for version, ok := range map[string]bool{"2.1.332 (Claude Code)": true, "2.1.328": true, "2.1.327": false, "1.9.0": false, "": false, "unknown": false} {
		err := m.CheckCLI("CLAUDE", version)
		if (err == nil) != ok || (err != nil && !errors.Is(err, ErrIncompatible)) {
			t.Errorf("CheckCLI(%q) = %v, want ok=%v", version, err, ok)
		}
	}
	if err := m.CheckCLI("CODEX", "codex-cli 0.174.0"); err != nil {
		t.Fatal(err)
	}
	if err := m.CheckCLI("CODEX", "codex-cli 0.171.9"); !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
}

func TestConcurrentInitializationInstallsOnce(t *testing.T) {
	f := newFixture(t)
	root := t.TempDir()
	first, second := f.manager(t, root), f.manager(t, root) // two instances of the application
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 8; i++ {
		for _, m := range []*Manager{first, second} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, err := m.Ensure(context.Background(), "CLAUDE", false)
				errs <- err
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if hits := f.hits.Load(); hits != 1 {
		t.Fatalf("the artifact was downloaded %d times", hits)
	}
}

func TestStateReportsInstallProgress(t *testing.T) {
	f := newFixture(t)
	half, release := make(chan struct{}), make(chan struct{})
	f.handler = func(w http.ResponseWriter, _ *http.Request, body []byte) bool {
		w.Header().Set("Content-Length", "")
		_, _ = w.Write(body[:len(body)/2])
		w.(http.Flusher).Flush()
		close(half)
		<-release
		_, _ = w.Write(body[len(body)/2:])
		return true
	}
	m := f.manager(t, "")
	if got := m.Start("CLAUDE", false); got.Phase != PhaseInstalling {
		t.Fatalf("start = %+v", got)
	}
	<-half
	var seen State
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if seen = m.State("CLAUDE"); seen.Done > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if seen.Phase != PhaseInstalling || seen.Done <= 0 || seen.Total != int64(len(f.claude)) {
		t.Fatalf("progress = %+v", seen)
	}
	close(release)
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); err != nil {
		t.Fatal(err)
	}
}

func TestInterruptedInstallationIsRecoveredAndDamageIsRepaired(t *testing.T) {
	f := newFixture(t)
	m := f.manager(t, "")
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); err != nil {
		t.Fatal(err)
	}
	dir := m.componentDir("CLAUDE", f.manifest.Adapters["CLAUDE"].Adapter)
	if err := os.Remove(filepath.Join(dir, "claude-agent-acp")); err != nil { // damaged install
		t.Fatal(err)
	}
	for _, leftover := range []string{".staging-dead", ".trash-dead"} { // a crashed installer
		if err := os.MkdirAll(filepath.Join(m.harnessDir("CLAUDE"), leftover, "x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok := m.Installed("CLAUDE"); ok {
		t.Fatal("a damaged installation must not count as installed")
	}
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); err != nil {
		t.Fatalf("repair: %v", err)
	}
	if left := leftovers(t, m, "CLAUDE"); len(left) != 0 {
		t.Fatalf("recovery left %v", left)
	}
}

func TestPublishRollsBackWhenTheMoveFails(t *testing.T) {
	f := newFixture(t)
	m := f.manager(t, "")
	c := f.manifest.Adapters["CLAUDE"].Adapter
	final := m.componentDir("CLAUDE", c)
	if err := os.MkdirAll(final, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(final, "keep"), []byte("previous"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := m.publish("CLAUDE", c, filepath.Join(t.TempDir(), "missing"))
	if !errors.Is(err, ErrStorage) {
		t.Fatalf("publish = %v", err)
	}
	if raw, err := os.ReadFile(filepath.Join(final, "keep")); err != nil || string(raw) != "previous" {
		t.Fatalf("the previous installation was not restored: %q, %v", raw, err)
	}
	if left := leftovers(t, m, "CLAUDE"); len(left) != 0 {
		t.Fatalf("rollback left %v", left)
	}
}

func TestPendingLicenceNeedsExplicitConsent(t *testing.T) {
	f := newFixture(t)
	adapter := f.manifest.Adapters["CLAUDE"]
	adapter.Adapter.License, adapter.Adapter.LicenseNote = LicensePending, "legal review open"
	f.manifest.Adapters["CLAUDE"] = adapter
	m := f.manager(t, "")
	_, err := m.Ensure(context.Background(), "CLAUDE", false)
	if !errors.Is(err, ErrConsentRequired) || f.hits.Load() != 0 {
		t.Fatalf("an unreviewed licence must not download on its own: %v, %d requests", err, f.hits.Load())
	}
	if state := m.State("CLAUDE"); state.Phase != PhaseFailed || state.Kind != KindConsentRequired || state.License != LicensePending {
		t.Fatalf("state = %+v", state)
	}
	if _, err := m.Ensure(context.Background(), "CLAUDE", true); err != nil {
		t.Fatalf("with consent: %v", err)
	}
}

func TestArchiveEntriesCannotEscapeTheInstallDirectory(t *testing.T) {
	f := newFixture(t)
	f.claude = zipOf(t, map[string]string{"claude-agent-acp": "ok", "../evil": "x"})
	adapter := f.manifest.Adapters["CLAUDE"]
	art := adapter.Adapter.Artifacts[PlatformKey()]
	art.Digest, art.Size = sha256Of(f.claude), int64(len(f.claude))
	adapter.Adapter.Artifacts[PlatformKey()] = art
	adapter.Adapter.Only = nil
	f.manifest.Adapters["CLAUDE"] = adapter
	f.server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(f.claude) })
	root := t.TempDir()
	m := f.manager(t, filepath.Join(root, "adapters"))
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); !errors.Is(err, ErrExtract) {
		t.Fatalf("expected an extraction failure: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "evil")); !os.IsNotExist(err) {
		t.Fatal("an archive entry escaped the install directory")
	}
}

func TestUnsupportedPlatformAndHarness(t *testing.T) {
	f := newFixture(t)
	m, err := New(Options{Root: t.TempDir(), Manifest: f.manifest, Platform: "plan9-mips"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if _, err := m.Ensure(context.Background(), "CLAUDE", false); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("platform: %v", err)
	}
	if _, err := m.Ensure(context.Background(), "Gemini", false); !errors.Is(err, ErrUnsupportedPlatform) {
		t.Fatalf("harness: %v", err)
	}
	if _, err := New(Options{Root: "relative", Manifest: f.manifest}); err == nil {
		t.Fatal("a relative root must be refused")
	}
}

func TestPinnedManifestIsComplete(t *testing.T) {
	for harness, adapter := range Pinned().Adapters {
		for _, c := range adapter.components() {
			if c.Version == "" || c.Entry == "" || len(c.Artifacts) == 0 || c.License == "" {
				t.Errorf("%s %s is incomplete", harness, c.Name)
			}
			for platform, art := range c.Artifacts {
				if _, _, err := art.Digest.hasher(); err != nil || !strings.HasPrefix(art.URL, "https://") || art.Format == "" {
					t.Errorf("%s %s %s: bad pin %+v (%v)", harness, c.Name, platform, art, err)
				}
			}
			if _, err := c.artifact(PlatformKey()); err != nil && (PlatformKey() == "darwin-arm64" || PlatformKey() == "darwin-amd64") {
				t.Errorf("no artifact for the development platform: %v", err)
			}
		}
	}
}

func TestArchiveLinksAreRejected(t *testing.T) {
	dir := t.TempDir()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "evil", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd", Mode: 0o777}); err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(tw.Close(), gz.Close()); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(dir, "a.tgz")
	if err := os.WriteFile(archive, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	if err := os.Mkdir(out, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := extract(archive, FormatTarGz, out, extractOptions{}); err == nil {
		t.Fatal("a symlink entry must be rejected")
	}
	if _, err := os.Lstat(filepath.Join(out, "evil")); err == nil {
		t.Fatal("a link was created")
	}
}

func TestReplacedEntryIsNotVerifiedAndChangesIdentity(t *testing.T) {
	f := newFixture(t)
	m := f.manager(t, "")
	inst, err := m.Ensure(context.Background(), "CLAUDE", false)
	if err != nil {
		t.Fatal(err)
	}
	before := inst.Identity
	if before == "" {
		t.Fatal("identity is empty")
	}
	if err := os.Chtimes(inst.Executable, time.Now().Add(time.Hour), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	again, ok := m.Installed("CLAUDE")
	if !ok || again.Identity == before {
		t.Fatalf("identity did not change: ok=%v %q", ok, again.Identity)
	}
	if err := os.Remove(inst.Executable); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/bin/sh", inst.Executable); err != nil {
		t.Fatal(err)
	}
	if _, ok := m.Installed("CLAUDE"); ok {
		t.Fatal("a symlink in place of the adapter must not count as installed")
	}
}

func TestTwoInstancesShareOneInstallation(t *testing.T) {
	f := newFixture(t)
	root := t.TempDir()
	a, b := f.manager(t, root), f.manager(t, root)
	var wg sync.WaitGroup
	for _, m := range []*Manager{a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := m.Ensure(context.Background(), "CLAUDE", false); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if hits := f.hits.Load(); hits != 1 {
		t.Fatalf("downloads = %d, want 1 across instances", hits)
	}
}

func TestConsentDoesNotChangeTheLicenceStatus(t *testing.T) {
	f := newFixture(t)
	a := f.manifest.Adapters["CLAUDE"]
	a.Adapter.License, a.Adapter.LicenseNote = LicensePending, "open"
	f.manifest.Adapters["CLAUDE"] = a
	m := f.manager(t, "")
	if _, err := m.Ensure(context.Background(), "CLAUDE", true); err != nil {
		t.Fatal(err)
	}
	if s := m.State("CLAUDE"); s.License != LicensePending {
		t.Fatalf("consent must not approve the licence: %v", s.License)
	}
}

// GO-06: Close returns only after the installation it started has ended, so the
// application never exits while an adapter is still being written.
func TestCloseStopsAndJoinsARunningInstallation(t *testing.T) {
	f := newFixture(t)
	requested := make(chan struct{})
	f.handler = func(_ http.ResponseWriter, r *http.Request, _ []byte) bool {
		close(requested)
		<-r.Context().Done()
		return true
	}
	m := f.manager(t, "")
	if got := m.Start("CLAUDE", false); got.Phase != PhaseInstalling {
		t.Fatalf("start = %+v", got)
	}
	<-requested
	m.mu.Lock()
	running := m.flights["CLAUDE"]
	m.mu.Unlock()
	m.Close()
	select {
	case <-running.done:
	default:
		t.Fatal("Close returned while the installation was still running")
	}
	if found := leftovers(t, m, "CLAUDE"); len(found) != 0 {
		t.Fatalf("an interrupted installation left %v behind", found)
	}
	if got := m.Start("CODEX", false); got.Phase == PhaseInstalling {
		t.Fatalf("a closed manager started an installation: %+v", got)
	}
}
