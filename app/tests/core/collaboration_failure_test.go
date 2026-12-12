package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
)

// A turn whose collaboration calls all failed is reported by the adapter as a
// native error; a recovered failure is not.
func TestCollaborationFailureClassification(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result agent.TurnResult
		want   string
	}{
		{
			"unavailable tools",
			agent.TurnResult{
				NativeSessionID: "thread",
				ToolFailures:    1,
				NativeError:     agent.ErrCollaborationUnavailable,
			},
			"FAILED",
		},
		{
			"recovered failure",
			agent.TurnResult{NativeSessionID: "thread", ToolFailures: 1},
			"SUCCEEDED",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			_, lease := f.principal(f.codex)
			if err := f.svc.FinishTurn(ctx, lease.TurnID, runtimeapi.TurnOutcome{Result: tc.result}); err != nil {
				t.Fatal(err)
			}
			var state string
			var failures int
			if err := f.db.QueryRowContext(ctx,
				`SELECT state, tool_failures FROM execution_turns WHERE id = ?`, lease.TurnID).Scan(&state, &failures); err != nil {
				t.Fatal(err)
			}
			if state != tc.want || failures != 1 {
				t.Fatalf("turn recorded as %s with %d failures", state, failures)
			}
			if _, err := f.svc.Authenticate(ctx, lease.Token); !errors.Is(err, erp.Unauthenticated) {
				t.Fatal("credential not revoked for finished turn")
			}
		})
	}
}
