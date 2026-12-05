package issues

import (
	"context"
	"strings"

	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// profileLean is the profile that asks the harness for its reduced configuration.
const profileLean = model.NativeProfileLean

// nativeProfile resolves the profile a turn will really run with. The Director's
// choice applies only where the harness can honour it: Codex has no equivalent
// of the lean Claude profile, so a Codex turn is reported as NATIVE instead of
// pretending to be lean. An unreadable setting is NATIVE, the unchanged default.
func (s *Service) nativeProfile(ctx context.Context, harness string) (applied string) {
	if s.settings == nil {
		return model.NativeProfileNative
	}
	settings, err := s.settings(ctx)
	if err != nil || settings.Profile() != model.NativeProfileLean || !strings.EqualFold(harness, team.HarnessClaude) {
		return model.NativeProfileNative
	}
	return model.NativeProfileLean
}

// persistentTurn reports whether a turn should ask for a process that outlives
// it. It is the Director's opt-in, honoured only where the harness can and where
// its guarantees hold: a HARD budget caps each invocation natively and bounds
// spend from per-turn usage, neither of which a process that outlives its turn
// can promise, so a turn under a hard budget cap always runs per-turn. An
// unreadable setting is OFF, the unchanged default.
func (s *Service) persistentTurn(ctx context.Context, harness string, budgetCap float64) bool {
	if s.settings == nil || budgetCap > 0 ||
		!strings.EqualFold(harness, team.HarnessClaude) && !strings.EqualFold(harness, team.HarnessCodex) {
		return false
	}
	settings, err := s.settings(ctx)
	return err == nil && settings.Persistent() == model.PersistentSessionsOn
}
