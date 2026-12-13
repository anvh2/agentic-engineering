package acpadapter

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/sys/unix"
)

// Phase is where an adapter's installation stands.
type Phase string

const (
	PhaseNotInstalled Phase = "not_installed"
	PhaseInstalling   Phase = "installing"
	PhaseInstalled    Phase = "installed"
	PhaseFailed       Phase = "failed"
)

// State is what the UI shows about one adapter's installation. Protocol
// readiness is a separate fact, established by a handshake of the installed
// adapter.
type State struct {
	Harness     string
	Phase       Phase
	Component   string // the piece being installed or that failed
	Version     string
	Done, Total int64 // bytes of the current download
	Kind        Kind
	Error       string
	Advice      string
	Retryable   bool
	License     LicenseStatus
	LicenseNote string
}

// Installed is a verified installation, ready to be launched.
type Installed struct {
	Harness        string
	Executable     string // absolute
	Args           []string
	AdapterVersion string
	RuntimeVersion string
	// Identity changes when an installed executable is replaced or modified
	// (size and modification time of the adapter entry and the runtime), so a
	// cached handshake is not trusted for a different file.
	Identity string
	Notices  []string // absolute paths of licence files kept with the artifacts
}

// Launch is a complete adapter command.
type Launch struct {
	Executable string
	Args       []string
	Env        map[string]string
}

// Options configures a Manager.
type Options struct {
	Root     string // application-owned directory, absolute
	Manifest Manifest
	Platform string       // default: PlatformKey()
	Client   *http.Client // default: a client without an overall timeout
}

// Manager installs and resolves pinned adapters. It is safe for concurrent
// use: concurrent requests for one adapter share a single installation, and a
// file lock keeps other application instances out of it.
type Manager struct {
	root     string
	manifest Manifest
	platform string
	client   *http.Client

	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	flights map[string]*flight
	failed  map[string]State
	closed  bool
	running sync.WaitGroup // installations in progress
}

type flight struct {
	done  chan struct{}
	err   error
	state atomic.Pointer[State]
}

// New creates a Manager. Nothing is downloaded until an adapter is requested.
func New(o Options) (*Manager, error) {
	if !filepath.IsAbs(o.Root) {
		return nil, errors.New("adapter root must be an absolute path")
	}
	if o.Platform == "" {
		o.Platform = PlatformKey()
	}
	if o.Client == nil {
		o.Client = &http.Client{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		root:     o.Root,
		manifest: o.Manifest,
		platform: o.Platform,
		client:   o.Client,
		ctx:      ctx,
		cancel:   cancel,
		flights:  map[string]*flight{},
		failed:   map[string]State{},
	}, nil
}

// Close cancels running installations and waits for them to end. No
// installation starts afterwards.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.cancel()
	m.running.Wait()
}

func (m *Manager) adapter(harness string) (Adapter, error) {
	a, ok := m.manifest.Adapters[harness]
	if !ok {
		return Adapter{}, newError(harness, "", KindUnsupportedPlatform, fmt.Errorf("no ACP adapter is pinned for %s", harness))
	}
	return a, nil
}

func (a Adapter) components() []Component {
	list := []Component{a.Adapter}
	if a.Runtime != nil {
		list = append(list, *a.Runtime)
	}
	return list
}

func (m *Manager) harnessDir(harness string) string {
	return filepath.Join(m.root, strings.ToLower(harness))
}

func (m *Manager) componentDir(harness string, c Component) string {
	return filepath.Join(m.harnessDir(harness), c.Name+"-"+c.Version)
}

