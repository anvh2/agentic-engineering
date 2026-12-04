package acpclient

import (
	"errors"
	"strings"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
)

func claudeProcessEnvironment(name, searchPath string, telemetry ...*agent.ClaudeTelemetry) (map[string]string, error) {
	env := map[string]string{
		"PATH":               searchPath,
		"INITIAL_AGENT_MODE": "read-only",
	}
	if len(telemetry) == 0 || telemetry[0] == nil {
		return env, nil
	}
	if !strings.EqualFold(name, "Claude") {
		return nil, errors.New("Claude telemetry requires Claude ACP adapter")
	}
	extra, err := telemetry[0].Environment()
	if err != nil {
		return nil, err
	}
	for key, value := range extra {
		env[key] = value
	}
	return env, nil
}
