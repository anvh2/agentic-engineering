package issues

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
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

// D-04, replayed from native execution NT1-01: the Codex reviewer approved,
// passed both criteria with observed commands, and added a passed standards
// check (TST-12). The runtime failed the execution as unverified while the
// verification showed every criterion PASSED. A passed supplementary check
// decides nothing; a non-passing one blocks and is shown.
func TestASupplementaryCheckNeitherHidesNorFailsTheSettlement(t *testing.T) {
	criteria := "Sum returns a+b\n`go test ./...` passes"
	view := Execution{
		Runs: []Run{{TurnID: "trn_bi5hannqssxlajeo", Duty: core.DutyReviewer, Purpose: purposeReview}},
		Commands: []Command{
			{TurnID: "trn_bi5hannqssxlajeo", Command: "/bin/zsh -lc 'git diff d77ab2b ecadeb0'", Succeeded: true},
			{TurnID: "trn_bi5hannqssxlajeo", Command: "/bin/zsh -lc 'go test ./...'", Succeeded: true},
			{TurnID: "trn_bi5hannqssxlajeo", Command: "/bin/zsh -lc 'go test -race ./...'", Succeeded: true},
		},
	}
	recorded := `[{"id":"AC-1","status":"PASSED","evidence":"Diff implements Sum(a, b int) by returning a + b.","command":"git diff d77ab2b ecadeb0"},
		{"id":"AC-2","status":"PASSED","evidence":"Go test suite passed: ok example.com/nat1 0.355s.","command":"go test ./..."},
		{"id":"TST-12","status":"%s","evidence":"Race-enabled Go test suite: ok example.com/nat1 1.358s.","command":"go test -race ./..."}]`
	review := core.Review{TurnID: "trn_bi5hannqssxlajeo", Verdict: core.VerdictApproved}

	review.Verification = strings.Replace(recorded, "%s", "PASSED", 1)
	results, ok := verifyCriteria(view, criteria, review)
	if !ok || len(results) != 2 || results[0].Status != "PASSED" || results[1].Status != "PASSED" {
		t.Fatalf("all criteria passed with a passed supplementary check: %+v ok=%v", results, ok)
	}

	review.Verification = strings.Replace(recorded, "%s", "FAILED", 1)
	results, ok = verifyCriteria(view, criteria, review)
	if ok || len(results) != 3 || results[2].ID != "TST-12" || results[2].Status != "FAILED" {
		t.Fatalf("a failed supplementary check must block and be shown: %+v ok=%v", results, ok)
	}
	if got := unresolvedCriteria(results); len(got) != 1 || got[0] != "TST-12" {
		t.Fatalf("unresolved = %v", got)
	}
	if prompt := verificationFollowUpPrompt("", results); !strings.Contains(prompt, "TST-12 (FAILED): an additional check") {
		t.Fatalf("follow-up does not name the blocking check:\n%s", prompt)
	}

	// An AC id the issue does not have is shown as unverified, with the reason.
	review.Verification = strings.Replace(recorded, `"TST-12","status":"%s"`, `"AC-3","status":"PASSED"`, 1)
	results, ok = verifyCriteria(view, criteria, review)
	if ok || len(results) != 3 || results[2].ID != "AC-3" || results[2].Status != "UNVERIFIED" ||
		!strings.HasPrefix(results[2].Evidence, "AC-3 is not an acceptance criterion") {
		t.Fatalf("an unknown criterion id must be shown and block: %+v ok=%v", results, ok)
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

func TestClassifyRejection(t *testing.T) {
	r := func(id, status, blocker string) CriterionResult {
		return CriterionResult{ID: id, Status: status, Blocker: blocker}
	}
	cases := []struct {
		name     string
		results  []CriterionResult
		kind     string
		criteria string
	}{
		{"nothing blocked", []CriterionResult{r("AC-1", "PASSED", "")}, "", ""},
		{"environment only", []CriterionResult{r("AC-1", "PASSED", ""), r("AC-2", "BLOCKED", BlockerEnvironment)}, BlockerEnvironment, "AC-2"},
		{"several environment", []CriterionResult{r("AC-1", "BLOCKED", BlockerEnvironment), r("AC-2", "BLOCKED", BlockerEnvironment)}, BlockerEnvironment, "AC-1,AC-2"},
		{"ambiguity needs the director", []CriterionResult{r("AC-1", "BLOCKED", BlockerAmbiguity)}, BlockerAmbiguity, "AC-1"},
		{"ambiguity outranks environment", []CriterionResult{r("AC-1", "BLOCKED", BlockerEnvironment), r("AC-2", "BLOCKED", BlockerAmbiguity)}, BlockerAmbiguity, "AC-2,AC-1"},
		{"missing evidence is the assignee's to supply", []CriterionResult{r("AC-1", "BLOCKED", BlockerMissingEvidence)}, "", ""},
		{"a declared defect is a defect", []CriterionResult{r("AC-1", "BLOCKED", BlockerDefect)}, "", ""},
		{"an unclassified block is never assumed to be the environment", []CriterionResult{r("AC-1", "BLOCKED", "")}, "", ""},
		{"an unknown class is unclassified", []CriterionResult{r("AC-1", "BLOCKED", "NETWORK")}, "", ""},
		{"anything actionable wins over an environment block", []CriterionResult{r("AC-1", "BLOCKED", BlockerEnvironment), r("AC-2", "BLOCKED", BlockerMissingEvidence)}, "", ""},
		{"a failure makes it a defect", []CriterionResult{r("AC-1", "FAILED", ""), r("AC-2", "BLOCKED", BlockerEnvironment)}, "", ""},
		{"unverified alone is not a blocker", []CriterionResult{r("AC-1", "UNVERIFIED", "")}, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := classifyRejection(tc.results)
			if got.Kind != tc.kind || strings.Join(got.Criteria, ",") != tc.criteria {
				t.Fatalf("classifyRejection = %+v, want %s [%s]", got, tc.kind, tc.criteria)
			}
			if got.pauses() != (tc.kind != "") {
				t.Fatalf("pauses = %v for %q", got.pauses(), tc.kind)
			}
		})
	}
}

func TestBlockerOnlyMeansSomethingOnABlockedEntry(t *testing.T) {
	review := reviewWith(t, `[{"id":"AC-1","status":"PASSED","evidence":"x","blocker":"environment_blocker"},{"id":"AC-2","status":"BLOCKED","evidence":"y","blocker":" environment_blocker "}]`)
	results, _ := verifyCriteria(Execution{}, "one\ntwo", review)
	if results[0].Blocker != "" || results[1].Blocker != BlockerEnvironment {
		t.Fatalf("blockers = %q, %q", results[0].Blocker, results[1].Blocker)
	}
}

func TestReviewDeltaNamesOnlyWhatChangedSinceThePreviousReview(t *testing.T) {
	e := &execution{}
	e.reviewer.checkouts = []workspace.Checkout{{Repository: workspace.Repository{Name: "api"}}, {Repository: workspace.Repository{Name: "web"}}}
	if got := reviewChanges(e, nil, []string{"b", "d"}); got != "" {
		t.Fatalf("the first review has no earlier snapshot: %q", got)
	}
	if got := reviewChanges(e, []string{"a", "c"}, []string{"a", "c"}); got != "" {
		t.Fatalf("an unchanged snapshot needs no delta: %q", got)
	}
	got := reviewChanges(e, []string{"a", "c"}, []string{"b", "c"})
	if !strings.Contains(got, "api: since the previous review run `git diff a b`") || strings.Contains(got, "web") {
		t.Fatalf("delta = %q", got)
	}
	if reviewDelta("", "") != "" || reReviewPrompt(e, "") != "" {
		t.Fatal("no earlier review means no delta and no continued prompt")
	}
}

// A resumed reviewer gets only what changed: no request to re-read the whole
// objective or the full diff, but the re-check of its findings, every criterion,
// its own verification and the verdict contract stay. A reviewer in a new
// session gets the full review plus the latest findings it cannot remember. The
// runtime gives both the objective and the handoff, so neither prompt asks for
// get_objective or read_messages.
func TestReReviewSendsTheMinimumDeltaOnlyToAContinuedSession(t *testing.T) {
	e := &execution{}
	e.assignee.profile.Username = "dev"
	e.reviewer.checkouts = []workspace.Checkout{{Repository: workspace.Repository{Name: "api"}, Dir: "/w/api", Base: "base"}}
	findings := latestFindings([]core.Review{{Verdict: core.VerdictChangesRequested, Summary: "nil map in handler"}})
	changes := reviewChanges(e, []string{"a"}, []string{"b"})

	continued := reReviewPrompt(e, changes)
	for _, want := range []string{"git diff a b", "Re-check each finding you raised", "every acceptance criterion", "Verify it yourself", "within the issue's constraints", "submit_review", "handoff is in your context"} {
		if !strings.Contains(continued, want) {
			t.Fatalf("continued prompt lost %q: %q", want, continued)
		}
	}
	if strings.Contains(continued, "git diff base b") || strings.Contains(continued, "get_objective") || strings.Contains(continued, "read_messages") {
		t.Fatalf("continued prompt resends the full review: %q", continued)
	}
	full := reviewPrompt(e, []string{"b"}) + reviewDelta(changes, findings)
	if strings.Contains(full, "get_objective") || strings.Contains(full, "read_messages") {
		t.Fatalf("the runtime gives the objective and handoff; the prompt must not ask for them: %q", full)
	}
	for _, want := range []string{"git diff base b", "handoff are in your context", "nil map in handler", "git diff a b"} {
		if !strings.Contains(full, want) {
			t.Fatalf("a new session's prompt lacks %q: %q", want, full)
		}
	}
	if len(continued) >= len(full) {
		t.Fatalf("continued prompt (%d bytes) is not smaller than the full one (%d)", len(continued), len(full))
	}
}

func TestBlockingReviewIsOnlyTheLatestReviewWhenItRequestedChanges(t *testing.T) {
	changes := core.Review{Verdict: core.VerdictChangesRequested, Summary: "nil map"}
	approval := core.Review{Verdict: core.VerdictApproved, Summary: "fixed"}
	if got := blockingReview([]core.Review{changes, approval}); got != nil {
		t.Fatalf("an approval supersedes the earlier findings: %+v", got)
	}
	if got := blockingReview([]core.Review{approval, changes}); got == nil || got.Summary != "nil map" {
		t.Fatalf("the latest request for changes blocks: %+v", got)
	}
	if blockingReview(nil) != nil {
		t.Fatal("no review blocks nothing")
	}
}