// Installed returns the verified installation without installing anything.
func (m *Manager) Installed(harness string) (Installed, bool) {
	a, err := m.adapter(harness)
	if err != nil {
		return Installed{}, false
	}
	inst := Installed{Harness: harness, AdapterVersion: a.Adapter.Version}
	for _, c := range a.components() {
		art, err := c.artifact(m.platform)
		if err != nil || !m.verified(harness, c, art) {
			return Installed{}, false
		}
		dir := m.componentDir(harness, c)
		for _, notice := range c.Notices {
			inst.Notices = append(inst.Notices, filepath.Join(dir, filepath.FromSlash(notice)))
		}
	}
	entry := filepath.Join(m.componentDir(harness, a.Adapter), filepath.FromSlash(a.Adapter.Entry))
	if a.Runtime == nil {
		inst.Executable = entry
	} else {
		inst.Executable = filepath.Join(m.componentDir(harness, *a.Runtime), filepath.FromSlash(a.Runtime.Entry))
		inst.Args = []string{entry}
		inst.RuntimeVersion = a.Runtime.Version
	}
	inst.Identity = fileIdentity(inst.Executable)
	if len(inst.Args) > 0 {
		inst.Identity += "|" + fileIdentity(inst.Args[0])
	}
	return inst, true
}

func fileIdentity(path string) string {
	info, err := os.Lstat(path)
	if err != nil {
		return "missing"
	}
	return fmt.Sprintf("%d:%d", info.Size(), info.ModTime().UnixNano())
}

type marker struct {
	Digest    Digest `json:"digest"`
	Version   string `json:"version"`
	EntrySize int64  `json:"entrySize"`
}

const markerName = ".verified.json"

// verified reports whether the component's directory holds the pinned
// artifact's complete, executable entry. A missing or damaged entry means the
// component is installed again.
func (m *Manager) verified(harness string, c Component, art Artifact) bool {
	dir := m.componentDir(harness, c)
	raw, err := os.ReadFile(filepath.Join(dir, markerName))
	if err != nil {
		return false
	}
	var got marker
	if json.Unmarshal(raw, &got) != nil || got.Digest != art.Digest || got.Version != c.Version {
		return false
	}
	info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(c.Entry))) // a symlink is not the installed file
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o100 == 0 || info.Size() != got.EntrySize {
		return false
	}
	for _, notice := range c.Notices {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(notice))); err != nil {
			return false
		}
	}
	return true
}

// State reports the installation for the UI. It never starts one.
func (m *Manager) State(harness string) State {
	a, err := m.adapter(harness)
	if err != nil {
		e, _ := As(err)
		return State{
			Harness: harness,
			Phase:   PhaseFailed,
			Kind:    e.Kind,
			Error:   e.Error(),
			Advice:  e.Advice(),
		}
	}
	base := State{
		Harness:     harness,
		Version:     a.Adapter.Version,
		Component:   a.Adapter.Name,
		License:     a.Adapter.License,
		LicenseNote: a.Adapter.LicenseNote,
	}
	m.mu.Lock()
	f := m.flights[harness]
	failed, hasFailed := m.failed[harness]
	m.mu.Unlock()
	if f != nil {
		if s := f.state.Load(); s != nil {
			return *s
		}
		base.Phase = PhaseInstalling
		return base
	}
	if _, ok := m.Installed(harness); ok {
		base.Phase = PhaseInstalled
		return base
	}
	if hasFailed {
		return failed
	}
	base.Phase = PhaseNotInstalled
	return base
}

// Start begins installing the adapter in the background, unless it is already
// installed or being installed. consent confirms components whose licence
// review is still open. A failed installation is retried by calling Start again.
func (m *Manager) Start(harness string, consent bool) State {
	a, err := m.adapter(harness)
	if err != nil {
		return m.State(harness)
	}
	if _, ok := m.Installed(harness); ok {
		return m.State(harness)
	}
	m.mu.Lock()
	if m.closed || m.flights[harness] != nil {
		m.mu.Unlock()
		return m.State(harness)
	}
	delete(m.failed, harness)
	if blocked := m.consentBlock(a, consent); blocked != nil {
		m.failed[harness] = failureState(a, blocked)
		m.mu.Unlock()
		return m.State(harness)
	}
	f := &flight{done: make(chan struct{})}
	installing := &State{
		Harness:     harness,
		Phase:       PhaseInstalling,
		Component:   a.Adapter.Name,
		Version:     a.Adapter.Version,
		License:     a.Adapter.License,
		LicenseNote: a.Adapter.LicenseNote,
	}
	f.state.Store(installing)
	m.flights[harness] = f
	m.running.Add(1) // under mu, so Close cannot be waiting already
	m.mu.Unlock()
	go m.run(harness, a, f)
	return m.State(harness)
}

