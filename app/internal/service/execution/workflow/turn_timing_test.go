package workflow

import (
	"strings"
	"testing"
	"time"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestTurnTiming(t *testing.T) {
	base := time.Unix(100, 0)
	makeTurn := func(start, end int) executionapi.Turn {
		ended := base.Add(time.Duration(end) * time.Second)
		return executionapi.Turn{ExecutionTurn: models.ExecutionTurn{
			CreatedAt: base.Add(time.Duration(start) * time.Second),
			EndedAt:   &ended,
		}}
	}
	turns := []executionapi.Turn{makeTurn(15, 20), makeTurn(0, 8), makeTurn(3, 10)}
	got := turnTiming(turns)
	if !strings.Contains(got, "elapsed 20000 ms, occupied by turns 15000 ms, between-turn gaps 5000 ms") {
		t.Fatalf("unexpected timing: %s", got)
	}
	if !strings.Contains(got, "unattributed") {
		t.Fatalf("missing caveat: %s", got)
	}
	for _, bad := range []executionapi.Turn{{}, makeTurn(5, 2)} {
		if got := turnTiming(append(turns, bad)); !strings.Contains(got, "unavailable") {
			t.Fatalf("invalid timing was accepted: %s", got)
		}
	}
	if got := turnTiming(nil); got != "" {
		t.Fatalf("empty timing: %s", got)
	}
}
