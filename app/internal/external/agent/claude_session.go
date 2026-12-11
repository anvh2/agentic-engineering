package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// A persistent Claude process stays alive between turns so the harness keeps
// its prompt cache and conversation in memory instead of re-reading the
// transcript on every resume. It is opt-in and never the default.
//
// What is verified: the stream protocol shape follows the official Claude Code
// SDK types (--input-format stream-json, a "result" event as the end of a turn,
// a control_request "interrupt"). What is not: behaviour against a real
// harness. Every failure here therefore degrades to the per-turn resume path,
// which remains the reference behaviour.

// ErrSessionLost means the persistent process ended while a turn was in flight
// or before it could accept one.
var ErrSessionLost = errors.New("persistent Claude process ended")

// DefaultSessionIdle is how long a session may sit between turns before its
// process is stopped. The next turn resumes the native session in a new one.
const DefaultSessionIdle = 5 * time.Minute

// PersistentClaude runs Claude turns through long-lived processes, one per
// runtime session, and falls back to ClaudeAdapter for anything it cannot do.
type PersistentClaude struct {
	// Credential returns the process credential of a session. The process is
	// launched with it once; it authenticates only while that session has a
	// running turn, so a kept-alive process holds no standing authority.
	Credential func(sessionID string) (string, error)
	// Release revokes a session's credential when its process ends.
	Release func(sessionID string)
	// Fallback runs a turn per-turn; the zero value is the ordinary adapter.
	Fallback ClaudeAdapter
	// Idle bounds the time between turns; zero means DefaultSessionIdle.
	Idle time.Duration
	// Grace bounds how long an interrupted or closing process may take to answer
	// before its process group is killed; zero means DefaultGrace.
	Grace time.Duration

	once sync.Once
	pool sessionPool[*claudeSession]
}

func (*PersistentClaude) Kind() Kind { return Claude }

// Run executes one turn. It never reports a persistence problem as a turn
// failure: a process that cannot start, or that died before the turn produced
// anything, is replaced by a per-turn resume of the same native session. A turn
// that was handed to a process is never replayed: its side effects are unknown.
func (p *PersistentClaude) Run(ctx context.Context, spec TurnSpec, emit func(Event)) (TurnResult, error) {
	if spec.SessionID == "" || p.Credential == nil {
		return p.fallback(ctx, spec, emit, "no_session_identity")
	}
	s, err := p.session(ctx, spec)
	if errors.Is(err, ErrSessionBusy) {
		return TurnResult{Transport: TransportPersistent}, err
	}
	if err != nil {
		return p.fallback(ctx, spec, emit, "start_failed")
	}
	reused := s.served.Add(1) > 1
	result, err := s.turn(ctx, spec.Prompt, !reused, emit)
	result.ProcessReused = reused
	switch {
	case errors.Is(err, errBeforeTurn):
		p.pools().evict(spec.SessionID, s)
		return p.fallback(ctx, spec, emit, "process_gone_before_turn")
	case err != nil:
		p.pools().evict(spec.SessionID, s) // the next turn resumes the native session in a new process
		result.Transport = TransportPersistent
		return result, err
	}
	result.Transport = TransportPersistent
	if !s.alive() {
		p.pools().evict(spec.SessionID, s) // an interrupt the harness did not answer ended its process
		return result, nil
	}
	p.pools().idle(spec.SessionID, s, p.idle())
	return result, nil
}

func (p *PersistentClaude) fallback(ctx context.Context, spec TurnSpec, emit func(Event), reason string) (TurnResult, error) {
	result, err := p.Fallback.Run(ctx, spec, emit)
	result.Transport, result.FallbackReason = TransportFallback, reason
	return result, err
}

func (p *PersistentClaude) pools() *sessionPool[*claudeSession] {
	p.once.Do(func() {
		p.pool.stop = func(id string, s *claudeSession) {
			s.close(p.grace())
			if p.Release != nil {
				p.Release(id)
			}
		}
	})
	return &p.pool
}

// Evict stops a session's process and revokes its credential. It is safe to call
// for a session that has none.
func (p *PersistentClaude) Evict(sessionID string) {
	if !p.pools().evictID(sessionID) && p.Release != nil {
		p.Release(sessionID)
	}
}

// Close stops every process. The runner calls it on shutdown.
func (p *PersistentClaude) Close() { p.pools().closeAll() }

// Live reports how many processes are currently kept alive.
func (p *PersistentClaude) Live() int { return p.pools().live() }

func (p *PersistentClaude) grace() time.Duration {
	if p.Grace > 0 {
		return p.Grace
	}
	return DefaultGrace
}

func (p *PersistentClaude) idle() time.Duration {
	if p.Idle > 0 {
		return p.Idle
	}
	return DefaultSessionIdle
}