func (m *Manager) consentBlock(a Adapter, consent bool) *Error {
	if consent {
		return nil
	}
	for _, c := range a.components() {
		if c.License == LicensePending {
			return newError(a.Harness, c.Name, KindConsentRequired, fmt.Errorf("the licence review of %s %s is still open", c.Name, c.Version))
		}
	}
	return nil
}

func failureState(a Adapter, e *Error) State {
	return State{
		Harness:     a.Harness,
		Phase:       PhaseFailed,
		Component:   e.Component,
		Version:     a.Adapter.Version,
		Kind:        e.Kind,
		Error:       e.Error(),
		Advice:      e.Advice(),
		Retryable:   e.Retryable(),
		License:     a.Adapter.License,
		LicenseNote: a.Adapter.LicenseNote,
	}
}

func (m *Manager) run(harness string, a Adapter, f *flight) {
	defer m.running.Done()
	err := m.install(m.ctx, harness, a, f)
	m.mu.Lock()
	delete(m.flights, harness)
	if err != nil {
		m.failed[harness] = failureState(a, classify(harness, err))
	}
	f.err = err
	m.mu.Unlock()
	close(f.done)
}

// classify gives an installation error its kind; an unclassified one is a
// storage failure.
func classify(harness string, err error) *Error {
	if e, ok := As(err); ok {
		return e
	}
	return newError(harness, "", KindStorage, err)
}

// Ensure installs the adapter if needed and waits for the result.
func (m *Manager) Ensure(ctx context.Context, harness string, consent bool) (Installed, error) {
	if inst, ok := m.Installed(harness); ok {
		return inst, nil
	}
	state := m.Start(harness, consent)
	if state.Phase == PhaseFailed {
		return Installed{}, stateError(state)
	}
	m.mu.Lock()
	f := m.flights[harness]
	m.mu.Unlock()
	if f != nil {
		select {
		case <-f.done:
			if f.err != nil {
				return Installed{}, f.err
			}
		case <-ctx.Done():
			return Installed{}, ctx.Err()
		}
	}
	inst, ok := m.Installed(harness)
	if !ok {
		return Installed{}, newError(harness, "", KindNotInstalled, errors.New("installation finished but is not verified"))
	}
	return inst, nil
}

func stateError(s State) error {
	return &Error{
		Harness:   s.Harness,
		Component: s.Component,
		Kind:      s.Kind,
		Err:       errors.New(strings.TrimPrefix(s.Error, s.Harness+" ACP adapter: ")),
	}
}

func (m *Manager) install(ctx context.Context, harness string, a Adapter, f *flight) (err error) {
	if err := os.MkdirAll(m.harnessDir(harness), 0o700); err != nil {
		return newError(harness, "", KindStorage, err)
	}
	unlock, err := lockInstall(ctx, filepath.Join(m.harnessDir(harness), ".install.lock"))
	if err != nil {
		return newError(harness, "", KindStorage, err)
	}
	defer func() { err = errors.Join(err, unlock()) }()
	m.recover(harness)
	for _, c := range a.components() {
		art, aerr := c.artifact(m.platform)
		if aerr != nil {
			return newError(harness, c.Name, KindUnsupportedPlatform, aerr)
		}
		if m.verified(harness, c, art) {
			continue // another instance finished it while this one waited for the lock
		}
		if err := m.installComponent(ctx, harness, a, c, art, f); err != nil {
			return err
		}
	}
	return nil
}

// recover removes what an interrupted installation left behind. It runs under
// the installation lock, so nothing it removes is in use.
func (m *Manager) recover(harness string) {
	entries, err := os.ReadDir(m.harnessDir(harness))
	if err != nil {
		return
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".staging-") || strings.HasPrefix(e.Name(), ".trash-") {
			_ = os.RemoveAll(filepath.Join(m.harnessDir(harness), e.Name()))
		}
	}
}

