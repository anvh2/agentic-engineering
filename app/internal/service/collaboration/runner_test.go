package collaboration_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/testsupport/coretest"
	"github.com/anvh2/agentic-engineering/app/internal/testsupport/turntest"
)

func TestTurnEvidenceDurabilityAndSessionContinuity(t *testing.T) {
	ctx := context.Background()
	service := coretest.New(t).Service
	r, participant := turntest.New(t, service, "http://127.0.0.1:1/mcp", &turntest.Adapter{KindValue: agent.Claude})
	binary := agent.Binary{Kind: agent.Claude, Path: "/bin/true", Version: "fixture"}
	first, err := r.RunTurn(ctx, turntest.Request(participant, "first", "approved bootstrap", binary))
	if err != nil || first.State != "succeeded" || first.EvidencePath == "" || first.EvidenceSHA256 == "" {
		t.Fatalf("first turn: %+v %v", first, err)
	}
	bytes, err := os.ReadFile(first.EvidencePath)
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(bytes)
	if hex.EncodeToString(hash[:]) != first.EvidenceSHA256 {
		t.Fatal("persisted event bytes do not match SHA-256 evidence")
	}
	second, err := r.RunTurn(ctx, turntest.Request(participant, "second", "should not reinject", binary))
	if err != nil || second.State != "succeeded" || second.SessionID != first.SessionID ||
		second.NativeSessionID != first.NativeSessionID {
		t.Fatalf("resume continuity: %+v %+v %v", first, second, err)
	}
}

func TestCancellationRevokesTurn(t *testing.T) {
	ctx := context.Background()
	service := coretest.New(t).Service
	probe := &turntest.Adapter{
		KindValue: agent.Codex,
		Started:   make(chan agent.TurnSpec, 1),
		Release:   make(chan struct{}),
	}
	r, participant := turntest.New(t, service, "http://127.0.0.1:1/mcp", probe)
	type outcome struct {
		report collaboration.TurnReport
		err    error
	}
	finished := make(chan outcome, 1)
	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		report, err := r.RunTurn(turnCtx, turntest.Request(participant, "cancel me", "bootstrap",
			agent.Binary{Kind: agent.Codex, Path: "/bin/true"}))
		finished <- outcome{report: report, err: err}
	}()
	var spec agent.TurnSpec
	select {
	case spec = <-probe.Started:
	case <-time.After(3 * time.Second):
		t.Fatal("turn did not start")
	}
	cancel()
	select {
	case result := <-finished:
		if result.err != nil || result.report.State != "interrupted" {
			t.Fatalf("cancelled turn was not interrupted: %+v %v", result.report, result.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not finish")
	}
	if _, err := service.Authenticate(ctx, spec.Token); !errors.Is(err, core.ErrUnauthenticated) {
		t.Fatalf("cancelled credential remains valid: %v", err)
	}
}