// session returns a busy process for the turn's session, starting one when
// there is none or when what the turn needs differs from what the process was
// launched with (a different model, effort, access mode, directories or binary).
func (p *PersistentClaude) session(ctx context.Context, spec TurnSpec) (*claudeSession, error) {
	fingerprint := sessionFingerprint(spec)
	return p.pools().acquire(spec.SessionID, func(s *claudeSession) bool { return s.fingerprint == fingerprint },
		func(previous *claudeSession) (*claudeSession, error) {
			if previous != nil && previous.nativeID != "" && spec.NativeSessionID == "" {
				spec.NativeSessionID, spec.NewSessionID = previous.nativeID, ""
			}
			credential, err := p.Credential(spec.SessionID)
			if err != nil {
				return nil, err
			}
			started, err := startClaudeSession(ctx, spec, credential, fingerprint, p.grace())
			if err != nil && p.Release != nil {
				p.Release(spec.SessionID)
			}
			return started, err
		})
}

// claudeSession is one live process.
type claudeSession struct {
	grace       time.Duration
	fingerprint string
	credential  string // redacted from every event; never logged
	nativeID    string
	process     *nativeProcess
	stdin       io.WriteCloser
	cleanup     func() error
	tail        *tailBuffer
	degraded    string // why optional telemetry is off for this process; reported by every turn

	turnMu sync.Mutex   // one turn at a time
	served atomic.Int64 // turns handed to this process

	mu      sync.Mutex
	handler func([]byte)  // the line sink of the turn in flight; nil between turns
	done    chan struct{} // closed when the process has exited and its stream is drained
	exit    int
	exitErr error
	nextReq int
}

// errBeforeTurn marks a process that was already gone when a turn was handed to
// it: nothing was sent, so replaying the turn per-turn cannot duplicate work.
var errBeforeTurn = errors.New("persistent Claude process unavailable")

func startClaudeSession(ctx context.Context, spec TurnSpec, credential, fingerprint string, grace time.Duration) (_ *claudeSession, err error) {
	directory, err := os.MkdirTemp("", "ae-claude-mcp-*")
	if err != nil {
		return nil, fmt.Errorf("create MCP config directory: %w", err)
	}
	cleanup := func() error { return os.RemoveAll(directory) }
	defer func() {
		if err != nil {
			err = errors.Join(err, cleanup())
		}
	}()
	path, err := writeClaudeMCPConfig(directory, spec.MCPURL, spec.Launch.Native().AlwaysLoadCollaborationTools)
	if err != nil {
		return nil, err
	}
	launch := spec
	launch.Token = credential
	args, err := claudeArgs(launch, path, true)
	if err != nil {
		return nil, err
	}
	env := map[string]string{TokenEnv: credential}
	degraded := ""
	if spec.Telemetry != nil {
		// As on the per-turn path: a configuration that fails validation never
		// reaches the child, and every turn of this process reports it (G6).
		if extra, terr := spec.Telemetry.Environment(); terr != nil {
			degraded = TelemetryInvalidConfiguration
		} else {
			for k, v := range extra {
				env[k] = v
			}
		}
	}
	if err := NativeLaunchAllowed(); err != nil {
		return nil, err
	}
	cmd := exec.Command(spec.Binary.Path, args...)
	cmd.Env = TurnEnv(launch, env)
	cmd.Dir = spec.Workdir
	cmd.ExtraFiles = spec.LeaseFiles
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	s := &claudeSession{grace: grace, fingerprint: fingerprint, credential: credential, stdin: stdin, cleanup: cleanup,
		tail: &tailBuffer{max: StderrTailBytes}, done: make(chan struct{}), degraded: degraded}
	cmd.Stderr = s.tail
	process, err := startProcess(cmd)
	if err != nil {
		return nil, errors.Join(err, stdin.Close())
	}
	s.process = process
	if spec.NativeSessionID != "" {
		s.nativeID = spec.NativeSessionID
	} else {
		s.nativeID = spec.NewSessionID
	}
	go s.read()
	return s, nil
}

// read feeds stdout lines to whichever turn is in flight and records how the
// process ended. Lines that arrive between turns are not attributed to any turn.
func (s *claudeSession) read() {
	readErr := readLines(s.process.stdout, func(line []byte) {
		s.mu.Lock()
		h := s.handler
		s.mu.Unlock()
		if h != nil {
			h(line)
		}
	})
	if readErr != nil {
		_ = s.process.kill()
		_, _ = io.Copy(io.Discard, s.process.stdout)
	}
	waitErr := s.process.wait()
	s.mu.Lock()
	s.exit = s.process.cmd.ProcessState.ExitCode()
	s.exitErr = errors.Join(waitErr, readErr)
	s.mu.Unlock()
	close(s.done)
}

