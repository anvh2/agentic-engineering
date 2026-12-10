package issues

import (
	"strings"
	"testing"
)

// aep12Criteria are the acceptance criteria of the AEP-12 task, verbatim. AC-4
// mentions go vet and go test -race only as the checks a fix would need, and
// the task changed no source.
const aep12Criteria = "- AC-1: For each of `git rev-parse --git-dir --git-common-dir`, `git status --short`, `git diff --stat`, `git add` of a scratch file and `git commit`, the evidence file gives the exact command, the exit status and, for a failure, the first denial or error line, together with the output of `codex --version`.\n" +
	"- AC-4: The evidence gives a defect verdict (CONFIRMED, CONFIRMED AND ALREADY MITIGATED, or NOT REPRODUCIBLE) with its justification. A fix is made only if a defect is not already mitigated; it widens no sandbox and adds a deterministic regression test that fails without it, verified with gofmt, go vet and go test -race on the affected packages. With no defect to fix, no source file changes.\n"

// The reviewer inspected the evidence file and the diff; nothing was a test
// run, because no source changed. AEP-12 turned this into UNVERIFIED because
// the criterion text contains the words "test", "vet" and "race".
func TestAEP12ReviewerInspectionPassesACriterionThatOnlyMentionsTests(t *testing.T) {
	view := repeatedIDView("git diff --stat", "git status --short")
	results, ok := verifyCriteria(view, aep12Criteria, reviewWith(t, `[
		{"id":"AC-1","status":"PASSED","evidence":"the evidence file lists each command with its exit status","command":"git status --short"},
		{"id":"AC-2","status":"PASSED","evidence":"verdict CONFIRMED AND ALREADY MITIGATED; git diff --stat shows only the evidence file, so no fix was needed","command":"git diff --stat"}]`))
	if !ok || results[1].Status != "PASSED" {
		t.Fatalf("results = %+v ok=%v, want an inspected criterion to pass without a test run", results, ok)
	}
}

func TestACitedVerificationCommandMustStillHaveBeenObserved(t *testing.T) {
	view := repeatedIDView("git diff --stat")
	for _, criterion := range []string{"The change is documented.", "Backend tests pass."} {
		results, ok := verifyCriteria(view, criterion, reviewWith(t, `[{"id":"AC-1","status":"PASSED","evidence":"ran the suite","command":"go test ./..."}]`))
		if ok || results[0].Status != "UNVERIFIED" {
			t.Errorf("%q: a claimed test run that was never observed must not pass: %+v ok=%v", criterion, results, ok)
		}
	}
}

func TestCriterionSpecIsReadFromWhatTheDirectorWroteNotFromKeywords(t *testing.T) {
	for _, tc := range []struct {
		text     string
		kind     CriterionKind
		declared bool
		commands int
	}{
		{"Backend tests pass and the race detector is clean.", KindEvidenceReview, false, 0},
		{"The docs explain how to build and test the app.", KindEvidenceReview, false, 0},
		{"`go test -race ./...` passes.", KindAutomated, false, 1},
		{"Verified with `go vet ./...` and `git diff --stat`.", KindAutomated, false, 1},
		{"The evidence quotes `git status --short` output.", KindEvidenceReview, false, 0},
		{"AC-2: [manual] The Director's live database shows the new column.", KindManual, true, 0},
		{"[automated] The suite is green.", KindAutomated, true, 0},
		{"[Conditional] If a defect is found, `go test ./pkg` covers it.", KindConditional, true, 1},
		{"[evidence] `go test ./...` output is quoted.", KindEvidenceReview, true, 1},
	} {
		spec := criterionSpecOf(tc.text)
		if spec.Kind != tc.kind || spec.Declared != tc.declared || len(spec.Commands) != tc.commands {
			t.Errorf("%q: spec = %+v, want kind %s declared %v with %d commands", tc.text, spec, tc.kind, tc.declared, tc.commands)
		}
	}
}

func TestAutomatedCriterionNeedsAnObservedPassingCommand(t *testing.T) {
	view := repeatedIDView("go test ./...")
	entry := func(command string) string {
		return `[{"id":"AC-1","status":"PASSED","evidence":"suite ran","command":"` + command + `"}]`
	}
	for _, criterion := range []string{"[automated] The suite is green.", "`go test ./...` passes."} {
		if results, ok := verifyCriteria(view, criterion, reviewWith(t, entry("go test ./..."))); !ok || results[0].Status != "PASSED" {
			t.Errorf("%q: an observed passing command establishes it: %+v", criterion, results)
		}
		for _, command := range []string{"", "git diff --stat", "go test ./other"} {
			if results, ok := verifyCriteria(view, criterion, reviewWith(t, entry(command))); ok || results[0].Status != "UNVERIFIED" {
				t.Errorf("%q with command %q: must be unverified: %+v", criterion, command, results)
			}
		}
	}
}

