package core_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// A native process kept alive between turns holds one credential for its whole
// life. That credential must carry no standing authority: it authenticates only
// while the session has a running turn, and then as exactly that turn.
func TestSessionCredentialAuthenticatesOnlyWhileATurnRuns(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	lease, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerStart, "start", "bootstrap", agent.Binary{})
	if err != nil {
		t.Fatal(err)
	}
	credential, err := f.svc.SessionCredential(lease.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(credential, "aes_") || credential == lease.Token {
		t.Fatalf("a process credential is distinct from the per-turn token: %q", credential)
	}
	again, err := f.svc.SessionCredential(lease.SessionID)
	if err != nil || again != credential {
		t.Fatalf("the credential is stable for the life of the process: %q %v", again, err)
	}
	p, err := f.svc.Authenticate(ctx, credential)
	if err != nil || p.TurnID != lease.TurnID || p.SessionID != lease.SessionID || p.ParticipantID != f.claude {
		t.Fatalf("running turn must resolve to its own principal: %+v %v", p, err)
	}

	if err := f.svc.FinishTurn(ctx, lease.TurnID, core.TurnOutcome{Result: agent.TurnResult{NativeSessionID: lease.NativeSessionID}}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, credential); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("between turns the credential must be refused: %v", err)
	}

	next, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerHuman, "read_messages", "", agent.Binary{Kind: agent.Claude})
	if err != nil {
		t.Fatal(err)
	}
	p, err = f.svc.Authenticate(ctx, credential)
	if err != nil || p.TurnID != next.TurnID || p.TurnID == lease.TurnID {
		t.Fatalf("the credential must follow the new running turn, not the finished one: %+v %v", p, err)
	}
}

func TestSessionCredentialIsPerSessionAndRevocable(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	claude, err := f.svc.BeginTurn(ctx, f.claude, core.TriggerStart, "start", "bootstrap", agent.Binary{})
	if err != nil {
		t.Fatal(err)
	}
	codex, err := f.svc.BeginTurn(ctx, f.codex, core.TriggerStart, "start", "bootstrap", agent.Binary{})
	if err != nil {
		t.Fatal(err)
	}
	cc, err := f.svc.SessionCredential(claude.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	xc, err := f.svc.SessionCredential(codex.SessionID)
	if err != nil || xc == cc {
		t.Fatalf("each session gets its own credential: %v", err)
	}
	if p, err := f.svc.Authenticate(ctx, cc); err != nil || p.ParticipantID != f.claude {
		t.Fatalf("a credential must never resolve to another participant: %+v %v", p, err)
	}
	f.svc.ReleaseSessionCredential(claude.SessionID)
	if _, err := f.svc.Authenticate(ctx, cc); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("a released credential must be refused even mid-turn: %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, xc); err != nil {
		t.Fatalf("releasing one session must not touch another: %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, "aes_forged"); !errors.Is(err, erp.Unauthenticated) {
		t.Fatalf("an unknown credential must be refused: %v", err)
	}
}
