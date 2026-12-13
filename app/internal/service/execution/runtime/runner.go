package runtime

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

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/go-logr/logr"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
)

const (
	turnDeadline   = 4 * time.Hour
	finishDeadline = 10 * time.Second
)

type TurnStore interface {
	GetParticipantDetail(context.Context, string) (runtimeapi.ParticipantDetail, error)
	BeginTurn(context.Context, string, runtimeapi.Trigger, string, string, agent.Binary, ...runtimemodel.RunBinding) (runtimeapi.TurnLease, error)
	FinishTurn(context.Context, string, runtimeapi.TurnOutcome) error
	RecordNativeSessionID(context.Context, string, string) error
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
	Service             TurnStore
	MCPURL              string
	EvidenceDir         string
	Lease               *os.File
	NativeTurnLimit     int
	Adapters            []Adapter
	Log                 logr.Logger
}

type Runner struct {
	service         TurnStore
	mcpURL          string
	evidenceDir     string
	lease           *os.File
	nativeTurnLimit int
	launched        map[agent.Kind]int
	agents          map[agent.Kind]Adapter
	log             logr.Logger

	mu      sync.Mutex
	active  map[string]context.CancelFunc
	closing bool
	observe func(objectiveID string)
	wg      sync.WaitGroup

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
		mcpURL:              cfg.MCPURL,
		evidenceDir:         cfg.EvidenceDir,
		lease:               cfg.Lease,
		nativeTurnLimit:     cfg.NativeTurnLimit,
		launched:            make(map[agent.Kind]int),
		log:                 cfg.Log,
		active:              make(map[string]context.CancelFunc),
		agents:              adapters,
	}
	return r, nil
}

func (r *Runner) OnMessage(observe func(objectiveID string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observe = observe
}

func (r *Runner) NotifyMessage(objectiveID string) {
	r.mu.Lock()
	observe := r.observe
	r.mu.Unlock()
	if observe != nil {
		observe(objectiveID)
	}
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

func (r *Runner) RunTurn(ctx context.Context, req runtimeapi.TurnRequest) (runtimeapi.TurnReport, error) {
	participantID, binary := req.ParticipantID, req.Binary
	ctx, cancel := context.WithTimeout(ctx, turnDeadline)
	r.mu.Lock()
	if r.closing || r.active[participantID] != nil {
		r.mu.Unlock()
		cancel()
		return runtimeapi.TurnReport{}, errors.New("collaboration runtime closed or participant busy")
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

	p, err := r.service.GetParticipantDetail(ctx, participantID)
	if err != nil {
		return runtimeapi.TurnReport{}, err
	}
	kind := agent.Kind(p.Agent)
	if kind != binary.Kind || !filepath.IsAbs(binary.Path) {
		return runtimeapi.TurnReport{}, errors.New("authenticated provider executable does not match participant")
	}
	adapter := r.agents[kind]
	if adapter == nil {
		return runtimeapi.TurnReport{}, errors.New("unsupported agent provider")
	}

	var binding []runtimemodel.RunBinding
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
		return runtimeapi.TurnReport{}, err
	}
	report := runtimeapi.TurnReport{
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
		model = req.Binding.Model
	}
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
		Traceparent:         req.Traceparent,
		MaxBudgetUSD:        req.MaxBudgetUSD,
		Launch:              req.Launch,
		SessionID:           lease.SessionID,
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
	outcome := runtimeapi.TurnOutcome{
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
	report.Transport = result.Transport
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
		ev = agent.RedactEvent(ev, spec.Token)
		if writeErr != nil {
			return
		}
		if ev.NativeID != "" && ev.NativeID != lastNativeID {
			recordCtx, cancelRecord := context.WithTimeout(context.WithoutCancel(ctx), finishDeadline)
			err := r.service.RecordNativeSessionID(recordCtx, turnID, ev.NativeID)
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
	if identityChanged {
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

func nativeModel(model string) string {
	if model == "Default" {
		return ""
	}
	return model
}
