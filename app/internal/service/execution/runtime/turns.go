package runtime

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
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	"github.com/anvh2/agentic-engineering/app/internal/store"
)

// MaxTurnDuration bounds a token's lifetime even if a turn is never finished.
const MaxTurnDuration = 4 * time.Hour

// BeginTurn records the intent to run a turn before any process starts,
// creating the participant's session if it has none, and mints the turn's
// credential. It fails with ErrConflict while another turn of the same
// session runs.
//
// instructions is used only when a new session is created; the caller builds
// it from knowledge (see BuildBootstrap) and the runtime stores it with its digest.
func (s *Service) BeginTurn(ctx context.Context, participantID string, trigger runtimeapi.Trigger, prompt, instructions string, bin agent.Binary, binding ...runtimemodel.RunBinding) (runtimeapi.TurnLease, error) {
	if strings.TrimSpace(prompt) == "" {
		return runtimeapi.TurnLease{}, erp.Invalidf("prompt is required")
	}
	token, err := newToken()
	if err != nil {
		return runtimeapi.TurnLease{}, err
	}
	var l runtimeapi.TurnLease
	err = s.tx(ctx, func(tx store.Tx) error {
		p, err := tx.FindTurnParticipant(ctx, participantID)
		if err != nil {
			return err
		}
		l.ObjectiveID, l.Username, l.Agent, l.Workdir = p.ObjectiveID, p.Username, agent.Kind(p.Provider), p.Workdir
		if p.Status != "ACTIVE" {
			return erp.Conflictf("objective is %s", p.Status)
		}
		now := s.now()
		session, err := tx.FindActiveSession(ctx, participantID)
		if err == nil && len(binding) > 0 && sessionStale(session, p, runtimeapi.SessionLaunch{
			Binary:       bin,
			Fingerprint:  binding[0].LaunchFingerprint,
			Instructions: instructions,
		}) {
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
		l.TurnID, err = ident.New("trn")
		if err != nil {
			return err
		}
		turn := runtimemodel.TurnStart{
			ID:        l.TurnID,
			SessionID: l.SessionID,
			Trigger:   string(trigger),
			Prompt:    prompt,
			StartedAt: now,
		}
		err = tx.InsertTurn(ctx, turn)
		if errors.Is(err, store.ErrTurnRunning) {
			return erp.Conflictf("a turn is already running for %s", l.Username)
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
		return nil
	})
	if err != nil {
		return runtimeapi.TurnLease{}, s.translate(ctx, "begin turn", err)
	}
	// The credential exists only after the turn is durable, so a retried
	// transaction never leaves one behind.
	s.credentials.issue(l.TurnID, ident.SHA256(token), s.now().Add(MaxTurnDuration))
	l.Token = token
	return l, nil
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
func sessionStale(session runtimemodel.TurnSession, p runtimemodel.TurnParticipant, launch runtimeapi.SessionLaunch) bool {
	return session.NativeID == "" || session.BinaryPath != launch.Binary.Path || session.BinaryVersion != launch.Binary.Version ||
		session.Workdir != p.Workdir ||
		cmp.Or(session.LaunchFingerprint, agent.LaunchNative) != cmp.Or(launch.Fingerprint, agent.LaunchNative) ||
		(launch.Instructions != "" && session.Instructions != launch.Instructions)
}

// ResumesSession reports whether the participant's next issue turn with launch
// will resume its native session, by the rule BeginTurn applies. A caller uses
// it to send a delta that relies on the session's memory only when that memory
// exists.
func (s *Service) ResumesSession(ctx context.Context, participantID string, launch runtimeapi.SessionLaunch) (bool, error) {
	var resumes bool
	err := s.tx(ctx, func(tx store.Tx) error {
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

func newSession(participantID string, lease runtimeapi.TurnLease, instructions string, binary agent.Binary, now time.Time) (runtimemodel.TurnSession, error) {
	id, err := ident.New("ses")
	if err != nil {
		return runtimemodel.TurnSession{}, err
	}
	session := runtimemodel.TurnSession{
		ID:                 id,
		ParticipantID:      participantID,
		BinaryPath:         binary.Path,
		BinaryVersion:      binary.Version,
		Workdir:            lease.Workdir,
		Instructions:       instructions,
		InstructionsDigest: ident.SHA256(instructions),
		CreatedAt:          now,
	}
	if lease.Agent == agent.Claude {
		session.NativeID, err = newUUID()
	}
	return session, err
}

// RequireLiveTurn checks scope, revocation and expiration on the same
// connection as the protected operation.
func (s *Service) RequireLiveTurn(ctx context.Context, tx store.Tx, p runtimemodel.Principal) error {
	expires, issued := s.credentials.expiration(p.TurnID)
	if !issued || !s.now().Before(expires) {
		return erp.Unauthenticated
	}
	err := tx.FindLiveTurn(ctx, p)
	if errors.Is(err, store.ErrMissing) {
		return erp.Unauthenticated
	}
	return err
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

func recordNativeSessionID(ctx context.Context, tx store.Tx, turnID, nativeID string) error {
	err := tx.UpdateNativeSession(ctx, turnID, nativeID)
	if errors.Is(err, store.ErrStale) {
		return erp.Conflictf("session already has a different native id or the turn is not running")
	}
	return err
}

// FinishTurn records a turn's terminal state and usage and revokes its
// credential. Usage rows are idempotent per turn, provider and model.
func (s *Service) FinishTurn(ctx context.Context, turnID string, o runtimeapi.TurnOutcome) error {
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
	if agent.RuntimeVerdict(r.NativeError) {
		nativeErr = r.NativeError
	}
	now := s.now()
	finish := runtimemodel.TurnFinish{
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
	err := s.tx(ctx, func(tx store.Tx) error {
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
			return erp.Conflictf("turn is not running")
		}
		if err != nil {
			return err
		}
		if err := s.usage.Report(ctx, tx, turnID, r.Usage, now); err != nil {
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
	if err == nil {
		s.credentials.revoke(turnID)
	}
	return s.translate(ctx, "finish turn", err)
}

// RecordLostTurnUsage stores the usage of a turn the application lost, read
// afterwards from the harness's own record; see UsageLedger.
func (s *Service) RecordLostTurnUsage(ctx context.Context, turnID string, report []agent.Usage) error {
	now := s.now()
	err := s.tx(ctx, func(tx store.Tx) error {
		return s.usage.Lost(ctx, tx, turnID, report, now)
	})
	return s.translate(ctx, "record lost turn usage", err)
}

// RecoverInterrupted resolves runs left behind by a stopped application
// before MCP starts serving requests.
func (s *Service) RecoverInterrupted(ctx context.Context) (int, error) {
	var count int64
	err := s.tx(ctx, func(tx store.Tx) error {
		var err error
		count, err = tx.InterruptRunningTurns(ctx, s.now())
		return err
	})
	return int(count), s.translate(ctx, "recover interrupted turns", err)
}

// Authenticate resolves a live per-turn token to a scoped principal.
func (s *Service) Authenticate(ctx context.Context, token string) (runtimemodel.Principal, error) {
	if !strings.HasPrefix(token, tokenPrefix) || len(token) > 128 {
		return runtimemodel.Principal{}, erp.Unauthenticated
	}
	issued, ok := s.credentials.lookup(ident.SHA256(token))
	if !ok || !s.now().Before(issued.expires) {
		return runtimemodel.Principal{}, erp.Unauthenticated
	}
	p, err := s.store.FindTurnPrincipal(ctx, issued.turnID)
	if errors.Is(err, store.ErrMissing) {
		return runtimemodel.Principal{}, erp.Unauthenticated
	}
	if err != nil {
		return runtimemodel.Principal{}, s.translate(ctx, "authenticate turn", err)
	}
	return p, nil
}

const tokenPrefix = "aet_"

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
