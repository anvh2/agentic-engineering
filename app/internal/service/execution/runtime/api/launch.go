package runtime

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

type RolePreferences func(ctx context.Context, role, harness string) ([]string, error)

type LaunchPreview struct {
	Profile     string             `json:"profile"`
	Fingerprint string             `json:"fingerprint,omitempty"`
	Native      agent.NativeLaunch `json:"native"`
	Refusal     string             `json:"refusal,omitempty"`
}
