// Package turntest provides a synthetic native adapter without inference.
package turntest

import (
	"context"
	"encoding/json"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

type Adapter struct {
	KindValue agent.Kind
	Started   chan agent.TurnSpec
	Release   chan struct{}
}

func (a *Adapter) Kind() agent.Kind { return a.KindValue }

func (a *Adapter) Run(ctx context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	if a.Started != nil {
		a.Started <- spec
	}
	if a.Release != nil {
		select {
		case <-ctx.Done():
			return agent.TurnResult{Interrupted: true}, nil
		case <-a.Release:
		}
	}
	emit(agent.Event{Seq: 1, Type: "synthetic", Raw: json.RawMessage(`{"type":"synthetic","ok":true}`)})
	native := spec.NativeSessionID
	if native == "" {
		native = spec.NewSessionID
	}
	if native == "" {
		native = "codex-synthetic-id"
	}
	return agent.TurnResult{NativeSessionID: native, FinalText: "Test evidence", ExitCode: 0}, nil
}
