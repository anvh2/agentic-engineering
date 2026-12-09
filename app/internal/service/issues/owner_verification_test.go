package issues

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// aep08Criteria is the acceptance text of AEP-08 Attempts 1 and 2, verbatim.
const aep08Criteria = `- [ ] Both native harnesses execute successfully.
- [ ] Exactly 4 execution turns and 2 native sessions.
- [ ] Both agents reuse their original sessions during revision and re-review.
- [ ] Configured model and reasoning effort are applied, with effective values recorded when available.
- [ ] No unexpected persistent transport fallback.
- [ ] Token usage, cache usage, and execution duration are recorded with correct scope and provenance.
- [ ] No telemetry loss, duplicate execution, or unexpected replay conflicts.
- [ ] Final review verdict is APPROVED.
- [ ] Only the specified Markdown artifact is changed.
- [ ] No application source code or global configuration changes.

Runtime and telemetry criteria must be independently verified by the owner after execution. The Reviewer evaluates the delivered artifact.`

// The Director's closing note was parsed as AC-11 in Attempt 2, a criterion no
// agent could ever pass. In a list, only items are criteria; the note stays
// visible to the reviewer as context.
func TestADirectorNoteBesideAListIsNotACriterion(t *testing.T) {
	criteria := criteriaOf(aep08Criteria)
	if len(criteria) != 10 || criteria[0] != "Both native harnesses execute successfully." || criteria[9] != "No application source code or global configuration changes." {
		t.Fatalf("criteria = %d %q", len(criteria), criteria)
	}
	text := verificationInstructions(aep08Criteria)
	if strings.Contains(text, "AC-11") || !strings.Contains(text, "Director notes (context, not criteria):\nRuntime and telemetry criteria") {
		t.Fatalf("instructions: %s", text)
	}
	if !strings.Contains(text, "OWNER_VERIFICATION") {
		t.Fatal("the reviewer must be offered the owner-verification class")
	}
	// Text without a list keeps one criterion per line, as before.
	if got := criteriaOf("One.\nTwo."); len(got) != 2 {
		t.Fatalf("plain lines: %q", got)
	}
	if got := criteriaOf("1. One\n2) Two\n* [x] Three"); strings.Join(got, "|") != "One|Two|Three" {
		t.Fatalf("list markers: %q", got)
	}
}

func TestOwnerVerificationIsNeverEstablishedAndNeverActionable(t *testing.T) {
	review := core.Review{TurnID: "r", Verification: `[{"id":"AC-1","status":"PASSED","evidence":"diff shows one file"},` +
		`{"id":"AC-2","status":"BLOCKED","blocker":"owner_verification","evidence":"turn count lives in the owner's database"}]`}
	results, passed := verifyCriteria(Execution{}, "- One file changed.\n- Exactly 4 turns.", review)
	if passed {
		t.Fatal("an owner-scoped criterion must never count as established")
	}
	if !onlyOwnerPending(results) || strings.Join(ownerPending(results), ",") != "AC-2" {
		t.Fatalf("results = %+v", results)
	}
	if c := classifyRejection(results); c.Kind != BlockerOwner || !c.pauses() {
		t.Fatalf("an owner-only rejection pauses for the Director: %+v", c)
	}
	for name, other := range map[string]string{
		"failed":           `{"id":"AC-1","status":"FAILED","evidence":"two files changed"}`,
		"missing evidence": `{"id":"AC-1","status":"BLOCKED","blocker":"MISSING_EVIDENCE","evidence":"no test"}`,
		"defect":           `{"id":"AC-1","status":"BLOCKED","blocker":"IMPLEMENTATION_DEFECT","evidence":"broken command"}`,
	} {
		review.Verification = `[` + other + `,{"id":"AC-2","status":"BLOCKED","blocker":"OWNER_VERIFICATION","evidence":"owner"}]`
		results, _ := verifyCriteria(Execution{}, "- One file changed.\n- Exactly 4 turns.", review)
		if onlyOwnerPending(results) || classifyRejection(results).Kind != "" {
			t.Fatalf("%s: an actionable criterion beside an owner one is an ordinary rejection: %+v", name, results)
		}
	}
	if onlyOwnerPending([]CriterionResult{{ID: "AC-1", Status: "PASSED"}}) {
		t.Fatal("nothing pending is not owner-pending")
	}
}

// The follow-up for an incomplete approval names only what the reviewer can
// still establish, never the Director's own criteria.
func TestFollowUpNeverAsksForOwnerEvidence(t *testing.T) {
	prompt := verificationFollowUpPrompt("", []CriterionResult{
		{ID: "AC-1", Status: "UNVERIFIED", Command: "go test ./..."},
		{ID: "AC-2", Status: "BLOCKED", Blocker: BlockerOwner},
	})
	if !strings.Contains(prompt, "AC-1") || strings.Contains(prompt, "AC-2") {
		t.Fatalf("prompt: %s", prompt)
	}
}
