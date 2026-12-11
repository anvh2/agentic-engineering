// Package collaboration connects the durable core, native adapter configuration
// and native agent adapters. It owns every subprocess and evidence file.
package collaboration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/discovery"
	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

const (
	turnDeadline   = 4 * time.Hour
	finishDeadline = 10 * time.Second
)

// TurnStore is the collaboration policy used by the native runner.
type TurnStore interface {
	GetParticipantRecord(context.Context, string) (core.ParticipantRecord, error)
	BeginTurn(context.Context, string, core.Trigger, string, string, agent.Binary, ...coordination.RunBinding) (core.TurnLease, error)
	FinishTurn(context.Context, string, core.TurnOutcome) error
	RecordNativeSessionID(context.Context, string, string) error
	PendingWakeParticipants(context.Context, int) ([]core.ParticipantRecord, error)
}

type Adapter interface {
	Kind() agent.Kind
	Run(context.Context, agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error)
}

// TelemetryTargets are the process-local export targets for one turn. A nil
// member means that provider gets no telemetry configuration.
type TelemetryTargets struct {
	Claude *agent.ClaudeTelemetry
	Codex  *agent.CodexTelemetryTarget
}

type Config struct {
	// Telemetry returns the targets for the next turn. It is optional and is
	// called per turn so a receiver that stopped is simply not offered.
	Telemetry func() TelemetryTargets
	// OnTelemetryDegraded is told when a turn ran without, or could not clean
	// up, its optional telemetry. It must not block.
	OnTelemetryDegraded func(kind agent.Kind, reason string)
	Service             TurnStore
	MCPURL              string
	EvidenceDir         string
	Lease               *os.File
	NativeTurnLimit     int
	Adapters            []Adapter
	// PersistentClaude, when set, runs Claude turns that ask for it through a
	// process that outlives the turn. It is opt-in per turn (TurnRequest.Persistent)
	// and falls back to the ordinary adapter itself. If it has a Close method the
	// runner calls it on shutdown.
	PersistentClaude Adapter
	// PersistentCodex uses the native app-server protocol when opted in.
	// It remains disabled when nil and is closed with the runner.
	PersistentCodex Adapter
	Log             logr.Logger
}

type Runner struct {
	service         TurnStore
	mcpURL          string
	evidenceDir     string
	lease           *os.File
	nativeTurnLimit int
	launched        map[agent.Kind]int
	agents          map[agent.Kind]Adapter
	persistent      Adapter
	persistentCodex Adapter
	log             logr.Logger
	wakeSignal      chan struct{}
	wakeCancel      context.CancelFunc

	mu      sync.Mutex
	active  map[string]context.CancelFunc
	closing bool
	observe func(objectiveID string)
	wg      sync.WaitGroup

	telemetry           func() TelemetryTargets
	onTelemetryDegraded func(agent.Kind, string)
}

// TurnReport is the outcome of one native turn. Usage is read from core, which
// converts the harness's session totals into per-turn values.
type TurnReport struct {
	TurnID          string `json:"turnId"`
	SessionID       string `json:"sessionId"`
	Participant     string `json:"participant"`
	Provider        string `json:"provider"`
	State           string `json:"state"`
	FinalText       string `json:"finalText"`
	NativeSessionID string `json:"nativeSessionId"`
	ToolFailures    int    `json:"toolFailures"`
	ModelRejected   bool   `json:"modelRejected"`
	BudgetReached   bool   `json:"budgetReached"`
	// Transport is how the turn reached the harness (agent.Transport*); empty for
	// an adapter with no persistent mode. FallbackReason explains a fallback.
	Transport       string `json:"transport,omitempty"`
	FallbackReason  string `json:"fallbackReason,omitempty"`
	UsageUnverified bool   `json:"usageUnverified,omitempty"`
	// ProcessReused: a persistent turn ran in a live process kept from an
	// earlier turn rather than a process started for it.
	ProcessReused bool `json:"processReused,omitempty"`
	// CommandTelemetry says how completely the turn's commands were observed
	// (agent.CommandTelemetry*); empty when it was not assessed.
	// CommandsReconciled counts commands recovered from the Codex session record.
	CommandTelemetry       string `json:"commandTelemetry,omitempty"`
	CommandTelemetryReason string `json:"commandTelemetryReason,omitempty"`
	CommandsReconciled     int    `json:"commandsReconciled,omitempty"`
	EvidencePath           string `json:"evidencePath"`
	EvidenceSHA256         string `json:"evidenceSha256"`
	Error                  string `json:"error,omitempty"`
}

