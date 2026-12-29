package runtime

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
)

const (
	turnDeadline   = 4 * time.Hour
	finishDeadline = 10 * time.Second
	// finishWindow bounds how long a turn's terminal state is retried when the
	// database is busy, so a lock held past busy_timeout does not leave the
	// turn RUNNING under a finished execution until the next restart.
	finishWindow = 2 * time.Minute
)

type Participants interface {
	Participant(ctx context.Context, id int64) (models.ExecutionParticipant, error)
}

type Adapter interface {
	Kind() agent.Kind
	Run(context.Context, agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error)
}

type TelemetryTargets struct {
	Claude *agent.ClaudeTelemetry
}

type Config struct {
	Telemetry           func() TelemetryTargets
	OnTelemetryDegraded func(kind agent.Kind, reason string)
	Service             Service
	Participants        Participants
	MCPURL              string
	EvidenceDir         string
	// CLIDir is the directory of the antra command, or empty.
	CLIDir          string
	Lease           *os.File
	NativeTurnLimit int
	Adapters        []Adapter
	Log             logr.Logger
}

type Runner struct {
	service         Service
	participants    Participants
	mcpURL          string
	evidenceDir     string
	cliDir          string
	lease           *os.File
	nativeTurnLimit int
	launched        map[agent.Kind]int
	agents          map[agent.Kind]Adapter
	log             logr.Logger

	mu      sync.Mutex
	active  map[int64]context.CancelFunc
	closing bool
	// draining only stops the terminal-state retry early; new turns are
	// still refused by closing alone.
	draining bool
	observe  func(executionID int64)
	wg       sync.WaitGroup

	telemetry           func() TelemetryTargets
	onTelemetryDegraded func(agent.Kind, string)
}

func Start(ctx context.Context, cfg Config) (*Runner, error) {
	if !filepath.IsAbs(cfg.EvidenceDir) || cfg.Service == nil || cfg.MCPURL == "" {
		return nil, errors.New("collaboration service, MCP address and absolute evidence directory are required")
	}
	if err := os.MkdirAll(cfg.EvidenceDir, 0700); err != nil {
		return nil, fmt.Errorf("create evidence directory: %w", err)
	}
	adapters := make(map[agent.Kind]Adapter, len(cfg.Adapters))
	for _, adapter := range cfg.Adapters {
		adapters[adapter.Kind()] = adapter
	}
	r := &Runner{
		telemetry:           cfg.Telemetry,
		onTelemetryDegraded: cfg.OnTelemetryDegraded,
		service:             cfg.Service,
		participants:        cfg.Participants,
		mcpURL:              cfg.MCPURL,
		evidenceDir:         cfg.EvidenceDir,
		cliDir:              cfg.CLIDir,
		lease:               cfg.Lease,
		nativeTurnLimit:     cfg.NativeTurnLimit,
		launched:            make(map[agent.Kind]int),
		log:                 cfg.Log,
		active:              make(map[int64]context.CancelFunc),
		agents:              adapters,
	}
	return r, nil
}

func (r *Runner) OnMessage(observe func(executionID int64)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observe = observe
}

func (r *Runner) NotifyMessage(executionID int64) {
	r.mu.Lock()
	observe := r.observe
	r.mu.Unlock()
	if observe != nil {
		observe(executionID)
	}
}

// Drain marks the runner as closing without waiting for its turns. The app
// calls it before it stops the executions, so a turn's terminal-state retry
// gives up early instead of holding the shutdown while the database is busy.
func (r *Runner) Drain() {
	r.mu.Lock()
	r.draining = true
	r.mu.Unlock()
}

func (r *Runner) Close() {
	r.mu.Lock()
	r.closing = true
	for _, cancel := range r.active {
		cancel()
	}
	r.mu.Unlock()
	r.wg.Wait()
}

