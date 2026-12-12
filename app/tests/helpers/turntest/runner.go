package turntest

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	"github.com/go-logr/logr"

	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

func New(t *testing.T, fixture *coretest.Fixture, mcpURL string, adapter execruntime.Adapter) (*execruntime.Runner, string) {
	t.Helper()
	ctx := context.Background()
	service := fixture.Service
	cfg := execruntime.Config{
		Service:     service,
		MCPURL:      mcpURL,
		EvidenceDir: t.TempDir(),
		Adapters:    []execruntime.Adapter{adapter},
		Log:         logr.Discard(),
	}
	runner, err := execruntime.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	service.SetMessageNotifier(runner.NotifyMessage)
	role := "Developer"
	if adapter.Kind() == agent.Claude {
		role = "Reviewer"
	}
	objective, err := service.CreateObjective(ctx, runtimeapi.ObjectiveInput{
		ExecutionUID: coretest.SeedExecution(t, fixture.DB),
		Participants: []runtimeapi.ParticipantInput{{Agent: string(adapter.Kind()), Role: role, Workdir: t.TempDir()}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range objective.Participants {
		return runner, id
	}
	t.Fatal("no participant")
	return nil, ""
}

func Request(participant, prompt, instructions string, binary agent.Binary) runtimeapi.TurnRequest {
	return runtimeapi.TurnRequest{
		ParticipantID: participant,
		Trigger:       runtimeapi.TriggerHuman,
		Prompt:        prompt,
		Instructions:  instructions,
		Binary:        binary,
	}
}