// TurnRequest describes one turn the trusted desktop runtime wants to run.
type TurnRequest struct {
	ParticipantID string
	Trigger       core.Trigger
	Prompt        string
	// Instructions is applied only when the turn creates a native session.
	Instructions string
	Binary       agent.Binary
	Access       agent.Access
	AddDirs      []string
	// OnStart runs once the turn is durable, before the native process starts.
	OnStart func(turnID, sessionID string) error
	// OnEvent receives native events in order, synchronously.
	OnEvent      func(agent.Event) error
	BeforeFinish func(context.Context) error
	Binding      coordination.RunBinding
	LeaseFiles   []*os.File
	// Traceparent is the W3C trace context handed to the native process.
	Traceparent string
	// OnSession reports the native session ID as soon as the runtime knows it:
	// before launch for a resumed session or a Claude session the runtime
	// names, and never for a new Codex thread, whose ID arrives on an event.
	OnSession func(nativeSessionID string)
	// MaxBudgetUSD is the most this turn may spend where the harness can cap
	// it. Zero means no native cap.
	MaxBudgetUSD float64
	Effort       string
	// Launch is the turn's effective launch configuration (agent.ResolveLaunch).
	// The zero value launches the harness exactly as configured.
	Launch agent.LaunchConfig
	// Persistent asks for a process that outlives the turn where the harness
	// supports it. The turn still succeeds on the per-turn path when it cannot.
	Persistent bool
}

// Start initializes the independent runner and starts its managed wake loop.
// Transport and database ownership stay with the composition root.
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
		mcpURL:              cfg.MCPURL,
		evidenceDir:         cfg.EvidenceDir,
		lease:               cfg.Lease,
		nativeTurnLimit:     cfg.NativeTurnLimit,
		launched:            make(map[agent.Kind]int),
		persistent:          cfg.PersistentClaude,
		persistentCodex:     cfg.PersistentCodex,
		log:                 cfg.Log,
		active:              make(map[string]context.CancelFunc),
		wakeSignal:          make(chan struct{}, 1),
		agents:              adapters,
	}
	wakeCtx, cancel := context.WithCancel(ctx)
	r.wakeCancel = cancel
	r.wg.Add(1)
	go r.wakeLoop(wakeCtx)
	return r, nil
}

func (r *Runner) OnMessage(observe func(objectiveID string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observe = observe
}

// NotifyMessage is called after the message transaction commits.
func (r *Runner) NotifyMessage(objectiveID string) {
	r.mu.Lock()
	observe := r.observe
	r.mu.Unlock()
	if observe != nil {
		observe(objectiveID)
	}
	select {
	case r.wakeSignal <- struct{}{}:
	default:
	}
}

// Close stops intake, cancels turns, and waits for them to revoke their leases.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closing = true
	r.wakeCancel()
	for _, cancel := range r.active {
		cancel()
	}
	r.mu.Unlock()
	r.wg.Wait()
	if closer, ok := r.persistent.(interface{ Close() }); ok {
		closer.Close()
	}
	if closer, ok := r.persistentCodex.(interface{ Close() }); ok {
		closer.Close()
	}
}

// ReleaseSessions stops the persistent native processes of the given runtime
// sessions and revokes their credentials. Sessions without a process are left
// alone, and the native sessions stay resumable.
func (r *Runner) ReleaseSessions(ids ...string) {
	for _, adapter := range []Adapter{r.persistent, r.persistentCodex} {
		if evictor, ok := adapter.(interface{ Evict(string) }); ok {
			for _, id := range ids {
				evictor.Evict(id)
			}
		}
	}
}