func (r *Runner) RunTurn(ctx context.Context, req exemodels.TurnRequest) (exemodels.TurnReport, error) {
	participantID, binary := req.ParticipantID, req.Binary
	ctx, cancel := context.WithTimeout(ctx, turnDeadline)
	r.mu.Lock()
	if r.closing || r.active[participantID] != nil {
		r.mu.Unlock()
		cancel()
		return exemodels.TurnReport{}, errors.New("collaboration runtime closed or participant busy")
	}
	r.active[participantID] = cancel
	r.wg.Add(1)
	r.mu.Unlock()
	defer func() {
		cancel()
		r.mu.Lock()
		delete(r.active, participantID)
		r.mu.Unlock()
		r.wg.Done()
	}()

	p, err := r.participants.Participant(ctx, participantID)
	if err != nil {
		return exemodels.TurnReport{}, err
	}
	kind := agent.Kind(p.Harness)
	if kind != binary.Kind || !filepath.IsAbs(binary.Path) {
		return exemodels.TurnReport{}, errors.New("authenticated provider executable does not match participant")
	}
	adapter := r.agents[kind]
	if adapter == nil {
		return exemodels.TurnReport{}, errors.New("unsupported agent provider")
	}

	lease, err := r.service.BeginTurn(ctx, exemodels.BeginTurnInput{
		ParticipantID:     participantID,
		AttemptID:         req.AttemptID,
		Trigger:           req.Trigger,
		Prompt:            req.Prompt,
		Binary:            binary,
		LaunchFingerprint: req.Launch.Fingerprint(),
		Model:             req.Model,
		Effort:            req.Effort,
		AssignedGroups:    req.AssignedGroups,
	})
	if err != nil {
		return exemodels.TurnReport{}, err
	}
	report := exemodels.TurnReport{
		TurnID:      lease.TurnID,
		SessionID:   lease.SessionID,
		Participant: lease.Username,
		Harness:     p.Harness,
		Status:      models.TurnStatusFailed,
	}
	if req.OnStart != nil {
		err = req.OnStart(lease.TurnID, lease.SessionID)
	}
	files := req.LeaseFiles
	if r.lease != nil {
		files = append([]*os.File{r.lease}, files...)
	}
	model := nativeModel(cmp.Or(req.Model, p.Metadata.Model))
	spec := agent.TurnSpec{
		LeaseFiles:          files,
		Binary:              binary,
		Workdir:             lease.Workdir,
		Prompt:              req.Prompt,
		Instructions:        lease.Instructions,
		SessionInstructions: lease.SessionInstructions,
		Model:               model,
		Effort:              req.Effort,
		MCPURL:              r.mcpURL,
		Token:               lease.Token,
		Access:              req.Access,
		AddDirs:             req.AddDirs,
		Worktrees:           req.Worktrees,
		CLIDirectory:        r.cliDir,
		Traceparent:         req.Traceparent,
		MaxBudgetUSD:        req.MaxBudgetUSD,
		Launch:              req.Launch,
		SessionID:           strconv.FormatInt(lease.SessionID, 10),
	}
	if r.telemetry != nil {
		if kind == agent.Claude {
			spec.Telemetry = r.telemetry().Claude
		}
	}
	if lease.NewSession && kind == agent.Claude {
		spec.NewSessionID = lease.NativeSessionID
	} else {
		spec.NativeSessionID = lease.NativeSessionID
	}
	if req.OnSession != nil && lease.NativeSessionID != "" {
		req.OnSession(lease.NativeSessionID)
	}
	if err == nil && req.OnEvent != nil {
		payload, marshalErr := json.Marshal(struct {
			Resumed  bool `json:"resumed"`
			Injected int  `json:"injected"`
		}{!lease.NewSession, len(lease.Instructions)})
		if marshalErr != nil {
			err = marshalErr
		} else {
			err = req.OnEvent(agent.Event{Type: "context.launch", Raw: payload})
		}
	}
	if !lease.NewSession && spec.NativeSessionID == "" {
		err = errors.New("native session identity unavailable; cannot resume")
	}
	var (
		result    agent.TurnResult
		logPath   string
		logDigest string
	)
	if err == nil {
		spec.CacheDirectory, err = nativeCache()
	}
	if err == nil && len(req.GoWork) > 0 {
		// The cache directory is the one place outside the worktrees that the
		// sandbox lets Go write, which go.work.sum needs.
		dir := filepath.Join(spec.CacheDirectory, "sessions", strconv.FormatInt(lease.SessionID, 10))
		if err = os.MkdirAll(dir, 0700); err == nil {
			spec.GoWork = filepath.Join(dir, "go.work")
			err = os.WriteFile(spec.GoWork, req.GoWork, 0600)
		}
	}
	if err == nil {
		err = r.reserveNativeTurn(kind)
	}
	dispatched := false
	if err == nil {
		dispatched = true
		result, logPath, logDigest, err = r.execute(ctx, adapter, spec, lease.TurnID, req.OnEvent)
	}
	if ctx.Err() != nil {
		result.Interrupted = true
	}
	if result.TelemetryDegraded != "" && r.onTelemetryDegraded != nil {
		r.onTelemetryDegraded(kind, result.TelemetryDegraded)
	}
	outcome := exemodels.TurnOutcome{
		Result:   result,
		Resumed:  !lease.NewSession,
		StartErr: err,
		HarnessNotStarted: err != nil && !lease.NewSession && lease.NativeSessionID != "" &&
			(!dispatched || errors.Is(err, agent.ErrNotStarted)),
		LogPath:   logPath,
		LogSHA256: logDigest,
	}
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
	defer finishCancel()
	if req.BeforeFinish != nil {
		if flushErr := req.BeforeFinish(finishCtx); flushErr != nil {
			outcome.StartErr = errors.Join(outcome.StartErr, flushErr)
			err = outcome.StartErr
		}
	}
	if finishErr := r.finish(ctx, lease.TurnID, outcome); finishErr != nil {
		return report, fmt.Errorf("persist terminal state for turn %d: %w", lease.TurnID, finishErr)
	}
	report.FinalText = result.FinalText
	report.NativeSessionID = result.NativeSessionID
	report.ToolFailures = result.ToolFailures
	report.ModelRejected = agent.ModelRejected(result.NativeError)
	report.ProviderLimited = agent.ProviderLimited(result.NativeError)
	report.ProviderUnavailable = agent.ProviderUnavailable(result.NativeError)
	report.SessionMissing = result.SessionMissing
	report.BudgetReached = result.NativeError == agent.ErrBudgetReached
	report.Transport = result.Transport
	report.CommandTelemetry, report.CommandTelemetryReason = result.CommandTelemetry, result.CommandTelemetryReason
	report.CommandsReconciled = result.CommandsReconciled
	report.EvidencePath = logPath
	report.EvidenceSHA256 = logDigest
	if result.Interrupted || ctx.Err() != nil {
		report.Status = models.TurnStatusInterrupted
		report.Error = "turn interrupted"
	} else if err != nil {
		report.Error = "native turn failed; the cause is in the Antra log (Application Support/agentic-engineering/v2/antra.log)"
	} else if result.ExitCode == 0 && result.NativeError == "" {
		report.Status = models.TurnStatusSucceeded
	} else {
		if agent.RuntimeVerdict(result.NativeError) {
			report.Error = result.NativeError
		} else {
			report.Error = fmt.Sprintf("native turn failed (exit code %d)", result.ExitCode)
		}
	}
	return report, nil
}

