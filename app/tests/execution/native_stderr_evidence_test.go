package execution_test

import (
	"os"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A harness that fails before writing a structured event leaves only its error
// output. The turn says "see local evidence", so that output must be there,
// redacted, and must not reach the app.
func TestAFailedTurnsErrorOutputIsInItsEvidence(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	secret := "ghp_" + strings.Repeat("a", 36)
	f.AssigneeAdapter().Queue(agentmock.Response{Result: agent.TurnResult{
		ExitCode: 1,
		Stderr:   "Error: authentication expired, run `codex login` (token " + secret + ")\n",
	}})
	f.Start(t)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if len(failed.Runs) != 1 {
		t.Fatalf("runs = %+v", failed.Runs)
	}
	run := failed.Runs[0]
	data, err := os.ReadFile(run.Metadata.LogPath)
	if err != nil {
		t.Fatal(err)
	}
	evidence := string(data)
	if !strings.Contains(evidence, `"type":"native_stderr"`) || !strings.Contains(evidence, "run `codex login`") {
		t.Fatalf("evidence lacks the harness's error output:\n%s", evidence)
	}
	if strings.Contains(evidence, secret) {
		t.Fatalf("evidence keeps a secret:\n%s", evidence)
	}
	if strings.Contains(run.Metadata.NativeError, "codex login") {
		t.Fatalf("raw error output reached the app: %q", run.Metadata.NativeError)
	}
}
