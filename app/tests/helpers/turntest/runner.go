package turntest

import (
	"context"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

func New(t *testing.T, service *core.Service, mcpURL string, adapter collaboration.Adapter) (*collaboration.Runner, string) {
	t.Helper()
	ctx := context.Background()
	cfg := collaboration.Config{
		Service:     service,
		MCPURL:      mcpURL,
		EvidenceDir: t.TempDir(),
		Adapters:    []collaboration.Adapter{adapter},
		Log:         logr.Discard(),
	}
	runner, err := collaboration.Start(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	service.SetMessageNotifier(runner.NotifyMessage)
	project, err := service.CreateProject(ctx, "fixture", "")
	if err != nil {
		t.Fatal(err)
	}
	role := "Developer"
	if adapter.Kind() == agent.Claude {
		role = "Reviewer"
	}
	objective, err := service.CreateObjective(ctx, core.ObjectiveInput{
		ProjectID:          project.ID,
		Title:              "M1 real socket",
		AcceptanceCriteria: "durable evidence",
		Participants:       []core.ParticipantInput{{Agent: string(adapter.Kind()), Role: role, Workdir: t.TempDir()}},
		Tasks:              []core.TaskInput{{Title: "complete test task"}},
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

func Request(participant, prompt, instructions string, binary agent.Binary) collaboration.TurnRequest {
	return collaboration.TurnRequest{
		ParticipantID: participant,
		Trigger:       core.TriggerHuman,
		Prompt:        prompt,
		Instructions:  instructions,
		Binary:        binary,
	}
}
