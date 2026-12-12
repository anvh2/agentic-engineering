package workflow

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
)

func TestRecoveredCommandKeepsItsSourceAndBatchPosition(t *testing.T) {
	exit := 128
	s := &Service{}
	e := &execution{view: workflowapi.Execution{Runs: []workflowapi.Run{{TurnID: "turn-1"}}}}
	p := &participant{}
	recovered := agent.Observation{
		Kind:       agent.ObservedCommand,
		Tool:       "shell",
		Command:    "git add -- probe.txt",
		ExitCode:   &exit,
		Failed:     true,
		Source:     agent.CommandSourceRollout,
		BatchCall:  "call_1",
		BatchIndex: 1,
		BatchSize:  3,
	}
	if !s.appendObservations(e, p, "turn-1", 5, "now", []agent.Observation{recovered}) {
		t.Fatal("the recovered command was not recorded")
	}
	got := e.view.Commands[0]
	if got.Source != agent.CommandSourceRollout || got.BatchIndex != 1 || got.BatchSize != 3 || !got.Failed || got.ExitCode == nil || *got.ExitCode != 128 {
		t.Fatalf("command = %+v, want a failed exit-128 command carrying its rollout source and batch position", got)
	}
	if text := e.view.Activity[len(e.view.Activity)-1].Text; !strings.Contains(text, "exit 128") || !strings.Contains(text, "recovered from the Codex session record") {
		t.Fatalf("activity = %q, want the failure and where it was recovered from", text)
	}
}

func TestNativeStreamCommandCarriesNoRecoveredSource(t *testing.T) {
	zero := 0
	s := &Service{}
	e := &execution{view: workflowapi.Execution{Runs: []workflowapi.Run{{TurnID: "turn-1"}}}}
	s.appendObservations(e, &participant{}, "turn-1", 1, "now", []agent.Observation{
		{Kind: agent.ObservedCommand, Command: "go test ./...", ExitCode: &zero, Succeeded: true}})
	if got := e.view.Commands[0]; got.Source != "" || got.BatchSize != 0 {
		t.Fatalf("a stream command must not look recovered: %+v", got)
	}
}

func TestCommandTelemetryNoteSaysWhatIsAndIsNotKnown(t *testing.T) {
	for _, tc := range []struct {
		name   string
		report runtimeapi.TurnReport
		want   string
	}{
		{"complete stream needs no note", runtimeapi.TurnReport{CommandTelemetry: agent.CommandTelemetryStream}, ""},
		{"not assessed needs no note", runtimeapi.TurnReport{}, ""},
		{"recovered", runtimeapi.TurnReport{CommandTelemetry: agent.CommandTelemetryReconciled, CommandsReconciled: 2}, "2 command(s)"},
		{"partial", runtimeapi.TurnReport{
			CommandTelemetry:       agent.CommandTelemetryPartial,
			CommandTelemetryReason: "script unreadable",
		}, "partial: script unreadable"},
		{"unavailable is never presented as complete", runtimeapi.TurnReport{
			CommandTelemetry:       agent.CommandTelemetryUnavailable,
			CommandTelemetryReason: "no record",
		}, "cannot be ruled out"},
	} {
		got := commandTelemetryNote("Dev", tc.report)
		if (tc.want == "") != (got == "") || !strings.Contains(got, tc.want) {
			t.Errorf("%s: note = %q, want it to contain %q", tc.name, got, tc.want)
		}
	}
}