// finish persists the turn's terminal state, retrying with backoff within
// finishWindow. Every step of FinishTurn is idempotent; a conflict on a retry
// means an earlier attempt already finished the turn. The retry ignores the
// turn's cancellation on purpose: a stopped turn must still leave RUNNING.
func (r *Runner) finish(ctx context.Context, turnID int64, outcome exemodels.TurnOutcome) error {
	window := time.Now().Add(finishWindow)
	backoff := 500 * time.Millisecond
	for attempt := 1; ; attempt++ {
		terminalCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
		err := r.service.FinishTurn(terminalCtx, turnID, outcome)
		cancel()
		if err == nil || attempt > 1 && errors.Is(err, erp.Conflict) {
			return nil
		}
		if errors.Is(err, erp.Conflict) || time.Now().Add(backoff).After(window) || r.isClosing() {
			// Startup interrupts a turn left RUNNING, so a closing app does
			// not wait for the database to free up.
			return err
		}
		r.log.WithName("Runner.finish").Info("retrying the turn's terminal state", "turn_id", turnID, "attempt", attempt, "error", err.Error())
		for wait := time.Now().Add(backoff); time.Now().Before(wait) && !r.isClosing(); {
			time.Sleep(min(100*time.Millisecond, time.Until(wait)))
		}
		backoff = min(2*backoff, finishDeadline)
	}
}

func (r *Runner) isClosing() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.closing || r.draining
}

func (r *Runner) reserveNativeTurn(kind agent.Kind) error {
	if r.nativeTurnLimit == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.launched[kind] >= r.nativeTurnLimit {
		return errors.New("authorized native turn limit reached")
	}
	r.launched[kind]++
	return nil
}

