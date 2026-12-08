package core

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models/coordination"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// MaxTurnDuration bounds a token's lifetime even if a turn is never finished.
const MaxTurnDuration = 4 * time.Hour

// Trigger is why a turn started.
type Trigger string

const (
	TriggerStart Trigger = "START"
	TriggerWake  Trigger = "WAKE"
	TriggerHuman Trigger = "HUMAN"
)

// TurnLease is everything needed to run one native turn. Token is the only
// copy of the plaintext credential; it is never persisted.
type TurnLease struct {
	TurnID          string
	SessionID       string
	ObjectiveID     string
	Username        string
	Agent           agent.Kind
	Workdir         string
	NativeSessionID string // empty for a new Codex session; pre-assigned for a new Claude session
	NewSession      bool
	Instructions    string // bootstrap context; only meaningful when NewSession
	// SessionInstructions is the bootstrap stored with an existing session.
	// It is not new context: a harness that keeps the bootstrap in its own
	// session never sees it again. It exists for a harness that holds it only
	// in a process (Claude's --append-system-prompt), so a new process
	// resuming the session gets the same system prompt as the one it replaces.
	SessionInstructions string
	Token               string `json:"-"`
}

// BeginTurn records the intent to run a turn before any process starts,
// creating the participant's session if it has none, and mints the turn's
// credential. It fails with ErrConflict while another turn of the same
// session runs, and with ErrWakeBudgetExhausted for an over-budget wake.
//
// instructions is used only when a new session is created; the caller builds
// it from knowledge (see BuildBootstrap) and core stores it with its digest.
func (s *Service) BeginTurn(ctx context.Context, participantID string, trigger Trigger, prompt, instructions string, bin agent.Binary, binding ...coordination.RunBinding) (TurnLease, error) {
	if strings.TrimSpace(prompt) == "" {
		return TurnLease{}, invalid("prompt is required")
	}
	token, err := newToken()
	if err != nil {
		return TurnLease{}, err
	}
	var l TurnLease
	err = s.tx(ctx, func(tx store.Coordination) error {
		p, err := tx.FindTurnParticipant(ctx, participantID)
		if err != nil {
			return err
		}
		l.ObjectiveID, l.Username, l.Agent, l.Workdir = p.ObjectiveID, p.Username, agent.Kind(p.Provider), p.Workdir
		if p.Status != "ACTIVE" {
			return conflict("objective is %s", p.Status)
		}
		if trigger == TriggerWake {
			if p.WakesUsed >= p.WakeBudget {
				return erp.WakeBudgetExhausted
			}
			if err := tx.CountWake(ctx, l.ObjectiveID); err != nil {
				return err
			}
		}
		now := s.now()
		session, err := tx.FindActiveSession(ctx, participantID)
		if err == nil && len(binding) > 0 && sessionStale(session, p, SessionLaunch{Binary: bin, Fingerprint: binding[0].LaunchFingerprint, Instructions: instructions}) {
			if err := tx.RetireIdleSession(ctx, session.ID, now); err != nil {
				return err
			}
			err = store.ErrMissing
		}
		if errors.Is(err, store.ErrMissing) {
			session, err = newSession(participantID, l, instructions, bin, now)
			if err != nil {
				return err
			}
			if err := tx.InsertSession(ctx, session); err != nil {
				return err
			}
			l.NewSession, l.Instructions = true, instructions
		} else if err != nil {
			return err
		} else {
			l.SessionInstructions = session.Instructions
		}
		l.SessionID, l.NativeSessionID = session.ID, session.NativeID
		l.TurnID, err = newID("trn")
		if err != nil {
			return err
		}
		turn := coordination.TurnStart{
			ID:        l.TurnID,
			SessionID: l.SessionID,
			Trigger:   string(trigger),
			Prompt:    prompt,
			StartedAt: now,
		}
		err = tx.InsertTurn(ctx, turn)
		if errors.Is(err, store.ErrTurnRunning) {
			return conflict("a turn is already running for %s", l.Username)
		}
		if err != nil {
			return err
		}
		if len(binding) > 0 {
			run := binding[0]
			launch, err := json.Marshal(run)
			if err != nil {
				return err
			}
			if err := tx.LinkExecutionRun(ctx, run.ExecutionUID, run.Attempt, l.TurnID, launch); err != nil {
				return err
			}
		}
		if err := tx.CaptureTurnAgent(ctx, l.TurnID); err != nil {
			return err
		}
		if err := tx.InsertTurnToken(ctx, l.TurnID, sha256Hex(token), now.Add(MaxTurnDuration)); err != nil {
			return err
		}
		if trigger == TriggerWake {
			// Reserving the notification cursor and the wake budget with the turn
			// leaves the read cursor unchanged until the participant fetches mail.
			return tx.RecordWakeCursor(ctx, participantID)
		}
		return nil
	})
	if err != nil {
		return TurnLease{}, s.translate(ctx, "begin turn", err)
	}
	l.Token = token
	return l, nil
}

