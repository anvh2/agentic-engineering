package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
)

type CodexAdapter struct{}

func (CodexAdapter) Kind() Kind { return Codex }

func (CodexAdapter) Run(ctx context.Context, spec TurnSpec, emit func(Event)) (result TurnResult, err error) {
	args, err := CodexArgs(spec)
	if err != nil {
		return TurnResult{}, fmt.Errorf("prepare codex turn: %w", err)
	}
	leaseFiles := append([]*os.File(nil), spec.LeaseFiles...)
	env := map[string]string{TokenEnv: spec.Token}
	stream := &codexStream{
		token:   spec.Token,
		emit:    emit,
		homes:   CodexHomes(env["CODEX_HOME"]),
		started: time.Now(),
	}
	process := ProcessSpec{
		LeaseFiles: leaseFiles,
		Path:       spec.Binary.Path,
		Args:       args,
		Env:        TurnEnv(spec, env),
		Dir:        spec.Workdir,
		Stdin:      []byte(spec.Prompt),
		OnLine:     stream.line,
		Finished:   func() bool { return stream.completed },
	}
	outcome, err := RunProcess(ctx, process)
	if err != nil && ctx.Err() != nil {
		stream.result.Interrupted = true
		stream.reconcileCommands(turnScope{Interrupted: true, Started: stream.started})
		return stream.result, nil
	}
	if err != nil {
		return stream.result, fmt.Errorf("run codex: %w", err)
	}
	result, err = stream.finish(outcome.ExitCode, outcome.Interrupted, nil)
	if err != nil || outcome.ExitCode != 0 || result.NativeError != "" {
		result.Stderr = outcome.StderrTail
	}
	if err == nil || result.Interrupted || result.ExitCode != 0 || result.NativeError != "" {
		return result, nil
	}
	if errors.Is(ctx.Err(), context.Canceled) {
		result.Interrupted = true
		return result, nil
	}
	return result, fmt.Errorf("verify codex completion: %w", err)
}
