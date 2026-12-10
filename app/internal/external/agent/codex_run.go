package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

// CodexAdapter executes one Codex CLI turn with the native session, workspace
// sandbox, and all existing user configuration intact.
type CodexAdapter struct{}

func (CodexAdapter) Kind() Kind { return Codex }

func (CodexAdapter) Run(ctx context.Context, spec TurnSpec, emit func(Event)) (result TurnResult, err error) {
	args, err := CodexArgs(spec)
	if err != nil {
		return TurnResult{}, fmt.Errorf("prepare codex turn: %w", err)
	}
	leaseFiles := append([]*os.File(nil), spec.LeaseFiles...)
	env := map[string]string{TokenEnv: spec.Token}
	telemetryDegraded := ""
	defer func() {
		if telemetryDegraded != "" {
			result.TelemetryDegraded = telemetryDegraded
		}
	}()
	if spec.CodexTelemetry != nil {
		target := spec.CodexTelemetry
		profile, lease, cleanup, stageErr := StageLeasedCodexTelemetryProfile(target.Home, target.Config, target.Token)
		if stageErr != nil {
			// Optional observability: run the turn without it. Nothing was
			// staged, so there is nothing to clean up or hand to the child.
			telemetryDegraded = TelemetryProfileUnavailable
		} else {
			defer func() {
				// A profile that cannot be removed is a leaked credential-bearing
				// file; report it as degraded, never fail the finished turn.
				// Guarded orphan recovery owns what is left behind.
				if cleanupErr := cleanup(); cleanupErr != nil {
					telemetryDegraded = TelemetryCleanupFailed
				}
			}()
			args = append([]string{"--profile", profile}, args...)
			leaseFiles = append(leaseFiles, lease)
			env["CODEX_HOME"] = target.Home
		}
	}
	stream := &codexStream{token: spec.Token, emit: emit, homes: CodexHomes(env["CODEX_HOME"]), started: time.Now()}
	outcome, err := RunProcess(ctx, ProcessSpec{
		LeaseFiles: leaseFiles,
		Path:       spec.Binary.Path,
		Args:       args,
		Env:        TurnEnv(spec, env),
		Dir:        spec.Workdir,
		Stdin:      []byte(spec.Prompt),
		OnLine:     stream.line,
		Finished:   func() bool { return stream.completed },
	})
	if err != nil {
		// An unusable stream must not pass validation. Cancellation is still
		// classified as interrupted when the launcher returned after SIGINT.
		if ctx.Err() != nil {
			stream.result.Interrupted = true
			stream.reconcileCommands(turnScope{Interrupted: true, Started: stream.started})
			return stream.result, nil
		}
		return stream.result, fmt.Errorf("run codex: %w", err)
	}
	result, err = stream.finish(outcome.ExitCode, outcome.Interrupted, nil)
	if err != nil {
		// Interrupted and provider-reported failures are durable outcomes.
		if result.Interrupted || result.ExitCode != 0 || result.NativeError != "" {
			return result, nil
		}
		if errors.Is(ctx.Err(), context.Canceled) {
			result.Interrupted = true
			return result, nil
		}
		return result, fmt.Errorf("verify codex completion: %w", err)
	}
	return result, nil
}