// SessionLaunch is what an issue run would launch a native session with.
type SessionLaunch struct {
	Binary agent.Binary
	// Fingerprint identifies the run's effective launch configuration
	// (agent.LaunchConfig.Fingerprint); empty means agent.LaunchNative.
	Fingerprint string
	// Instructions is the bootstrap a new session would be created with.
	Instructions string
}

// sessionStale reports whether an issue run must start a new native session
// instead of resuming the participant's active one. The participant fixes the
// project, objective, agent and duty, so the session is compatible only when:
//   - it learned its native identity;
//   - the binary path and version (the harness revision) and the working
//     directory are the ones it was created with;
//   - its latest run used the same effective launch configuration (profile
//     and explicit overrides): a resumed native session keeps the system
//     prompt, tool and skill listing it was created with, so a session must
//     never continue under another configuration (M1.1 audit G4);
//   - it was created with the bootstrap this run would create it with. The
//     bootstrap is the knowledge and role a session starts from; resuming one
//     created from other knowledge would silently keep the stale text.
func sessionStale(session coordination.TurnSession, p coordination.TurnParticipant, launch SessionLaunch) bool {
	return session.NativeID == "" || session.BinaryPath != launch.Binary.Path || session.BinaryVersion != launch.Binary.Version ||
		session.Workdir != p.Workdir ||
		cmp.Or(session.LaunchFingerprint, agent.LaunchNative) != cmp.Or(launch.Fingerprint, agent.LaunchNative) ||
		(launch.Instructions != "" && session.Instructions != launch.Instructions)
}

// ResumesSession reports whether the participant's next issue turn with launch
// will resume its native session, by the rule BeginTurn applies. A caller uses
// it to send a delta that relies on the session's memory only when that memory
// exists.
func (s *Service) ResumesSession(ctx context.Context, participantID string, launch SessionLaunch) (bool, error) {
	var resumes bool
	err := s.tx(ctx, func(tx store.Coordination) error {
		resumes = false // retries of the callback start from the same value
		p, err := tx.FindTurnParticipant(ctx, participantID)
		if err != nil {
			return err
		}
		session, err := tx.FindActiveSession(ctx, participantID)
		if errors.Is(err, store.ErrMissing) {
			return nil
		}
		if err != nil {
			return err
		}
		resumes = !sessionStale(session, p, launch)
		return nil
	})
	if err != nil {
		return false, s.translate(ctx, "check session resume", err)
	}
	return resumes, nil
}

func newSession(participantID string, lease TurnLease, instructions string, binary agent.Binary, now time.Time) (coordination.TurnSession, error) {
	id, err := newID("ses")
	if err != nil {
		return coordination.TurnSession{}, err
	}
	session := coordination.TurnSession{
		ID:                 id,
		ParticipantID:      participantID,
		BinaryPath:         binary.Path,
		BinaryVersion:      binary.Version,
		Workdir:            lease.Workdir,
		Instructions:       instructions,
		InstructionsDigest: sha256Hex(instructions),
		CreatedAt:          now,
	}
	if lease.Agent == agent.Claude {
		session.NativeID, err = newUUID()
	}
	return session, err
}

