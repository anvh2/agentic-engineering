package execution_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// A harness whose PATH cannot be probed is not verified. The application PATH
// must not stand in for it: the reviewer would run in an environment nobody
// checked (AEP-07).
func TestUnprobeableHarnessPathFailsPreflightInsteadOfFallingBack(t *testing.T) {
	fakeToolchain(t)()
	f := execfixture.New(t, execfixture.Options{
		AssigneeHarness: teammodel.HarnessClaude,
		ReviewerHarness: teammodel.HarnessCodex,
	})
	p := f.AddProject(t, "PROBE", nil, map[string]string{"go.mod": "module example.com/x\n\ngo 1.26.11\n"})
	broken := filepath.Join(t.TempDir(), "shell")
	if err := os.WriteFile(broken, []byte("#!/bin/sh\nexit 3\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", broken) // after AddProject: only the Codex harness probes it
	queueSuccess(f, map[string]string{"0/hello.txt": "after\n"})
	f.StartIssue(t, p.IssueID, false)
	failed := f.WaitIssue(t, p.IssueID, workflowapi.PhaseFailed)
	if len(failed.Runs) != 0 {
		t.Fatalf("an agent was dispatched although the reviewer's environment was never verified: %d runs", len(failed.Runs))
	}
	report := activityText(failed, "preflight")
	for _, want := range []string{"PREFLIGHT_HARNESS_PATH_UNVERIFIED", "Reviewer, Codex"} {
		if !strings.Contains(report, want) {
			t.Errorf("report lacks %q:\n%s", want, report)
		}
	}
	if strings.Contains(report, "application PATH was checked instead") {
		t.Errorf("the application PATH must not be used as a substitute:\n%s", report)
	}
}