func TestManualCriterionIsNeverPassedByAReview(t *testing.T) {
	results, ok := verifyCriteria(repeatedIDView(), "[manual] The live database holds the migration.",
		reviewWith(t, `[{"id":"AC-1","status":"PASSED","evidence":"looks right"}]`))
	if ok || results[0].Status != "BLOCKED" || results[0].Blocker != BlockerOwner {
		t.Fatalf("results = %+v ok=%v, want it left to the Director", results, ok)
	}
	if !onlyOwnerPending(results) {
		t.Fatal("a review whose only open criterion is manual has nothing an agent can act on")
	}
}

func TestConditionalCriterionMayBeNotApplicableOnlyWithAReason(t *testing.T) {
	criteria := "[conditional] If a defect is found, a regression test covers it.\n[evidence] The report is written."
	for name, tc := range map[string]struct {
		entry string
		ok    bool
		want  string
	}{
		"not applicable with a reason":    {`{"id":"AC-1","status":"NOT_APPLICABLE","evidence":"no defect was found"}`, true, StatusNotApplicable},
		"not applicable without a reason": {`{"id":"AC-1","status":"NOT_APPLICABLE","evidence":""}`, false, "UNVERIFIED"},
		"applies and is inspected":        {`{"id":"AC-1","status":"PASSED","evidence":"test added in x_test.go"}`, true, "PASSED"},
	} {
		results, ok := verifyCriteria(repeatedIDView(), criteria, reviewWith(t, `[`+tc.entry+`,{"id":"AC-2","status":"PASSED","evidence":"read it"}]`))
		if ok != tc.ok || results[0].Status != tc.want {
			t.Errorf("%s: results = %+v ok=%v, want %s ok=%v", name, results, ok, tc.want, tc.ok)
		}
	}
	// Nothing else may claim it.
	results, ok := verifyCriteria(repeatedIDView(), criteria, reviewWith(t, `[{"id":"AC-1","status":"PASSED","evidence":"e"},{"id":"AC-2","status":"NOT_APPLICABLE","evidence":"skipped"}]`))
	if ok || results[1].Status != "UNVERIFIED" {
		t.Fatalf("an evidence criterion cannot be not applicable: %+v ok=%v", results, ok)
	}
}

func TestFollowUpReasonMatchesHowTheCriterionIsEstablished(t *testing.T) {
	criteria := "[automated] The suite is green.\nThe report is written.\n`go vet ./...` is clean."
	results := []CriterionResult{
		{ID: "AC-1", Status: "UNVERIFIED", Evidence: "ran it"},
		{ID: "AC-2", Status: "UNVERIFIED"},
		{ID: "AC-3", Status: "UNVERIFIED", Evidence: "clean", Command: "go vet ./..."},
	}
	prompt := verificationFollowUpPrompt(criteria, results)
	for _, want := range []string{
		"- AC-1 (UNVERIFIED): it is established by a check you run",
		"- AC-2 (UNVERIFIED): no evidence was recorded; state what you inspected, or run the check it asks for",
		"- AC-3 (UNVERIFIED): the cited command was not observed to succeed",
	} {
		if !strings.Contains(prompt, want) {
			t.Errorf("follow-up lacks %q:\n%s", want, prompt)
		}
	}
	if strings.Contains(prompt, "no command was cited") || strings.Contains(prompt, "Run each of those checks yourself") {
		t.Errorf("an inspection criterion must not be told to run a command:\n%s", prompt)
	}
}

func TestReviewerInstructionsLabelOnlyTheCriteriaThatNeedMoreThanInspection(t *testing.T) {
	text := verificationInstructions("The report is written.\n[manual] The live database holds it.\n`go test ./...` passes.\n[conditional] If it fails, add a test.")
	for _, want := range []string{"AC-1 The report is written.\n", "AC-2 [manual] The live database holds it. [owner only]", "[run a check]", "[conditional]", "NOT_APPLICABLE"} {
		if !strings.Contains(text, want) {
			t.Errorf("instructions lack %q:\n%s", want, text)
		}
	}
}