func (s *claudeSession) alive() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

func (s *claudeSession) setHandler(h func([]byte)) {
	s.mu.Lock()
	s.handler = h
	s.mu.Unlock()
}

type userMessage struct {
	Type            string      `json:"type"`
	SessionID       string      `json:"session_id"`
	Message         userContent `json:"message"`
	ParentToolUseID *string     `json:"parent_tool_use_id"`
}

type userContent struct {
	Role    string      `json:"role"`
	Content []textBlock `json:"content"`
}

type textBlock struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// turn sends one prompt and returns when the harness reports its result. The
// "result" event is the only turn boundary: a process that stays silent is not
// finished, and one that ends first has lost the turn. fresh reports that the
// process was started for this turn.
func (s *claudeSession) turn(ctx context.Context, prompt string, fresh bool, emit func(Event)) (TurnResult, error) {
	s.turnMu.Lock()
	defer s.turnMu.Unlock()
	if !s.alive() {
		return TurnResult{}, errBeforeTurn
	}
	stream := &claudeStream{token: s.credential, emit: emit, resumed: true, fresh: fresh}
	finished := make(chan struct{})
	ended := false // read and written by the stream's one reader only
	s.setHandler(func(line []byte) {
		if ended {
			return // the turn is being finished with what it has
		}
		stream.line(line)
		if stream.completed {
			ended = true
			close(finished)
		}
	})
	defer s.setHandler(nil)

	payload, err := json.Marshal(userMessage{Type: "user", Message: userContent{Role: "user",
		Content: []textBlock{{Type: "text", Text: prompt}}}})
	if err != nil {
		return TurnResult{}, err
	}
	if err := writeInput(ctx, s.stdin, append(payload, '\n')); err != nil {
		if ctx.Err() != nil {
			// The harness has no complete message to act on. Its input is closed,
			// so the caller replaces the process.
			return TurnResult{Interrupted: true}, err
		}
		if !s.alive() || errors.Is(err, syscall.EPIPE) || errors.Is(err, os.ErrClosed) {
			return TurnResult{}, errBeforeTurn
		}
		return TurnResult{}, fmt.Errorf("send turn: %w", err)
	}

	select {
	case <-finished:
		s.process.tree.Remember()
	case <-s.done:
		// The result may have landed in the same instant the process ended.
		select {
		case <-finished:
		default:
			stream.result.ExitCode = s.exitCode()
			return s.finish(stream), fmt.Errorf("%w: exit code %d", ErrSessionLost, s.exitCode())
		}
	case <-ctx.Done():
		stream.result.Interrupted = true
		s.interrupt(finished, s.grace)
		return s.finish(stream), nil
	}
	return s.finish(stream), nil
}

func (s *claudeSession) finish(stream *claudeStream) TurnResult {
	stream.checkCollaboration()
	stream.keepObservedRequests()
	// Usage counts only when this turn's own requests account for it exactly,
	// or prove the turn's share beside a session total (#125).
	stream.result.UsageUnverified = !stream.turnProven()
	stream.result.TelemetryDegraded = s.degraded
	if s.nativeID == "" {
		s.nativeID = stream.result.NativeSessionID
	}
	return stream.result
}

// interrupt asks the harness to stop the turn in flight and waits for its
// result. A harness that does not answer within the grace period is killed:
// the session is then gone, and the next turn resumes it in a new process.
func (s *claudeSession) interrupt(finished <-chan struct{}, grace time.Duration) {
	s.mu.Lock()
	s.nextReq++
	id := "ae-interrupt-" + strconv.Itoa(s.nextReq)
	s.mu.Unlock()
	request, err := json.Marshal(map[string]any{"type": "control_request", "request_id": id,
		"request": map[string]string{"subtype": "interrupt"}})
	ctx, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	if err == nil {
		err = writeInput(ctx, s.stdin, append(request, '\n'))
	}
	if err == nil {
		select {
		case <-finished:
			return
		case <-s.done:
			return
		case <-ctx.Done():
		}
	}
	_ = s.process.kill()
	<-s.done
}

func (s *claudeSession) exitCode() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exit
}

// close ends the process: closing input is the harness's own clean exit; the
// process group is killed if it has not gone within the grace period.
func (s *claudeSession) close(grace time.Duration) {
	s.process.tree.Remember()
	_ = s.stdin.Close()
	select {
	case <-s.done:
	case <-time.After(grace):
		_ = s.process.kill()
		<-s.done
	}
	if s.cleanup != nil {
		_ = s.cleanup()
		s.cleanup = nil
	}
}