func lockInstall(ctx context.Context, path string) (func() error, error) {
	fd, err := unix.Open(path, unix.O_CREAT|unix.O_RDWR|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open installation lock: %w", err)
	}
	for {
		err := unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB)
		if err == nil {
			return func() error { return unix.Close(fd) }, nil
		}
		if !errors.Is(err, unix.EWOULDBLOCK) {
			return nil, errors.Join(fmt.Errorf("lock installation: %w", err), unix.Close(fd))
		}
		select {
		case <-ctx.Done():
			return nil, errors.Join(ctx.Err(), unix.Close(fd))
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func randomName() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 36)
	}
	return hex.EncodeToString(b[:])
}

func (m *Manager) installComponent(ctx context.Context, harness string, a Adapter, c Component, art Artifact, f *flight) (err error) {
	staging := filepath.Join(m.harnessDir(harness), ".staging-"+randomName())
	if err := os.Mkdir(staging, 0o700); err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(staging)) }()

	progress := func(done, total int64) {
		progress := &State{
			Harness:     harness,
			Phase:       PhaseInstalling,
			Component:   c.Name,
			Version:     c.Version,
			Done:        done,
			Total:       total,
			License:     a.Adapter.License,
			LicenseNote: a.Adapter.LicenseNote,
		}
		f.state.Store(progress)
	}
	progress(0, art.Size)
	archive := filepath.Join(staging, "artifact")
	if err := m.download(ctx, harness, c, art, archive, progress); err != nil {
		return err
	}
	content := filepath.Join(staging, "content")
	if err := os.Mkdir(content, 0o700); err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	if err := extract(archive, art.Format, content, extractOptions{strip: c.Strip, only: c.Only}); err != nil {
		return newError(harness, c.Name, KindExtract, err)
	}
	entry := filepath.Join(content, filepath.FromSlash(c.Entry))
	info, err := os.Stat(entry)
	if err != nil || !info.Mode().IsRegular() {
		return newError(harness, c.Name, KindExtract, fmt.Errorf("the archive has no %s", c.Entry))
	}
	if err := os.Chmod(entry, 0o700); err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	for _, notice := range c.Notices {
		if _, err := os.Stat(filepath.Join(content, filepath.FromSlash(notice))); err != nil {
			return newError(harness, c.Name, KindExtract, fmt.Errorf("the archive has no licence file %s", notice))
		}
	}
	raw, err := json.Marshal(marker{Digest: art.Digest, Version: c.Version, EntrySize: info.Size()})
	if err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	if err := os.WriteFile(filepath.Join(content, markerName), raw, 0o600); err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	return m.publish(harness, c, content)
}

// publish moves the verified content into place atomically. Whatever was
// there is moved aside first and restored if the move fails, so an installed
// adapter is never left half replaced.
func (m *Manager) publish(harness string, c Component, content string) error {
	final := m.componentDir(harness, c)
	trash := filepath.Join(m.harnessDir(harness), ".trash-"+randomName())
	moved := false
	if _, err := os.Lstat(final); err == nil {
		if err := os.Rename(final, trash); err != nil {
			return newError(harness, c.Name, KindStorage, err)
		}
		moved = true
	}
	err := os.Rename(content, final)
	if err != nil && moved {
		err = errors.Join(err, os.Rename(trash, final)) // put the previous install back
	}
	if err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	if moved {
		_ = os.RemoveAll(trash)
	}
	m.prune(harness, c)
	return nil
}

// prune removes other versions of the component, keeping the newest one as a
// fallback.
func (m *Manager) prune(harness string, c Component) {
	entries, err := os.ReadDir(m.harnessDir(harness))
	if err != nil {
		return
	}
	var others []os.DirEntry
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(e.Name(), c.Name+"-") && e.Name() != c.Name+"-"+c.Version {
			others = append(others, e)
		}
	}
	var newest string
	var newestTime time.Time
	for _, e := range others {
		if info, err := e.Info(); err == nil && info.ModTime().After(newestTime) {
			newest, newestTime = e.Name(), info.ModTime()
		}
	}
	for _, e := range others {
		if e.Name() != newest {
			_ = os.RemoveAll(filepath.Join(m.harnessDir(harness), e.Name()))
		}
	}
}

