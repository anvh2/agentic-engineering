package turntest

import (
	"context"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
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
	objective, err := service.CreateObjective(ctx, execruntime.ObjectiveInput{
		ExecutionUID: coretest.SeedExecution(t, fixture.DB),
		Participants: []execruntime.ParticipantInput{{Agent: string(adapter.Kind()), Role: role, Workdir: t.TempDir()}},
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

func Request(participant, prompt, instructions string, binary agent.Binary) execruntime.TurnRequest {
	return execruntime.TurnRequest{
		ParticipantID: participant,
		Trigger:       execruntime.TriggerHuman,
		Prompt:        prompt,
		Instructions:  instructions,
		Binary:        binary,
	}
}