func (r *Runner) execute(ctx context.Context, adapter Adapter, spec agent.TurnSpec,
	turnID int64, onEvent func(agent.Event) error) (agent.TurnResult, string, string, error) {
	path := filepath.Join(r.evidenceDir, strconv.FormatInt(turnID, 10)+".jsonl")
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return agent.TurnResult{}, "", "", fmt.Errorf("create turn evidence: %w", err)
	}
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	digest := sha256.New()
	writer := io.MultiWriter(file, digest)
	var writeErr error
	lastNativeID := ""
	identityChanged := false
	emit := func(ev agent.Event) {
		ev = agent.RedactEvent(ev, spec.Token)
		if writeErr != nil {
			return
		}
		if ev.NativeID != "" && ev.NativeID != lastNativeID {
			recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
			err := r.service.RecordNativeSession(recordCtx, turnID, ev.NativeID)
			cancelRecord()
			if errors.Is(err, erp.Conflict) {
				identityChanged = true
			} else if err != nil {
				writeErr = fmt.Errorf("record native session identity: %w", err)
				cancel()
				return
			}
			lastNativeID = ev.NativeID
		}
		var data []byte
		data, writeErr = json.Marshal(ev)
		if writeErr == nil {
			_, writeErr = writer.Write(append(data, '\n'))
		}
		if writeErr == nil && onEvent != nil {
			writeErr = onEvent(ev)
		}
		if writeErr != nil {
			cancel()
		}
	}
	result, runErr := adapter.Run(runCtx, spec, emit)
	result.NativeError = agent.Redact(result.NativeError, spec.Token)
	result.FinalText = agent.Redact(result.FinalText, spec.Token)
	result.SessionMissing = spec.NativeSessionID != "" && (agent.SessionMissing(result.NativeError) || agent.SessionMissing(result.Stderr))
	if identityChanged {
		if result.NativeSessionID == "" {
			result.NativeSessionID = lastNativeID
		}
		if result.NativeError == "" {
			result.NativeError = "native session identity changed"
		}
	}
	if writeErr == nil {
		writeErr = writeStderr(writer, result.Stderr, spec.Token)
	}
	result.Stderr = ""
	writeErr = errors.Join(writeErr, file.Sync(), file.Close())
	if writeErr != nil {
		return result, path, "", fmt.Errorf("write evidence: %w", errors.Join(writeErr, runErr))
	}
	return result, path, hex.EncodeToString(digest.Sum(nil)), runErr
}

// writeStderr appends the end of a failed native process's error output to
// the turn's evidence, so "see local evidence" leads somewhere when the
// harness failed before it wrote a structured event (a lapsed sign-in, a bad
// flag, a crash). It is redacted like every other line and never shown in
// the app.
func writeStderr(w io.Writer, stderr, token string) error {
	stderr = strings.TrimSpace(strings.ToValidUTF8(stderr, ""))
	if stderr == "" {
		return nil
	}
	data, err := json.Marshal(struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}{Type: "native_stderr", Text: agent.Redact(stderr, token)})
	if err != nil {
		return err
	}
	_, err = w.Write(append(data, '\n'))
	return err
}

func nativeModel(model string) string {
	if model == "Default" {
		return ""
	}
	return model
}

// clearedCaches holds the cache roots whose per-session build caches from
// before the shared cache have been removed.
var clearedCaches sync.Map

// staleSessionWork is how long a session's go.work folder stays unused
// before nativeCache removes it.
const staleSessionWork = 7 * 24 * time.Hour

// nativeCache returns the directory native turns may write outside their
// worktrees. Every session shares its Go build cache (go-build), which Go
// keeps safe for concurrent use and trims by itself, so a new session starts
// warm and nothing grows per session. Earlier builds gave each session its
// own cache, named by the session number; those are removed once. A
// session's go.work folder (sessions/<id>) unused for staleSessionWork is
// removed then too; a later turn of that session writes it again.
func nativeCache() (string, error) {
	root := filepath.Join(os.TempDir(), "ae-native-cache")
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	if _, done := clearedCaches.LoadOrStore(root, true); !done {
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if _, err := strconv.ParseInt(entry.Name(), 10, 64); err == nil && entry.IsDir() {
				_ = os.RemoveAll(filepath.Join(root, entry.Name()))
			}
		}
		sessions, _ := os.ReadDir(filepath.Join(root, "sessions"))
		for _, entry := range sessions {
			if info, err := entry.Info(); err == nil && entry.IsDir() && time.Since(info.ModTime()) > staleSessionWork {
				_ = os.RemoveAll(filepath.Join(root, "sessions", entry.Name()))
			}
		}
	}
	return root, nil
}
