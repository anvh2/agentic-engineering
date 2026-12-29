package workflow

import (
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestCheckOf(t *testing.T) {
	cases := []struct {
		command               string
		check, test, decisive bool
	}{
		{command: "go test ./...", check: true, test: true, decisive: true},
		{command: "CGO_ENABLED=0 timeout 600 go test -race ./...", check: true, test: true, decisive: true},
		{command: `/bin/zsh -lc 'cd app && go test ./...'`, check: true, test: true, decisive: true},
		{command: "go vet ./... && go test ./... && echo ok", check: true, test: true, decisive: true},
		{command: "go test ./... 2>&1 | tail -20", check: true, test: true},
		{command: "set -o pipefail; go test ./... | tail -20", check: true, test: true, decisive: true},
		{command: "go test ./... || true", check: true, test: true},
		{command: `go test ./...; echo "exit $?"`, check: true, test: true},
		{command: "make build || go test ./...", check: true, test: true},
		{command: `go test -run 'TestA|TestB' ./...`, check: true, test: true, decisive: true},
		{command: "(cd frontend && npm test)", check: true, test: true, decisive: true},
		{command: "go build ./...", check: true, decisive: true},
		{command: "npx tsc --noEmit", check: true, decisive: true},
		{command: "cat > README.md <<'EOF'\nRun this:\ngo test ./...\nEOF"},
		{command: "cat > run.sh <<EOF\ngo test ./...\nEOF\ngo vet ./...", check: true, decisive: true},
		{command: `grep -rn "go test" docs`},
		{command: "git status"},
	}
	for _, tc := range cases {
		check, test, decisive := checkOf(tc.command)
		if check != tc.check || test != tc.test || decisive != tc.decisive {
			t.Errorf("checkOf(%q) = %t, %t, %t, want %t, %t, %t", tc.command, check, test, decisive, tc.check, tc.test, tc.decisive)
		}
	}
}

func TestWritesFiles(t *testing.T) {
	for command, want := range map[string]bool{
		"sed -i 's/a/b/' x.go":              true,
		"sed -n '1,20p' x.go":               false,
		"echo hi > notes.txt":               true,
		"go test ./... > /tmp/out.txt 2>&1": false,
		"go test ./... 2>/dev/null":         false,
		`grep "a > b" x.go`:                 false,
		"git checkout -- x.go":              true,
		"git diff HEAD":                     false,
		"gofmt -l . && gofmt -w x.go":       true,
		"npm ci":                            true,
		"go mod tidy":                       true,
		"ls -la":                            false,
	} {
		if got := writesFiles(command); got != want {
			t.Errorf("writesFiles(%q) = %t, want %t", command, got, want)
		}
	}
}

func command(line string, exit int, output string) models.ExecutionObservation {
	return models.ExecutionObservation{
		Kind:      models.ObservationKindCommand,
		Command:   line,
		ExitCode:  &exit,
		Failed:    exit != 0,
		Succeeded: exit == 0,
		Output:    output,
	}
}

func TestVerify(t *testing.T) {
	edit := models.ExecutionObservation{Kind: models.ObservationKindEdit, Paths: []string{"a.go"}}
	refusedEdit := models.ExecutionObservation{Kind: models.ObservationKindEdit, Paths: []string{"a.go"}, Failed: true}
	pass, fail := command("go test ./...", 0, "ok"), command("go test ./...", 1, "FAIL")
	recovered := command("go test ./...", 0, "ok")
	recovered.Source = agent.CommandSourceRollout
	background := models.ExecutionObservation{Kind: models.ObservationKindCommand, Command: "npm test", Background: true}
	refused := models.ExecutionObservation{Kind: models.ObservationKindDenied, Command: "npm test", Failed: true}
	cases := []struct {
		name  string
		seen  []models.ExecutionObservation
		tests executionapi.TestState
		line  string
	}{
		{name: "none", tests: executionapi.TestStateMissing},
		{name: "only a build", seen: []models.ExecutionObservation{command("go build ./...", 0, "")}, tests: executionapi.TestStateMissing, line: "go build ./...: passed"},
		{name: "passed", seen: []models.ExecutionObservation{edit, fail, edit, pass}, tests: executionapi.TestStatePassed, line: "go test ./...: passed [assignee]"},
		{name: "failed", seen: []models.ExecutionObservation{pass, edit, fail}, tests: executionapi.TestStateFailed, line: "go test ./...: failed (exit 1) [assignee]"},
		{name: "edited after it passed", seen: []models.ExecutionObservation{pass, edit}, tests: executionapi.TestStateStale, line: "passed, before later file changes (stale)"},
		{name: "a refused edit changes nothing", seen: []models.ExecutionObservation{pass, refusedEdit}, tests: executionapi.TestStatePassed},
		{name: "changed by a command after it passed", seen: []models.ExecutionObservation{pass, command("sed -i s/a/b/ a.go", 0, "")}, tests: executionapi.TestStateStale},
		{name: "edited after it failed", seen: []models.ExecutionObservation{fail, edit}, tests: executionapi.TestStateFailed},
		{name: "a narrow pass does not hide a failure", seen: []models.ExecutionObservation{fail, command("go test ./one", 0, "ok")}, tests: executionapi.TestStateFailed},
		{name: "a broad pass answers a narrow failure", seen: []models.ExecutionObservation{command("go test ./one", 1, "FAIL"), command("go test -race ./...", 0, "ok")}, tests: executionapi.TestStatePassed},
		{name: "another folder does not", seen: []models.ExecutionObservation{command("cd a && go test ./...", 1, "FAIL"), command("cd b && go test ./...", 0, "ok")}, tests: executionapi.TestStateFailed},
		{name: "a pipe hides the exit code", seen: []models.ExecutionObservation{command("go test ./... | tail -3", 0, "ok")}, tests: executionapi.TestStateUnknown, line: "result unknown"},
		{name: "a pipe with a failure in the output", seen: []models.ExecutionObservation{command("go test ./... | tail -3", 0, "--- FAIL: TestA\nFAIL")}, tests: executionapi.TestStateFailed},
		{name: "a filter that finds no failure", seen: []models.ExecutionObservation{command("go test ./... | grep FAIL", 1, "")}, tests: executionapi.TestStateUnknown},
		{name: "in the background", seen: []models.ExecutionObservation{background}, tests: executionapi.TestStateUnknown},
		{name: "refused", seen: []models.ExecutionObservation{refused}, tests: executionapi.TestStateMissing, line: "refused by the harness"},
		{name: "recovered without its place among the edits", seen: []models.ExecutionObservation{edit, recovered}, tests: executionapi.TestStateStale},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			turn := executionapi.Turn{ExecutionTurn: models.ExecutionTurn{ID: 7}, Participant: models.ExecutionParticipant{Duty: models.DutyAssignee}}
			var events []models.ExecutionEvent
			for i, observation := range tc.seen {
				events = append(events, models.ExecutionEvent{TurnID: 7, Sequence: i, Payload: []models.ExecutionObservation{observation}})
			}
			got := verify(append(events, models.ExecutionEvent{TurnID: 99, Payload: []models.ExecutionObservation{fail}}), []executionapi.Turn{turn})
			if got.Tests != tc.tests {
				t.Fatalf("tests = %s, want %s: %+v", got.Tests, tc.tests, got.Checks)
			}
			if text := verificationText(got); !strings.Contains(text, tc.line) {
				t.Fatalf("missing %q in %s", tc.line, text)
			}
		})
	}
}