func (r *Runner) RunTurn(ctx context.Context, req TurnRequest) (TurnReport, error) {
	participantID, binary := req.ParticipantID, req.Binary
	ctx, cancel := context.WithTimeout(ctx, turnDeadline)
	r.mu.Lock()
	if r.closing || r.active[participantID] != nil {
		r.mu.Unlock()
		cancel()
		return TurnReport{}, errors.New("collaboration runtime closed or participant busy")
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

	p, err := r.service.GetParticipantRecord(ctx, participantID)
	if err != nil {
		return TurnReport{}, err
	}
	kind := agent.Kind(p.Agent)
	if kind != binary.Kind || !filepath.IsAbs(binary.Path) {
		return TurnReport{}, errors.New("authenticated provider executable does not match participant")
	}
	adapter := r.agents[kind]
	if adapter == nil {
		return TurnReport{}, errors.New("unsupported agent provider")
	}
	if req.Persistent && kind == agent.Claude && r.persistent != nil {
		adapter = r.persistent
	} else if req.Persistent && kind == agent.Codex && r.persistentCodex != nil {
		adapter = r.persistentCodex
	}

	var binding []coordination.RunBinding
	if req.Binding.ExecutionUID != "" {
		metadata := req.Binding
		metadata.Workdir = p.Workdir
		metadata.BinaryPath = binary.Path
		metadata.BinaryVersion = binary.Version
		metadata.LaunchFingerprint = req.Launch.Fingerprint()
		binding = append(binding, metadata)
	}
	lease, err := r.service.BeginTurn(ctx, participantID, req.Trigger, req.Prompt, req.Instructions, binary, binding...)
	if err != nil {
		return TurnReport{}, err
	}
	report := TurnReport{
		TurnID:      lease.TurnID,
		SessionID:   lease.SessionID,
		Participant: lease.Username,
		Provider:    p.Agent,
		State:       "FAILED",
	}
	if req.OnStart != nil {
		err = req.OnStart(lease.TurnID, lease.SessionID)
	}
	files := req.LeaseFiles
	if r.lease != nil {
		files = append([]*os.File{r.lease}, files...)
	}
	model := nativeModel(p.Model)
	if req.Binding.ExecutionUID != "" {
		// An execution resolves the model for every turn, so a retry can move
		// to an available model and keep its worktree and session.
		model = req.Binding.Model
	}
	spec := agent.TurnSpec{
		LeaseFiles:   files,
		Binary:       binary,
		Workdir:      lease.Workdir,
		Prompt:       req.Prompt,
		Instructions: lease.Instructions,
		// Re-applied only by a harness that does not keep it in its session.
		SessionInstructions: lease.SessionInstructions,
		Model:               model,
		Effort:              req.Effort,
		MCPURL:              r.mcpURL,
		Token:               lease.Token,
		Access:              req.Access,
		AddDirs:             req.AddDirs,
		Traceparent:         req.Traceparent,
		MaxBudgetUSD:        req.MaxBudgetUSD,
		Launch:              req.Launch,
		SessionID:           lease.SessionID,
	}
	if r.telemetry != nil {
		targets := r.telemetry()
		switch kind {
		case agent.Claude:
			spec.Telemetry = targets.Claude
		case agent.Codex:
			spec.CodexTelemetry = targets.Codex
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
		// A crash before the first native ID cannot safely resume that
		// process. The core records failure; a replacement session is needed.
		err = errors.New("native session identity unavailable; cannot resume")
	}
	var (
		result    agent.TurnResult
		logPath   string
		logDigest string
	)
	if err == nil {
		spec.CacheDirectory = filepath.Join(os.TempDir(), "ae-native-cache", lease.SessionID)
		err = os.MkdirAll(spec.CacheDirectory, 0700)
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
	outcome := core.TurnOutcome{
		Result:   result,
		Resumed:  !lease.NewSession,
		StartErr: err,
		// Only runtime evidence that the turn never reached a native process
		// (not dispatched, process not started, persistent session busy) keeps
		// the native session resumable. Zero events is not such evidence: a
		// process can start, act and die before writing anything.
		HarnessNotStarted: err != nil && !lease.NewSession && lease.NativeSessionID != "" &&
			(!dispatched || errors.Is(err, agent.ErrNotStarted) || errors.Is(err, agent.ErrSessionBusy)),
		LogPath:   logPath,
		LogSHA256: logDigest,
	}
	if result.UsageUnverified {
		// The raw native events remain in the turn evidence. Unknown persistent
		// usage scope must not enter per-turn totals or HARD budget accounting.
		outcome.Result.Usage = nil
	}
	// Finishing must revoke the credential even if the invoking UI operation
	// was cancelled. A bounded shutdown context is intentionally detached.
	finishCtx, finishCancel := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
	defer finishCancel()
	if req.BeforeFinish != nil {
		if flushErr := req.BeforeFinish(finishCtx); flushErr != nil {
			outcome.StartErr = errors.Join(outcome.StartErr, flushErr)
			err = outcome.StartErr
		}
	}
	// Terminal persistence and credential revocation get a fresh deadline
	// even when a failed event flush used its entire allowance.
	terminalCtx, cancelTerminal := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
	defer cancelTerminal()
	if finishErr := r.service.FinishTurn(terminalCtx, lease.TurnID, outcome); finishErr != nil {
		return report, fmt.Errorf("persist terminal state for %s: %w", lease.TurnID, finishErr)
	}
	report.FinalText = result.FinalText
	report.NativeSessionID = result.NativeSessionID
	report.ToolFailures = result.ToolFailures
	report.ModelRejected = agent.ModelRejected(result.NativeError)
	report.BudgetReached = result.NativeError == agent.ErrBudgetReached
	report.Transport, report.FallbackReason, report.UsageUnverified = result.Transport, result.FallbackReason, result.UsageUnverified
	report.ProcessReused = result.ProcessReused
	report.CommandTelemetry, report.CommandTelemetryReason = result.CommandTelemetry, result.CommandTelemetryReason
	report.CommandsReconciled = result.CommandsReconciled
	report.EvidencePath = logPath
	report.EvidenceSHA256 = logDigest
	if result.Interrupted || ctx.Err() != nil {
		report.State = "INTERRUPTED"
		report.Error = "turn interrupted"
	} else if err != nil {
		report.Error = "native turn failed; see application diagnostics"
	} else if result.ExitCode == 0 && result.NativeError == "" {
		report.State = "SUCCEEDED"
	} else {
		if agent.RuntimeVerdict(result.NativeError) {
			report.Error = result.NativeError
		} else {
			report.Error = fmt.Sprintf("native turn failed (exit code %d)", result.ExitCode)
		}
	}
	return report, nil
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
	turnID string, onEvent func(agent.Event) error) (agent.TurnResult, string, string, error) {
	path := filepath.Join(r.evidenceDir, turnID+".jsonl")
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
		// Adapters redact their own lines; redact again so the guarantee does
		// not depend on which adapter ran.
		ev = agent.RedactEvent(ev, spec.Token)
		if writeErr != nil {
			return
		}
		if ev.NativeID != "" && ev.NativeID != lastNativeID {
			// Persist native session identity before subsequent provider work.
			// In particular Codex may emit thread.started then crash, and the
			// next process must never create a duplicate session by guessing.
			// A stop must not lose the identity needed to resume the session.
			recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
			err := r.service.RecordNativeSessionID(recordCtx, turnID, ev.NativeID)
			cancelRecord()
			if errors.Is(err, erp.Conflict) {
				// The harness answered from another session. FinishTurn fails the
				// turn and retires the session; keep collecting its evidence.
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
	if identityChanged {
		// Work reported from another session is never a successful turn.
		if result.NativeSessionID == "" {
			result.NativeSessionID = lastNativeID
		}
		if result.NativeError == "" {
			result.NativeError = "native session identity changed"
		}
	}
	writeErr = errors.Join(writeErr, file.Sync(), file.Close())
	if writeErr != nil {
		return result, path, "", fmt.Errorf("write evidence: %w", errors.Join(writeErr, runErr))
	}
	return result, path, hex.EncodeToString(digest.Sum(nil)), runErr
}

func (r *Runner) wakeLoop(ctx context.Context) {
	defer r.wg.Done()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-r.wakeSignal:
		case <-ticker.C:
		}
		pending, err := r.service.PendingWakeParticipants(ctx, 8)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			// The coordination service owns errors from its queries.
			continue
		}
		for _, p := range pending {
			if ctx.Err() != nil {
				return
			}
			name := "Claude"
			if p.Agent == string(agent.Codex) {
				name = "Codex"
			}
			status := discovery.Scan(ctx, name, "")
			if status.State != "Connected" {
				continue
			}
			_, err := r.RunTurn(ctx, TurnRequest{
				ParticipantID: p.ID,
				Trigger:       core.TriggerWake,
				Prompt:        "You have a collaboration message. Read messages and your objective through authenticated MCP, then act only within native permissions.",
				Binary:        agent.Binary{Kind: agent.Kind(p.Agent), Path: status.Path, Version: status.Version},
			})
			if err != nil && ctx.Err() == nil {
				r.log.Error(err, "wake turn failed", "participant_id", p.ID)
			}
		}
	}
}

// nativeModel maps the Team UI's "Default" to the harness default model.
func nativeModel(model string) string {
	if model == "Default" {
		return ""
	}
	return model
}
