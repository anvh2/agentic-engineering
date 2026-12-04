package issues

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

func TestFollowUpReusesOnlyImmediateReviewEvidence(t *testing.T) {
	view := Execution{Runs: []Run{{TurnID: "review", Duty: core.DutyReviewer, Purpose: purposeReview}, {TurnID: "follow", Duty: core.DutyReviewer, Purpose: purposeVerify, VerificationParent: "review"}}, Commands: []Command{{TurnID: "review", Command: "go test ./...", Succeeded: true}}}
	if !reviewCommandPassedForRun(view, "follow", "go test ./...") {
		t.Fatal("lost same-snapshot independent evidence")
	}
	view.Runs[0].Purpose = purposeRevise
	if reviewCommandPassedForRun(view, "follow", "go test ./...") {
		t.Fatal("trusted evidence across a revision")
	}
}

// repeatedIDView has a reviewer turn that ran exactly the listed commands.
func repeatedIDView(commands ...string) Execution {
	view := Execution{Runs: []Run{{TurnID: "rev", Duty: core.DutyReviewer, Purpose: purposeReview}}}
	for _, c := range commands {
		view.Commands = append(view.Commands, Command{TurnID: "rev", Command: c, Succeeded: true})
	}
	return view
}

func reviewWith(t *testing.T, entries string) core.Review {
	t.Helper()
	return core.Review{TurnID: "rev", Verification: entries}
}

func TestACriterionNeedingSeveralChecksIsEstablishedByRepeatedEntries(t *testing.T) {
	criteria := "Backend tests pass and the race detector is clean."
	view := repeatedIDView("go test ./...", "go test -race ./...")
	results, ok := verifyCriteria(view, criteria, reviewWith(t, `[
		{"id":"AC-1","status":"PASSED","evidence":"unit tests ran","command":"go test ./..."},
		{"id":"AC-1","status":"PASSED","evidence":"race run clean","command":"go test -race ./..."}]`))
	if !ok || results[0].Status != "PASSED" || results[0].Command != "go test ./... + go test -race ./..." {
		t.Fatalf("every entry passed with an observed command: %+v ok=%v", results, ok)
	}
}

func TestRepeatedEntriesStillNeedEveryCommandObservedAndEveryEntryPassed(t *testing.T) {
	criteria := "Backend tests pass and the race detector is clean."
	two := `[{"id":"AC-1","status":"PASSED","evidence":"e","command":"go test ./..."},{"id":"AC-1","status":"%s","evidence":"e","command":"go test -race ./..."}]`
	cases := map[string]struct {
		view   Execution
		status string
		want   string
	}{
		"an entry cites a command that was never run": {repeatedIDView("go test ./..."), "PASSED", "UNVERIFIED"},
		"an entry failed":     {repeatedIDView("go test ./...", "go test -race ./..."), "FAILED", "FAILED"},
		"an entry is blocked": {repeatedIDView("go test ./...", "go test -race ./..."), "BLOCKED", "BLOCKED"},
	}
	for name, c := range cases {
		results, ok := verifyCriteria(c.view, criteria, reviewWith(t, strings.Replace(two, "%s", c.status, 1)))
		if ok || results[0].Status != c.want {
			t.Errorf("%s: want %s and not established, got %+v ok=%v", name, c.want, results, ok)
		}
	}
}

func TestVerificationStillRejectsMissingUnknownAndChainedEntries(t *testing.T) {
	criteria := "Backend tests pass.\nFrontend tests pass."
	view := repeatedIDView("go test ./...", "npm test")
	good := `{"id":"AC-1","status":"PASSED","evidence":"e","command":"go test ./..."}`
	if _, ok := verifyCriteria(view, criteria, reviewWith(t, "["+good+"]")); ok {
		t.Error("a criterion without any entry must not be established")
	}
	both := "[" + good + `,{"id":"AC-2","status":"PASSED","evidence":"e","command":"npm test"}`
	if _, ok := verifyCriteria(view, criteria, reviewWith(t, both+"]")); !ok {
		t.Error("one passing entry per criterion is established")
	}
	if _, ok := verifyCriteria(view, criteria, reviewWith(t, both+`,{"id":"AC-9","status":"PASSED","evidence":"e","command":"npm test"}]`)); ok {
		t.Error("an entry for a criterion that does not exist must not be accepted")
	}
	chained := repeatedIDView("go test ./...; npm test")
	if _, ok := verifyCriteria(chained, "Tests pass.", reviewWith(t, `[{"id":"AC-1","status":"PASSED","evidence":"e","command":"go test ./...; npm test"}]`)); ok {
		t.Error("a chained command must still be rejected")
	}
}

func TestAReviewerMayEnterAWorktreeAndMergeStderrWithoutChangingTheCheck(t *testing.T) {
	cite := func(command string) string {
		raw, err := json.Marshal([]CriterionResult{{ID: "AC-1", Status: "PASSED", Evidence: "e", Command: command}})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	cases := map[string]struct {
		observed, cited string
		want            bool
	}{
		"cd into the worktree":           {"cd /work/repo/.worktrees/r1 && npm test", "npm test", true},
		"cd and stderr merge":            {"cd /work/repo && npm run build 2>&1", "npm run build", true},
		"quoted directory":               {`cd "/work/my repo" && npm test`, "npm test", true},
		"cited form carries the cd too":  {"cd /work/repo && npm test", "cd /work/repo && npm test", true},
		"different command after the cd": {"cd /work/repo && npm run lint", "npm test", false},
		"chained after the cd":           {"cd /work/repo && npm test && rm -rf x", "npm test", false},
		"substituted directory":          {"cd $(mktemp -d) && npm test", "npm test", false},
		"cd alone proves nothing":        {"cd /work/repo", "npm test", false},
	}
	for name, c := range cases {
		view := repeatedIDView(c.observed)
		_, ok := verifyCriteria(view, "Frontend tests pass.", reviewWith(t, cite(c.cited)))
		if ok != c.want {
			t.Errorf("%s: want established=%v, got %v", name, c.want, ok)
		}
	}
}

func TestReviewIsBlockedOnlyWhenNothingFailed(t *testing.T) {
	r := func(id, status string) CriterionResult { return CriterionResult{ID: id, Status: status} }
	cases := []struct {
		name    string
		results []CriterionResult
		blocked []string
		ok      bool
	}{
		{"nothing blocked", []CriterionResult{r("AC-1", "PASSED")}, nil, false},
		{"blocked and passed", []CriterionResult{r("AC-1", "PASSED"), r("AC-2", "BLOCKED")}, []string{"AC-2"}, true},
		{"several blocked", []CriterionResult{r("AC-1", "BLOCKED"), r("AC-2", "BLOCKED")}, []string{"AC-1", "AC-2"}, true},
		{"a failure makes it a defect", []CriterionResult{r("AC-1", "FAILED"), r("AC-2", "BLOCKED")}, nil, false},
		{"unverified alone is not a blocker", []CriterionResult{r("AC-1", "UNVERIFIED")}, nil, false},
	}
	for _, tc := range cases {
		blocked, ok := reviewIsBlocked(tc.results)
		if ok != tc.ok || strings.Join(blocked, ",") != strings.Join(tc.blocked, ",") {
			t.Errorf("%s: blocked=%v ok=%v, want %v %v", tc.name, blocked, ok, tc.blocked, tc.ok)
		}
	}
}
