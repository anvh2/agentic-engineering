package turntest

import (
	"context"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	execruntime "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/coretest"
)

func New(t *testing.T, fixture *coretest.Fixture, mcpURL string, adapter execruntime.Adapter) (*execruntime.Runner, coretest.Execution) {
	t.Helper()
	runner, err := execruntime.Start(context.Background(), execruntime.Config{
		Service:      fixture.Service.Runtime,
		Participants: fixture.Store,
		MCPURL:       mcpURL,
		EvidenceDir:  t.TempDir(),
		Adapters:     []execruntime.Adapter{adapter},
		Log:          logr.Discard(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runner.Close)
	fixture.Service.Mailbox.SetMessageNotifier(runner.NotifyMessage)
	member := coretest.Member{Username: "runner-developer", Role: "Developer", Harness: models.HarnessCodex, Duty: models.DutyAssignee, Workdir: t.TempDir()}
	if adapter.Kind() == agent.Claude {
		member = coretest.Member{Username: "runner-reviewer", Role: "Reviewer", Harness: models.HarnessClaude, Duty: models.DutyReviewer, Workdir: t.TempDir()}
	}
	return runner, coretest.SeedExecution(t, fixture.Store, member)
}

func Request(execution coretest.Execution, prompt string, binary agent.Binary) exemodels.TurnRequest {
	var participantID int64
	for _, id := range execution.Participants {
		participantID = id
	}
	return exemodels.TurnRequest{
		ParticipantID: participantID,
		AttemptID:     execution.AttemptID,
		Trigger:       models.TurnTriggerHuman,
		Prompt:        prompt,
		Binary:        binary,
	}
}
