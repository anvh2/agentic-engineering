package runtime

import (
	"cmp"
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	memoryapi "github.com/anvh2/agentic-engineering/app/api/memory"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/ident"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

const (
	MaxTurnDuration = 4 * time.Hour
	tokenPrefix     = "aet_"
)

func (s *service) BeginTurn(ctx context.Context, input exemodels.BeginTurnInput) (exemodels.TurnLease, error) {
	logger := s.log.WithName("Runtime.BeginTurn")
	if strings.TrimSpace(input.Prompt) == "" {
		return exemodels.TurnLease{}, erp.Invalidf("prompt is required")
	}
	token, err := newToken()
	if err != nil {
		logger.Error(err, "newToken")
		return exemodels.TurnLease{}, erp.Internal
	}
	participant, err := s.store.Participant(ctx, input.ParticipantID)
	if errors.Is(err, store.ErrMissing) {
		return exemodels.TurnLease{}, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Participant")
		return exemodels.TurnLease{}, erp.Internal
	}
	lease := exemodels.TurnLease{
		ExecutionID: participant.ExecutionID,
		Username:    participant.Username,
		Harness:     participant.Harness,
		Workdir:     participant.Workdir,
	}
	instructions := participant.Metadata.ContextText
	session, err := s.store.ActiveSession(ctx, input.ParticipantID)
	reuse := err == nil
	if err != nil && !errors.Is(err, store.ErrMissing) {
		logger.Error(err, "Store.ActiveSession")
		return exemodels.TurnLease{}, erp.Internal
	}
	if reuse {
		stale, staleErr := s.stale(ctx, session, participant, exemodels.SessionLaunch{Binary: input.Binary, Fingerprint: input.LaunchFingerprint})
		if staleErr != nil {
			return exemodels.TurnLease{}, staleErr
		}
		reuse = !stale
	}
	if session.ID != 0 && !reuse {
		err = s.store.RetireIdleSession(ctx, session.ID)
		if errors.Is(err, store.ErrStale) {
			return exemodels.TurnLease{}, erp.Conflictf("a turn is already running for %s", participant.Username)
		}
		if err != nil {
			logger.Error(err, "Store.RetireIdleSession")
			return exemodels.TurnLease{}, erp.Internal
		}
	}
	if reuse {
		lease.SessionID, lease.NativeSessionID, lease.SessionInstructions = session.ID, session.NativeSessionID, instructions
	}
	if !reuse {
		fresh := models.ExecutionSession{
			ParticipantID: input.ParticipantID,
			Workdir:       participant.Workdir,
			Metadata:      models.SessionMetadata{BinaryPath: input.Binary.Path, BinaryVersion: input.Binary.Version},
		}
		if participant.Harness == models.HarnessClaude {
			fresh.NativeSessionID, err = newUUID()
			if err != nil {
				logger.Error(err, "newUUID")
				return exemodels.TurnLease{}, erp.Internal
			}
		}
		lease.SessionID, err = s.store.CreateSession(ctx, fresh)
		if err != nil {
			logger.Error(err, "Store.CreateSession")
			return exemodels.TurnLease{}, erp.Internal
		}
		lease.NativeSessionID, lease.NewSession, lease.Instructions = fresh.NativeSessionID, true, instructions
	}
	turn := models.ExecutionTurn{
		SessionID: lease.SessionID,
		AttemptID: input.AttemptID,
		Trigger:   input.Trigger,
		Prompt:    input.Prompt,
		Metadata: models.TurnMetadata{Launch: models.TurnLaunch{
			Model:          input.Model,
			Effort:         input.Effort,
			AssignedGroups: input.AssignedGroups,
			LaunchProfile:  input.LaunchFingerprint,
			BinaryVersion:  input.Binary.Version,
		}},
	}
	lease.TurnID, err = s.store.StartTurn(ctx, turn)
	if err != nil && lease.NewSession {
		// Do not leave behind an active session that never ran a turn.
		if retireErr := s.store.RetireIdleSession(ctx, lease.SessionID); retireErr != nil {
			logger.Error(retireErr, "Store.RetireIdleSession", "session_id", lease.SessionID)
		}
	}
	if errors.Is(err, store.ErrTurnRunning) {
		return exemodels.TurnLease{}, erp.Conflictf("a turn is already running for %s", participant.Username)
	}
	if errors.Is(err, store.ErrStale) {
		return exemodels.TurnLease{}, erp.Conflictf("the execution is not running")
	}
	if err != nil {
		logger.Error(err, "Store.StartTurn")
		return exemodels.TurnLease{}, erp.Internal
	}
	s.credentials.issue(lease.TurnID, ident.SHA256(token), time.Now().UTC().Add(MaxTurnDuration))
	lease.Token = token
	return lease, nil
}

func (s *service) ResumesSession(ctx context.Context, participantID int64, launch exemodels.SessionLaunch) (bool, error) {
	logger := s.log.WithName("Runtime.ResumesSession")
	participant, err := s.store.Participant(ctx, participantID)
	if errors.Is(err, store.ErrMissing) {
		return false, erp.NotFound
	}
	if err != nil {
		logger.Error(err, "Store.Participant")
		return false, erp.Internal
	}
	session, err := s.store.ActiveSession(ctx, participantID)
	if errors.Is(err, store.ErrMissing) {
		return false, nil
	}
	if err != nil {
		logger.Error(err, "Store.ActiveSession")
		return false, erp.Internal
	}
	stale, err := s.stale(ctx, session, participant, launch)
	return !stale, err
}

// stale reports whether a session cannot go on under the launch. Its worktree
// and its launch fingerprint must be the same: the fingerprint carries the
// isolation set, the exclusions and the profile the session started under. The
// harness may have been updated or moved since, as long as the release it is
// at now reads the sessions of the one that wrote this last. A launch that
// names a harness must name the participant's; one that names no binary keeps
// the rule it had before harness kinds were compared.
func (s *service) stale(ctx context.Context, session models.ExecutionSession, participant models.ExecutionParticipant, launch exemodels.SessionLaunch) (bool, error) {
	logger := s.log.WithName("Runtime.stale")
	previous, version := session.Metadata.LaunchProfile, session.Metadata.BinaryVersion
	latest, err := s.store.LatestTurn(ctx, session.ID)
	if err != nil && !errors.Is(err, store.ErrMissing) {
		logger.Error(err, "Store.LatestTurn")
		return false, erp.Internal
	}
	if err == nil {
		previous, version = latest.Metadata.Launch.LaunchProfile, cmp.Or(latest.Metadata.Launch.BinaryVersion, version)
	}
	// A session that never started a turn was never created by the native CLI,
	// so it cannot be resumed, unless it goes on with an earlier one.
	return errors.Is(err, store.ErrMissing) && session.Metadata.AdoptedFrom == 0 ||
		session.NativeSessionID == "" ||
		launch.Binary.Kind != "" && participant.Harness != models.Harness(launch.Binary.Kind) ||
		!agent.ResumesAcross(version, launch.Binary.Version) ||
		session.Workdir != participant.Workdir ||
		cmp.Or(previous, agent.LaunchNative) != cmp.Or(launch.Fingerprint, agent.LaunchNative), nil
}

// SessionContinues reports whether the native session a participant used last
// can go on under the launch. Its execution may have ended since: that closes
// the record and leaves the harness's session as it was. A failed session
// never continues.
func (s *service) SessionContinues(ctx context.Context, participantID int64, launch exemodels.SessionLaunch) (bool, error) {
	logger := s.log.WithName("Runtime.SessionContinues").WithValues("participant_id", participantID)
	participant, err := s.store.Participant(ctx, participantID)
	if errors.Is(err, store.ErrMissing) {
		return false, nil
	}
	if err != nil {
		logger.Error(err, "Store.Participant")
		return false, erp.Internal
	}
	session, err := s.store.LatestSession(ctx, participantID)
	if errors.Is(err, store.ErrMissing) || err == nil && session.Status == models.SessionStatusFailed {
		return false, nil
	}
	if err != nil {
		logger.Error(err, "Store.LatestSession")
		return false, erp.Internal
	}
	stale, err := s.stale(ctx, session, participant, launch)
	return !stale, err
}

// AdoptSession lets a participant go on with the native session that the same
// agent used in an earlier execution. It does nothing when the participant
// already had a session of its own, or when there is nothing to adopt.
func (s *service) AdoptSession(ctx context.Context, from, to int64) error {
	logger := s.log.WithName("Runtime.AdoptSession").WithValues("from", from, "to", to)
	if _, err := s.store.LatestSession(ctx, to); !errors.Is(err, store.ErrMissing) {
		if err != nil {
			logger.Error(err, "Store.LatestSession")
			return erp.Internal
		}
		return nil
	}
	session, err := s.store.LatestSession(ctx, from)
	if errors.Is(err, store.ErrMissing) || err == nil && (session.Status == models.SessionStatusFailed || session.NativeSessionID == "") {
		return nil
	}
	if err != nil {
		logger.Error(err, "Store.LatestSession")
		return erp.Internal
	}
	adopted := models.SessionMetadata{
		BinaryPath:    session.Metadata.BinaryPath,
		BinaryVersion: session.Metadata.BinaryVersion,
		LaunchProfile: session.Metadata.LaunchProfile,
		AdoptedFrom:   session.ID,
	}
	latest, err := s.store.LatestTurn(ctx, session.ID)
	if err != nil && !errors.Is(err, store.ErrMissing) {
		logger.Error(err, "Store.LatestTurn")
		return erp.Internal
	}
	if err == nil {
		adopted.LaunchProfile = latest.Metadata.Launch.LaunchProfile
		adopted.BinaryVersion = cmp.Or(latest.Metadata.Launch.BinaryVersion, adopted.BinaryVersion)
	}
	if err != nil && session.Metadata.AdoptedFrom == 0 {
		return nil // it never ran a turn, so the harness never created it
	}
	_, err = s.store.CreateSession(ctx, models.ExecutionSession{
		ParticipantID:   to,
		NativeSessionID: session.NativeSessionID,
		Workdir:         session.Workdir,
		Metadata:        adopted,
	})
	if err != nil {
		logger.Error(err, "Store.CreateSession")
		return erp.Internal
	}
	return nil
}

func (s *service) RecordNativeSession(ctx context.Context, turnID int64, nativeID string) error {
	logger := s.log.WithName("Runtime.RecordNativeSession")
	if nativeID == "" {
		return nil
	}
	err := s.store.SetNativeSession(ctx, turnID, nativeID)
	if errors.Is(err, store.ErrStale) {
		return erp.Conflictf("session already has a different native id or the turn is not running")
	}
	if err != nil {
		logger.Error(err, "Store.SetNativeSession")
		return erp.Internal
	}
	return nil
}

func (s *service) FinishTurn(ctx context.Context, turnID int64, outcome exemodels.TurnOutcome) error {
	logger := s.log.WithName("Runtime.FinishTurn")
	result := outcome.Result
	if done, ok := s.committed.Load(turnID); ok {
		// An earlier call stored the terminal state and then failed, so only
		// the steps after it are redone. Usage rows are unique per turn,
		// harness and model, so reporting again cannot count twice.
		return s.afterFinish(ctx, turnID, result.Usage, nil, done.(committedTurn))
	}
	status := models.TurnStatusSucceeded
	if outcome.StartErr != nil || result.NativeError != "" || result.ExitCode != 0 {
		status = models.TurnStatusFailed
	}
	if result.Interrupted {
		status = models.TurnStatusInterrupted
	}
	nativeError := ""
	if outcome.StartErr != nil || result.NativeError != "" {
		nativeError = "native turn failed; see local evidence"
	}
	if agent.RuntimeVerdict(result.NativeError) {
		nativeError = result.NativeError
	}
	identityChanged := false
	if result.NativeSessionID != "" {
		err := s.store.SetNativeSession(ctx, turnID, result.NativeSessionID)
		if errors.Is(err, store.ErrStale) {
			identityChanged, nativeError = true, "native session identity changed"
			if status == models.TurnStatusSucceeded {
				status = models.TurnStatusFailed
			}
		}
		if err != nil && !errors.Is(err, store.ErrStale) {
			logger.Error(err, "Store.SetNativeSession")
			return erp.Internal
		}
	}
	// Usage is written before the turn is finished: a turn only leaves RUNNING
	// with its usage recorded, so a crash in between leaves a RUNNING turn that
	// startup recovery interrupts and reconciles. Usage rows are unique per turn,
	// harness and model, so recovery can never count them twice.
	reportErr := s.usage.Report(ctx, turnID, result.Usage)
	if reportErr != nil {
		logger.Error(reportErr, "Usage.Report")
	}
	exitCode := result.ExitCode
	var taken *models.TurnContext
	if turn := s.credentials.context(turnID); turn != nil {
		taken = turn.Record()
	}
	err := s.store.FinishTurn(ctx, models.ExecutionTurn{
		ID:        turnID,
		Status:    status,
		FinalText: result.FinalText,
		Metadata: models.TurnMetadata{
			ExitCode:         &exitCode,
			ToolFailures:     result.ToolFailures,
			LogPath:          outcome.LogPath,
			LogChecksum:      outcome.LogSHA256,
			NativeError:      nativeError,
			CommandTelemetry: result.CommandTelemetry,
			Context:          taken,
		},
	})
	if errors.Is(err, store.ErrStale) {
		return erp.Conflictf("turn is not running")
	}
	if err != nil {
		logger.Error(err, "Store.FinishTurn")
		return erp.Internal
	}
	s.credentials.revoke(turnID)
	unconfirmed := result.NativeSessionID == "" && !outcome.HarnessNotStarted &&
		(status == models.TurnStatusFailed || status == models.TurnStatusInterrupted && !outcome.Resumed)
	return s.afterFinish(ctx, turnID, result.Usage, reportErr, committedTurn{failSession: identityChanged || unconfirmed || result.SessionMissing})
}

// afterFinish runs the steps that follow a stored terminal state. When one of
// them fails, the turn is remembered so the caller's retry redoes only these
// steps instead of meeting a turn that is no longer running.
func (s *service) afterFinish(ctx context.Context, turnID int64, usage []agent.Usage,
	reportErr error, done committedTurn) (err error) {
	logger := s.log.WithName("Runtime.FinishTurn")
	defer func() {
		if err != nil {
			s.committed.Store(turnID, done)
		} else {
			s.committed.Delete(turnID)
		}
	}()
	if _, retry := s.committed.Load(turnID); retry && done.usagePending {
		done.usageRetries++
		reportErr = s.usage.Report(ctx, turnID, usage)
		if reportErr != nil {
			logger.Error(reportErr, "Usage.Report", "retry", done.usageRetries)
		}
		if reportErr != nil && done.usageRetries >= maxUsageRetries {
			logger.Info("leaving the turn without usage after repeated report failures", "turn_id", turnID)
			reportErr = nil
		}
	}
	done.usagePending = reportErr != nil
	if done.failSession {
		err := s.store.FailSession(ctx, turnID)
		if err != nil && !errors.Is(err, store.ErrStale) {
			logger.Error(err, "Store.FailSession")
			return erp.Internal
		}
	}
	if reportErr != nil {
		return erp.Internal
	}
	return nil
}

func (s *service) RecordLostTurnUsage(ctx context.Context, turnID int64, report []agent.Usage) error {
	logger := s.log.WithName("Runtime.RecordLostTurnUsage")
	err := s.usage.Lost(ctx, turnID, report)
	if err != nil {
		logger.Error(err, "Usage.Lost")
		return erp.Internal
	}
	return nil
}

func (s *service) RecoverInterrupted(ctx context.Context) (int, error) {
	logger := s.log.WithName("Runtime.RecoverInterrupted")
	count, err := s.store.InterruptRunningTurns(ctx)
	if err != nil {
		logger.Error(err, "Store.InterruptRunningTurns")
		return 0, erp.Internal
	}
	return int(count), nil
}

func (s *service) Authenticate(ctx context.Context, token string) (executionapi.Principal, error) {
	logger := s.log.WithName("Runtime.Authenticate")
	if !strings.HasPrefix(token, tokenPrefix) || len(token) > 128 {
		return executionapi.Principal{}, erp.Unauthenticated
	}
	issued, ok := s.credentials.lookup(ident.SHA256(token))
	if !ok || !time.Now().UTC().Before(issued.expires) {
		return executionapi.Principal{}, erp.Unauthenticated
	}
	principal, err := s.store.LiveTurn(ctx, issued.turnID)
	if errors.Is(err, store.ErrMissing) {
		return executionapi.Principal{}, erp.Unauthenticated
	}
	if err != nil {
		logger.Error(err, "Store.LiveTurn")
		return executionapi.Principal{}, erp.Internal
	}
	return principal, nil
}

func (s *service) Context(ctx context.Context, principal executionapi.Principal) (memoryapi.Access, error) {
	logger := s.log.WithName("Runtime.Context").WithValues("turn_id", principal.TurnID)
	if turn := s.credentials.context(principal.TurnID); turn != nil {
		return turn, nil
	}
	execution, err := s.store.Execution(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Execution")
		return nil, erp.Internal
	}
	turn := s.credentials.openContext(principal.TurnID, s.memory.Execution(principal.ProjectID, execution.IssueID, execution.Metadata.Request.Context))
	if turn == nil {
		return nil, erp.Unauthenticated // the turn ended meanwhile
	}
	return turn, nil
}

func (s *service) Objective(ctx context.Context, principal executionapi.Principal) (executionapi.ObjectiveView, error) {
	logger := s.log.WithName("Runtime.Objective").WithValues("turn_id", principal.TurnID)
	_, err := s.store.LiveTurn(ctx, principal.TurnID)
	if errors.Is(err, store.ErrMissing) {
		return executionapi.ObjectiveView{}, erp.Unauthenticated
	}
	if err != nil {
		logger.Error(err, "Store.LiveTurn")
		return executionapi.ObjectiveView{}, erp.Internal
	}
	execution, err := s.store.Execution(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Execution")
		return executionapi.ObjectiveView{}, erp.Internal
	}
	issue, err := s.store.Issue(ctx, execution.IssueID)
	if err != nil {
		logger.Error(err, "Store.Issue")
		return executionapi.ObjectiveView{}, erp.Internal
	}
	participants, err := s.store.Participants(ctx, principal.ExecutionID)
	if err != nil {
		logger.Error(err, "Store.Participants")
		return executionapi.ObjectiveView{}, erp.Internal
	}
	view := executionapi.ObjectiveView{
		Key:          issue.Key,
		Title:        issue.Title,
		Description:  issue.Description,
		Phase:        execution.Phase,
		Participants: make([]executionapi.ObjectiveMember, 0, len(participants)),
	}
	for _, participant := range participants {
		member := executionapi.ObjectiveMember{
			Username: participant.Username,
			AgentID:  participant.AgentID,
			Name:     participant.Metadata.AgentName,
			Role:     participant.Metadata.Role,
			Harness:  participant.Harness,
			Duty:     participant.Duty,
		}
		if participant.ID == principal.ParticipantID {
			view.You = member
		}
		view.Participants = append(view.Participants, member)
	}
	return view, nil
}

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
