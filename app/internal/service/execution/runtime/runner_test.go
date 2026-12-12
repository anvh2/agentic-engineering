package runtime_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/turntest"
)

func TestTurnEvidenceDurabilityAndSessionContinuity(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	r, participant := turntest.New(t, fixture, "http://127.0.0.1:1/mcp", &turntest.Adapter{KindValue: agent.Claude})
	binary := agent.Binary{Kind: agent.Claude, Path: "/bin/true", Version: "fixture"}
	first, err := r.RunTurn(ctx, turntest.Request(participant, "first", "approved bootstrap", binary))
	if err != nil || first.State != "SUCCEEDED" || first.EvidencePath == "" || first.EvidenceSHA256 == "" {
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
	if err != nil || second.State != "SUCCEEDED" || second.SessionID != first.SessionID ||
		second.NativeSessionID != first.NativeSessionID {
		t.Fatalf("resume continuity: %+v %+v %v", first, second, err)
	}
}

func TestCancellationRevokesTurn(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	service := fixture.Service
	probe := &turntest.Adapter{
		KindValue: agent.Codex,
		Started:   make(chan agent.TurnSpec, 1),
		Release:   make(chan struct{}),
	}
	r, participant := turntest.New(t, fixture, "http://127.0.0.1:1/mcp", probe)
	type outcome struct {
		report runtimeapi.TurnReport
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
		if result.err != nil || result.report.State != "INTERRUPTED" {
			t.Fatalf("cancelled turn was not interrupted: %+v %v", result.report, result.err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not finish")
	}
	if _, err := service.Authenticate(ctx, spec.Token); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("cancelled credential remains valid: %v", err)
	}
}

// scripted answers each turn with the next step and records the specs it got.
type scripted struct {
	steps []func(agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error)
	specs []agent.TurnSpec
}

func (s *scripted) Kind() agent.Kind { return agent.Claude }

func (s *scripted) Run(_ context.Context, spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	s.specs = append(s.specs, spec)
	return s.steps[len(s.specs)-1](spec, emit)
}

func confirmed(spec agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
	native := spec.NativeSessionID
	if native == "" {
		native = spec.NewSessionID
	}
	emit(agent.Event{
		Seq:      1,
		Type:     "system",
		NativeID: native,
		Raw:      []byte(`{"type":"system","subtype":"init"}`),
	})
	return agent.TurnResult{NativeSessionID: native, FinalText: "done"}, nil
}

// A resumed turn that failed before the harness ran (here a spawn failure)
// says nothing about the native session: the next turn resumes it instead of
// starting over. A harness that ran and exited without confirming the session
// (an expired or unknown session) retires it, and the next turn starts a new
// native session with the bootstrap.
func TestSessionSurvivesFailuresBeforeTheHarnessRanButNotRejectedResumes(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	adapter := &scripted{
		steps: []func(agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error){
			confirmed,
			func(agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error) {
				return agent.TurnResult{}, fmt.Errorf("run claude: %w", fmt.Errorf("%w: fork/exec: resource temporarily unavailable", agent.ErrNotStarted))
			},
			confirmed,
			func(_ agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
				emit(agent.Event{Seq: 1, Type: "stderr", Raw: []byte(`{"type":"stderr"}`)})
				return agent.TurnResult{ExitCode: 1}, nil // the harness refused the resume
			},
			confirmed,
			func(agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error) {
				// Started, then lost before writing anything: zero events does not
				// prove the turn never reached the native session.
				return agent.TurnResult{}, errors.New("run claude: stream closed")
			},
			confirmed,
		},
	}
	r, participant := turntest.New(t, fixture, "http://127.0.0.1:1/mcp", adapter)
	binary := agent.Binary{Kind: agent.Claude, Path: "/bin/true", Version: "fixture"}
	run := func(prompt string) runtimeapi.TurnReport {
		report, _ := r.RunTurn(ctx, turntest.Request(participant, prompt, "bootstrap", binary))
		return report
	}
	first := run("first")
	if failed := run("spawn fails"); failed.State != "FAILED" {
		t.Fatalf("spawn failure: %+v", failed)
	}
	resumed := run("after spawn failure")
	if resumed.SessionID != first.SessionID || adapter.specs[2].NativeSessionID != first.NativeSessionID || adapter.specs[2].Instructions != "" {
		t.Fatalf("a failure before the harness ran discarded a resumable session: first=%+v spec=%+v", first, adapter.specs[2])
	}
	if rejected := run("resume rejected"); rejected.State != "FAILED" {
		t.Fatalf("rejected resume: %+v", rejected)
	}
	fresh := run("after rejected resume")
	spec := adapter.specs[4]
	if fresh.SessionID == first.SessionID || spec.NativeSessionID != "" || spec.NewSessionID == "" || spec.Instructions != "bootstrap" {
		t.Fatalf("a rejected resume must start a new native session with the bootstrap: %+v %+v", fresh, spec)
	}
	if lost := run("lost without output"); lost.State != "FAILED" {
		t.Fatalf("silent failure: %+v", lost)
	}
	after := run("after silent failure")
	if spec := adapter.specs[6]; after.SessionID == fresh.SessionID || spec.NativeSessionID != "" || spec.Instructions != "bootstrap" {
		t.Fatalf("zero events without start evidence must not keep the session: %+v %+v", after, spec)
	}
}

// ResumesSession answers by BeginTurn's own rule, so a caller sends a delta
// that relies on the session's memory only when the session will be resumed.
func TestResumesSessionFollowsTheTurnRule(t *testing.T) {
	ctx := context.Background()
	fixture := coretest.New(t)
	service := fixture.Service
	adapter := &scripted{
		steps: []func(agent.TurnSpec, func(agent.Event)) (agent.TurnResult, error){
			confirmed,
			func(_ agent.TurnSpec, emit func(agent.Event)) (agent.TurnResult, error) {
				emit(agent.Event{Seq: 1, Type: "stderr", Raw: []byte(`{"type":"stderr"}`)})
				return agent.TurnResult{ExitCode: 1}, nil
			},
		},
	}
	r, participant := turntest.New(t, fixture, "http://127.0.0.1:1/mcp", adapter)
	binary := agent.Binary{Kind: agent.Claude, Path: "/bin/true", Version: "fixture"}
	native := runtimeapi.SessionLaunch{Binary: binary, Instructions: "bootstrap"}
	check := func(launch runtimeapi.SessionLaunch, want bool, when string) {
		t.Helper()
		got, err := service.ResumesSession(ctx, participant, launch)
		if err != nil || got != want {
			t.Fatalf("%s: resumes = %v, %v; want %v", when, got, err, want)
		}
	}
	check(native, false, "before any turn")
	if _, err := r.RunTurn(ctx, turntest.Request(participant, "first", "bootstrap", binary)); err != nil {
		t.Fatal(err)
	}
	check(native, true, "after a confirmed turn")
	check(runtimeapi.SessionLaunch{Binary: binary, Fingerprint: agent.LaunchNative, Instructions: "bootstrap"}, true, "the default profile is NATIVE")
	check(runtimeapi.SessionLaunch{Binary: binary}, true, "a caller without a bootstrap only checks the launch")
	upgraded := native
	upgraded.Binary.Version = "upgraded"
	check(upgraded, false, "after a binary upgrade")
	lean := native
	lean.Fingerprint = agent.LaunchLean
	check(lean, false, "under another launch profile (G4)")
	excluding, err := agent.ResolveLaunch(agent.Claude, false, agent.LaunchPreferences{ExcludedSkills: []string{"ui-ux-pro-max"}})
	if err != nil {
		t.Fatal(err)
	}
	overridden := native
	overridden.Fingerprint = excluding.Fingerprint()
	check(overridden, false, "under the same profile with an explicit override")
	changed := native
	changed.Instructions = "bootstrap from other knowledge"
	check(changed, false, "with another bootstrap")
	_, _ = r.RunTurn(ctx, turntest.Request(participant, "rejected", "bootstrap", binary))
	check(native, false, "after the harness rejected the resume")
}
