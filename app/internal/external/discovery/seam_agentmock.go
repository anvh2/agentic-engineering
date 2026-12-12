//go:build agentmock

package discovery

import (
	configurationapi "github.com/anvh2/agentic-engineering/app/internal/service/configuration/api"
)

// mockStatus reports a signed-in harness without looking for or running a CLI,
// so acceptance runs need neither an installation nor a login.
func mockStatus(name string) (Status, bool) {
	binary := "claude"
	if name == "Codex" {
		binary = "codex"
	} else if name != "Claude" {
		return Status{}, false
	}
	status := Status{
		Name:           name,
		State:          "Connected",
		Path:           "/mock/" + binary,
		Version:        "agentmock",
		Authentication: "AgentMock",
		Diagnostic:     "Scripted agent; no native CLI is started.",
	}
	return status, true
}

func mockModels(harness string) ([]ModelOption, bool) {
	if _, ok := mockStatus(harness); !ok {
		return nil, false
	}
	options := []ModelOption{
		{
			Value:       configurationapi.DefaultModel,
			Label:       "Default",
			Description: "Let " + harness + " choose its default model",
		},
		{Value: "agentmock", Label: "AgentMock", Description: "Scripted model; no inference"},
	}
	return options, true
}
