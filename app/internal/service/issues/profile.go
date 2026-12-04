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