// requireLiveTurn checks scope, revocation and expiration on the same
// connection as the protected operation.
func (s *Service) requireLiveTurn(ctx context.Context, tx store.Coordination, p Principal) error {
	expires, err := tx.LiveTurnExpiration(ctx, p)
	if errors.Is(err, store.ErrMissing) {
		return erp.Unauthenticated
	}
	if err != nil {
		return err
	}
	if !s.now().Before(expires) {
		return erp.Unauthenticated
	}
	return nil
}

// RecordNativeSessionID stores the provider's session ID as soon as it is
// known, while the turn is still running.
func (s *Service) RecordNativeSessionID(ctx context.Context, turnID, nativeID string) error {
	if nativeID == "" {
		return nil
	}
	err := recordNativeSessionID(ctx, s.store, turnID, nativeID)
	return s.translate(ctx, "record native session", err)
}

func recordNativeSessionID(ctx context.Context, tx store.Coordination, turnID, nativeID string) error {
	err := tx.UpdateNativeSession(ctx, turnID, nativeID)
	if errors.Is(err, store.ErrStale) {
		return conflict("session already has a different native id or the turn is not running")
	}
	return err
}

// TurnOutcome is what the runner observed for a finished turn.
type TurnOutcome struct {
	Result agent.TurnResult
	// Resumed marks a turn that continued an existing native session.
	Resumed  bool
	StartErr error // the process could not be started or its stream failed
	// HarnessNotStarted marks a resumed turn that failed before the native
	// harness produced any output. The failure is evidence about the runtime,
	// not about the native session, so the session is kept for the next turn.
	HarnessNotStarted bool
	LogPath           string
	LogSHA256         string
}

// FinishTurn records a turn's terminal state and usage and revokes its
// credential. Usage rows are idempotent per turn, provider and model.
func (s *Service) FinishTurn(ctx context.Context, turnID string, o TurnOutcome) error {
	r := o.Result
	state := "SUCCEEDED"
	switch {
	case r.Interrupted:
		state = "INTERRUPTED"
	case o.StartErr != nil, r.NativeError != "", r.ExitCode != 0:
		state = "FAILED"
	}
	var nativeErr string
	if o.StartErr != nil || r.NativeError != "" {
		nativeErr = "native turn failed; see local evidence"
	}
	if r.NativeError == agent.ErrCollaborationUnavailable {
		nativeErr = agent.ErrCollaborationUnavailable
	}
	now := s.now()
	finish := coordination.TurnFinish{
		ID:           turnID,
		State:        state,
		ExitCode:     r.ExitCode,
		ToolFailures: r.ToolFailures,
		NativeError:  nativeErr,
		FinalText:    r.FinalText,
		LogPath:      o.LogPath,
		LogSHA256:    o.LogSHA256,
		EndedAt:      now,
	}
	err := s.tx(ctx, func(tx store.Coordination) error {
		// Retries of the transaction callback must start from the same values.
		finish := finish
		identityChanged := false
		if r.NativeSessionID != "" {
			err := recordNativeSessionID(ctx, tx, turnID, r.NativeSessionID)
			if errors.Is(err, erp.Conflict) {
				// The terminal state must still be recorded and the credential
				// revoked when the harness answers from another session.
				identityChanged = true
				finish.NativeError = "native session identity changed"
				if finish.State == "SUCCEEDED" {
					finish.State = "FAILED"
				}
			} else if err != nil {
				return err
			}
		}
		err := tx.FinishTurn(ctx, finish)
		if errors.Is(err, store.ErrStale) {
			return conflict("turn is not running")
		}
		if err != nil {
			return err
		}
		if err := s.recordReport(ctx, tx, turnID, r.Usage); err != nil {
			return err
		}
		if err := tx.RevokeTurnToken(ctx, turnID, now); err != nil {
			return err
		}
		// A failed turn without a confirmed session may never have created one, or
		// the native session expired. A stopped resumed turn keeps its session, and
		// so does a resumed turn whose harness never started.
		unconfirmed := r.NativeSessionID == "" && !o.HarnessNotStarted &&
			(state == "FAILED" || state == "INTERRUPTED" && !o.Resumed)
		if identityChanged || unconfirmed {
			return tx.FailTurnSession(ctx, turnID, now)
		}
		return nil
	})
	return s.translate(ctx, "finish turn", err)
}

