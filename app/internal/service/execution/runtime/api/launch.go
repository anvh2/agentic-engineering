package runtime

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

// RolePreferences reads explicit owner overrides; it never discovers or stores
// them (see agent.LaunchPreferences). harness is "CLAUDE" or "CODEX".
type RolePreferences func(ctx context.Context, role, harness string) ([]string, error)

// LaunchPreview is the effective launch configuration a role's next Working
// turn resolves for a set of exclusions, rendered for its harness, or the
// reason the harness refuses it. Direct Chat applies the same skill overrides.
type LaunchPreview struct {
	Profile     string             `json:"profile"`
	Fingerprint string             `json:"fingerprint,omitempty"`
	Native      agent.NativeLaunch `json:"native"`
	Refusal     string             `json:"refusal,omitempty"`
}