func TestVerifyKeepsTheNewestChecks(t *testing.T) {
	turn := executionapi.Turn{ExecutionTurn: models.ExecutionTurn{ID: 7, Metadata: models.TurnMetadata{CommandTelemetry: agent.CommandTelemetryPartial}}}
	var events []models.ExecutionEvent
	for i := range maxChecks + 10 {
		line := "go test ./pkg" + strings.Repeat("x", i)
		events = append(events, models.ExecutionEvent{TurnID: 7, Payload: []models.ExecutionObservation{command(line, 0, "ok")}})
	}
	got := verify(events, []executionapi.Turn{turn})
	if len(got.Checks) != maxChecks || got.Checks[0].Command != "go test ./pkg"+strings.Repeat("x", 10) || !got.Incomplete {
		t.Fatalf("%d checks from %q, incomplete %t", len(got.Checks), got.Checks[0].Command, got.Incomplete)
	}
	if text := verificationText(got); !strings.Contains(text, "may still have run") {
		t.Fatalf("an incomplete record must say so: %s", text)
	}
}

func TestUnobservedChecks(t *testing.T) {
	checks := []executionapi.Check{{Command: "cd app && go test ./..."}}
	handoff := "Ran `go test ./...` (all pass), `npm test` and `npm test` again; edited `main.go`."
	if got := unobserved(handoff, checks); !slices.Equal(got, []string{"npm test"}) {
		t.Fatalf("unobserved = %v", got)
	}
}