// RecoverInterrupted resolves runs left behind by a stopped application
// before MCP starts serving requests.
func (s *Service) RecoverInterrupted(ctx context.Context) (int, error) {
	var count int64
	err := s.tx(ctx, func(tx store.Coordination) error {
		now := s.now()
		if err := tx.RevokeInterruptedTokens(ctx, now); err != nil {
			return err
		}
		var err error
		count, err = tx.InterruptRunningTurns(ctx, now)
		return err
	})
	return int(count), s.translate(ctx, "recover interrupted turns", err)
}

// Authenticate resolves a live per-turn token to a scoped principal.
func (s *Service) Authenticate(ctx context.Context, token string) (Principal, error) {
	if strings.HasPrefix(token, sessionTokenPrefix) && len(token) <= 128 {
		return s.authenticateSession(ctx, token)
	}
	if !strings.HasPrefix(token, tokenPrefix) || len(token) > 128 {
		return Principal{}, erp.Unauthenticated
	}
	p, expires, err := s.store.FindTurnToken(ctx, sha256Hex(token))
	if errors.Is(err, store.ErrMissing) {
		return Principal{}, erp.Unauthenticated
	}
	if err != nil {
		return Principal{}, s.translate(ctx, "authenticate turn", err)
	}
	if !s.now().Before(expires) {
		return Principal{}, erp.Unauthenticated
	}
	return p, nil
}

const (
	tokenPrefix = "aet_"
	// sessionTokenPrefix marks a process credential. It is held in memory only
	// and means "whichever turn of this session is running now".
	sessionTokenPrefix = "aes_"
)

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate turn token: %w", err)
	}
	return tokenPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func newUUID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate Claude session identifier: %w", err)
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

// SessionCredential returns the process credential of a session, creating it on
// first use. A native process that outlives its turn is launched with it once.
// It authenticates only while the session has a running turn, and then as that
// turn: between turns every call is refused, so a kept-alive process holds no
// standing authority. It exists in memory only, so it dies with the application,
// and a restarted application starts a new process with a new credential.
func (s *Service) SessionCredential(sessionID string) (string, error) {
	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	for digest, id := range s.credentials {
		if id == sessionID {
			if token, ok := s.credentialTokens[digest]; ok {
				return token, nil
			}
		}
	}
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate session credential: %w", err)
	}
	token := sessionTokenPrefix + base64.RawURLEncoding.EncodeToString(b)
	if s.credentials == nil {
		s.credentials, s.credentialTokens = map[string]string{}, map[string]string{}
	}
	digest := sha256Hex(token)
	s.credentials[digest], s.credentialTokens[digest] = sessionID, token
	return token, nil
}

// ReleaseSessionCredential revokes a session's process credential.
func (s *Service) ReleaseSessionCredential(sessionID string) {
	s.credentialsMu.Lock()
	defer s.credentialsMu.Unlock()
	for digest, id := range s.credentials {
		if id == sessionID {
			delete(s.credentials, digest)
			delete(s.credentialTokens, digest)
		}
	}
}

func (s *Service) authenticateSession(ctx context.Context, token string) (Principal, error) {
	s.credentialsMu.Lock()
	sessionID, ok := s.credentials[sha256Hex(token)]
	s.credentialsMu.Unlock()
	if !ok {
		return Principal{}, erp.Unauthenticated
	}
	p, expires, err := s.store.FindSessionTurn(ctx, sessionID)
	if errors.Is(err, store.ErrMissing) {
		return Principal{}, erp.Unauthenticated
	}
	if err != nil {
		return Principal{}, s.translate(ctx, "authenticate session", err)
	}
	if !s.now().Before(expires) {
		return Principal{}, erp.Unauthenticated
	}
	return p, nil
}
