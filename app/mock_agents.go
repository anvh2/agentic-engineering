//go:build agentmock

package main

import (
	"os"
	"strconv"
	"time"

	"github.com/anvh2/agentic-engineering/app/cmd"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/uimock"
)

// A build with -tags agentmock runs the desktop application with scripted
// agents in place of the native CLIs, for acceptance runs without inference.
// AE_MOCK_STEPS and AE_MOCK_PACE_MS shape the live stream each turn emits.
func init() {
	steps, pace := 3, 200*time.Millisecond
	if v, err := strconv.Atoi(os.Getenv("AE_MOCK_STEPS")); err == nil && v >= 0 {
		steps = v
	}
	if v, err := strconv.Atoi(os.Getenv("AE_MOCK_PACE_MS")); err == nil && v >= 0 {
		pace = time.Duration(v) * time.Millisecond
	}
	cmd.UseMockAgents(
		&uimock.Agent{KindValue: agent.Claude, Steps: steps, Pace: pace},
		&uimock.Agent{KindValue: agent.Codex, Steps: steps, Pace: pace},
	)
	cmd.UseMockChat(&uimock.Chat{Steps: steps, Pace: pace})
}
