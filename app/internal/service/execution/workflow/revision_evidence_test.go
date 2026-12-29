package workflow

import (
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestCandidateObservation(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  models.ExecutionObservation
		want bool
	}{
		{name: "test", run: command("go test -race ./...", 0, "ok"), want: true},
		{name: "directory", run: command("cd app && go test ./...", 0, "ok"), want: true},
		{name: "failed", run: command("go test ./...", 1, "FAIL")},
		{name: "pipeline", run: command("go test ./... | tail", 0, "ok")},
		{name: "multiple checks", run: command("go vet ./... && go test ./...", 0, "ok")},
		{name: "substitution", run: command("go test $(cat packages)", 0, "ok")},
		{name: "write", run: command("go test ./... > log.txt", 0, "ok")},
		{name: "heredoc", run: command("go test ./... <<EOF\ninput\nEOF", 0, "ok")},
		{name: "quoted whitespace", run: command("go test -run 'A  B' ./...", 0, "ok")},
		{name: "background", run: models.ExecutionObservation{Kind: models.ObservationKindCommand, Command: "go test ./...", Succeeded: true, Background: true}},
		{name: "recovered", run: models.ExecutionObservation{Kind: models.ObservationKindCommand, Command: "go test ./...", Succeeded: true, Source: agent.CommandSourceRollout}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := candidateObservation(tc.run); got != tc.want {
				t.Fatalf("candidate = %t, want %t", got, tc.want)
			}
		})
	}
}

func TestReviewEvidenceCandidates(t *testing.T) {
	run := command("go test -race ./...", 0, "ok")
	run.CheckTrees = []string{"tree-a"}
	run.CheckStartTrees = []string{"tree-a"}
	for _, tc := range []struct {
		name       string
		tree       string
		check      executionapi.CheckResult
		stale      bool
		incomplete bool
		duty       models.Duty
		multiRepo  bool
		want       bool
	}{
		{name: "matching", tree: "tree-a", check: executionapi.CheckResultPassed, duty: models.DutyAssignee, want: true},
		{name: "different tree", tree: "tree-b", check: executionapi.CheckResultPassed, duty: models.DutyAssignee},
		{name: "stale", tree: "tree-a", check: executionapi.CheckResultPassed, duty: models.DutyAssignee, stale: true},
		{name: "incomplete", tree: "tree-a", check: executionapi.CheckResultPassed, duty: models.DutyAssignee, incomplete: true},
		{name: "failed", tree: "tree-a", check: executionapi.CheckResultFailed, duty: models.DutyAssignee},
		{name: "reviewer", tree: "tree-a", check: executionapi.CheckResultPassed, duty: models.DutyReviewer},
		{name: "multi repository", tree: "tree-a", check: executionapi.CheckResultPassed, duty: models.DutyAssignee, multiRepo: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := history{events: []models.ExecutionEvent{{TurnID: 7, Payload: []models.ExecutionObservation{run}}}}
			v := executionapi.Verification{Incomplete: tc.incomplete, Checks: []executionapi.Check{{
				Command: run.Command, Result: tc.check, Stale: tc.stale, Duty: tc.duty, TurnID: 7,
			}}}
			trees := []string{tc.tree}
			repos := []models.ExecutionRepository{{SnapshotCommit: "commit-a"}}
			if tc.multiRepo {
				trees = append(trees, "tree-other")
				repos = append(repos, models.ExecutionRepository{SnapshotCommit: "commit-other"})
			}
			got := reviewEvidenceCandidates(h, v, trees, repos)
			if (got != "") != tc.want {
				t.Fatalf("candidate = %q, want present %t", got, tc.want)
			}
			if tc.want && (!strings.Contains(got, "commit-a") || !strings.Contains(got, "turn 7") ||
				!strings.Contains(got, "not a certified cache hit")) {
				t.Fatalf("missing provenance or limitation: %q", got)
			}
		})
	}
}

func TestReviewEvidenceDoesNotReuseEarlierMatchingRun(t *testing.T) {
	run := command("go test ./...", 0, "ok")
	run.CheckTrees = []string{"tree-a"}
	run.CheckStartTrees = []string{"tree-a"}
	later := command("go test ./...", 0, "ok")
	h := history{events: []models.ExecutionEvent{
		{TurnID: 7, Payload: []models.ExecutionObservation{run}},
		{TurnID: 7, Payload: []models.ExecutionObservation{later}},
	}}
	v := executionapi.Verification{Checks: []executionapi.Check{{
		Command: run.Command, Result: executionapi.CheckResultPassed, Duty: models.DutyAssignee, TurnID: 7,
	}}}
	if got := reviewEvidenceCandidates(h, v, []string{"tree-a"}, []models.ExecutionRepository{{SnapshotCommit: "commit-a"}}); got != "" {
		t.Fatalf("the newer uncaptured check supersedes the older candidate: %q", got)
	}
}

func TestVerificationActivityCountsRepeatedCommandText(t *testing.T) {
	run := command("go test ./...", 0, "ok")
	h := history{
		turns: []executionapi.Turn{
			{ExecutionTurn: models.ExecutionTurn{ID: 1}, Participant: models.ExecutionParticipant{Duty: models.DutyAssignee}},
			{ExecutionTurn: models.ExecutionTurn{ID: 2}, Participant: models.ExecutionParticipant{Duty: models.DutyReviewer}},
		},
		events: []models.ExecutionEvent{
			{TurnID: 1, Payload: []models.ExecutionObservation{run}},
			{TurnID: 2, Payload: []models.ExecutionObservation{run, command("git status", 0, "")}},
			{TurnID: 99, Payload: []models.ExecutionObservation{run}},
		},
	}
	got := verificationActivity(h)
	if !strings.Contains(got, "assignee 1, reviewer 1, repeated command text 1") || !strings.Contains(got, "not proven duplicate") {
		t.Fatalf("unexpected activity: %s", got)
	}
}

func TestReviewEvidenceRequiresMatchingStartAndResultTrees(t *testing.T) {
	for _, start := range [][]string{nil, {"different-tree"}} {
		run := command("go test ./...", 0, "ok")
		run.CheckStartTrees, run.CheckTrees = start, []string{"tree-a"}
		h := history{events: []models.ExecutionEvent{{TurnID: 7, Payload: []models.ExecutionObservation{run}}}}
		v := executionapi.Verification{Checks: []executionapi.Check{{
			Command: run.Command, Result: executionapi.CheckResultPassed, Duty: models.DutyAssignee, TurnID: 7,
		}}}
		if got := reviewEvidenceCandidates(h, v, []string{"tree-a"}, []models.ExecutionRepository{{SnapshotCommit: "commit-a"}}); got != "" {
			t.Fatalf("mismatched or missing start became candidate: %q", got)
		}
	}
}

func TestObservedGoCacheHits(t *testing.T) {
	output := "ok  example/a  (cached)\nok  example/b  1.2s\nok  example/c  (cached)\n"
	for _, tc := range []struct {
		run  models.ExecutionObservation
		want int
	}{
		{command("go test ./...", 0, output), 2},
		{command("go test", 0, output), 2},
		{command("cd app && go test ./...", 0, output), 2},
		{command("go test ./...", 1, output), 0},
		{command("go test ./... | tail", 0, output), 0},
		{command("npm test", 0, output), 0},
		{command("go test ./...", 0, "claimed: ok example/a (cached)"), 0},
	} {
		if got := observedGoCacheHits(tc.run); got != tc.want {
			t.Errorf("%s: got %d cache-hit lines, want %d", tc.run.Command, got, tc.want)
		}
	}
}