const maxDownloadBytes = 1 << 30

func (m *Manager) download(ctx context.Context, harness string, c Component, art Artifact, dst string, progress func(done, total int64)) error {
	hash, want, err := art.Digest.hasher()
	if err != nil {
		return newError(harness, c.Name, KindIntegrity, err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, art.URL, nil)
	if err != nil {
		return newError(harness, c.Name, KindDownload, err)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return newError(harness, c.Name, networkKind(err), err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return newError(harness, c.Name, KindDownload, fmt.Errorf("download answered HTTP %d", resp.StatusCode))
	}
	total := art.Size
	if total == 0 {
		total = max(resp.ContentLength, 0)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return newError(harness, c.Name, KindStorage, err)
	}
	limit := int64(maxDownloadBytes)
	if art.Size > 0 {
		limit = art.Size
	}
	reader := &countingReader{
		r:      io.TeeReader(io.LimitReader(resp.Body, limit+1), hash),
		total:  total,
		report: progress,
	}
	n, copyErr := io.Copy(out, reader)
	err = errors.Join(copyErr, out.Close())
	if err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return newError(harness, c.Name, networkKind(err), err)
	}
	if art.Size > 0 && n != art.Size {
		return newError(harness, c.Name, KindDownload, fmt.Errorf("download is %d bytes, expected %d", n, art.Size))
	}
	if n > limit {
		return newError(harness, c.Name, KindDownload, errors.New("download is larger than allowed"))
	}
	if !equalSum(hash.Sum(nil), want) {
		return newError(harness, c.Name, KindIntegrity, errors.New("download does not match its pinned checksum"))
	}
	return nil
}

type countingReader struct {
	r      io.Reader
	done   int64
	total  int64
	report func(done, total int64)
	last   time.Time
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.done += int64(n)
	if now := time.Now(); now.Sub(c.last) > 100*time.Millisecond || err != nil {
		c.last = now
		c.report(c.done, c.total)
	}
	return n, err
}

// networkKind separates an unreachable server from a transfer that broke.
func networkKind(err error) Kind {
	var dns *net.DNSError
	var op *net.OpError
	if errors.As(err, &dns) || (errors.As(err, &op) && op.Op == "dial") {
		return KindOffline
	}
	return KindDownload
}

var versionPattern = regexp.MustCompile(`\d+\.\d+\.\d+`)

// CheckCLI reports whether the native CLI version is one the adapter supports.
func (m *Manager) CheckCLI(harness, cliVersion string) error {
	a, err := m.adapter(harness)
	if err != nil {
		return err
	}
	got := versionPattern.FindString(cliVersion)
	if got == "" {
		return newError(harness, "", KindIncompatible, fmt.Errorf("the %s version %q could not be read; %s or newer is required", harness, cliVersion, a.MinCLI))
	}
	if compareVersions(got, a.MinCLI) < 0 {
		return newError(harness, "", KindIncompatible, fmt.Errorf("%s %s is older than the %s this adapter needs", harness, got, a.MinCLI))
	}
	return nil
}

func compareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < 3; i++ {
		x, _ := strconv.Atoi(pa[i])
		y, _ := strconv.Atoi(pb[i])
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// Launch builds the absolute command that runs the installed adapter against
// the user's own native CLI.
func (m *Manager) Launch(inst Installed, cliPath string) (Launch, error) {
	a, err := m.adapter(inst.Harness)
	if err != nil {
		return Launch{}, err
	}
	if !filepath.IsAbs(cliPath) || !filepath.IsAbs(inst.Executable) {
		return Launch{}, newError(inst.Harness, "", KindStart, errors.New("adapter and CLI paths must be absolute"))
	}
	return Launch{Executable: inst.Executable, Args: inst.Args, Env: map[string]string{a.CLIEnv: cliPath}}, nil
}
