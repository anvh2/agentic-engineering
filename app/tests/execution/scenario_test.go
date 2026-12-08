package execution_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/scenario"
)

// runScenario replays a fixture through the production workflow and returns
// what each simulated turn actually received.
func runScenario(t *testing.T, name string, options execfixture.Options, want issues.Phase) (*execfixture.Fixture, *scenario.Run) {
	t.Helper()
	sc, err := scenario.Load(name)
	if err != nil {
		t.Fatal(err)
	}
	f := execfixture.New(t, options)
	run := scenario.Queue(f, sc)
	f.Start(t)
	f.Wait(t, want)
	return f, run
}

func requireNoViolations(t *testing.T, run *scenario.Run) {
	t.Helper()
	for _, rec := range run.Records() {
		for _, v := range rec.Violations {
			t.Errorf("turn %s: %s", rec.Turn, v)
		}
	}
}

func TestRound1SimpleAutonomousTask(t *testing.T) {
	f, run := runScenario(t, "round1-simple", execfixture.Options{Criteria: testCriteria}, issues.PhaseInReview)
	requireNoViolations(t, run)
	records := run.Records()
	if len(records) != 2 || records[0].Duty != "ASSIGNEE" || records[1].Duty != "REVIEWER" {
		t.Fatalf("a simple task needs exactly one implementation and one review turn: %+v", records)
	}
	view := f.View(t)
	if len(view.Runs) != 2 {
		t.Fatalf("no extra turns, no revision: %d runs", len(view.Runs))
	}
	for _, r := range view.Runs {
		if r.Context.PhasePromptBytes == 0 || r.Context.InjectedBootstrapBytes == 0 && !r.Context.Resumed {
			t.Fatalf("context overhead must be measured per turn: %+v", r.Context)
		}
	}
	if _, err := f.Service.Accept(context.Background(), f.IssueID, "verified"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(records[0].Instructions, "Verify everything") {
		t.Fatal("mandatory engineering context must reach the developer")
	}
}

func TestRound2ReviewAndRevision(t *testing.T) {
	f, run := runScenario(t, "round2-revision", execfixture.Options{Criteria: testCriteria}, issues.PhaseInReview)
	requireNoViolations(t, run)
	records := run.Records()
	if len(records) != 4 {
		t.Fatalf("defect, finding, fix and approval need four turns: %d", len(records))
	}
	if records[1].Verdict != "CHANGES_REQUESTED" || records[3].Verdict != "APPROVED" {
		t.Fatalf("the reviewer must find the seeded defect by inspection and approve the fix: %q %q", records[1].Verdict, records[3].Verdict)
	}
	view := f.View(t)
	if len(view.Runs) != 4 || view.Phase != issues.PhaseInReview {
		t.Fatalf("ready for the Director with the full history: %d runs, phase %s", len(view.Runs), view.Phase)
	}
}

var roundKnowledge = []execfixture.KnowledgeDoc{
	{ID: "dna", Path: "knowledge/ENGINEERING.md", Kind: "engineering", Load: "bootstrap", Body: "# Engineering DNA\nVerify everything."},
	{ID: "security", Path: "knowledge/SECURITY.md", Kind: "standards", Load: "bootstrap", Body: "# Security\nNever log secrets. Validate every input."},
	{ID: "go-standards", Path: "knowledge/go.md", Kind: "standards", Load: "on-demand", Languages: []string{"go"}, Body: "# Go\nWrap errors with context."},
	{ID: "ts-standards", Path: "knowledge/ts.md", Kind: "standards", Load: "on-demand", Languages: []string{"typescript"}, Body: "# TypeScript standard body"},
	{ID: "database-guide", Path: "knowledge/db.md", Kind: "guides", Load: "on-demand", Capabilities: []string{"database"}, Body: "# Database\nMigrations are reversible."},
	{ID: "ui-skill", Path: "knowledge/ui.md", Kind: "skills", Load: "on-demand", Capabilities: []string{"ui"}, Body: "# UI skill body"},
	{ID: "quality-standard", Path: "knowledge/quality.md", Kind: "guides", Load: "on-demand", Capabilities: []string{"quality"}, Body: "# Quality\nCheck error paths."},
}

func TestRound4KnowledgeDrivenEngineering(t *testing.T) {
	f, run := runScenario(t, "round4-knowledge", execfixture.Options{
		Criteria: "The migration is reversible.", Title: "Add a database migration for the user service",
		Description: "Go service change.", Languages: []string{"go"}, Knowledge: roundKnowledge,
	}, issues.PhaseInReview)
	requireNoViolations(t, run)
	view := f.View(t)
	reads := 0
	for _, r := range view.Runs {
		reads += r.Context.KnowledgeReads
		if r.Context.RepeatedKnowledgeReads != 0 {
			t.Fatalf("a document must not be read twice in one turn: %+v", r.Context)
		}
	}
	if reads != 3 {
		t.Fatalf("reads must come from actual tool calls: want go-standards, database-guide and quality-standard, got %d", reads)
	}
	for _, rec := range run.Records() {
		if len(rec.Read) == 0 {
			t.Fatalf("turn %s retrieved nothing", rec.Turn)
		}
		for _, banned := range []string{"UI skill body", "TypeScript standard body", "Wrap errors with context", "Migrations are reversible"} {
			if strings.Contains(rec.Instructions+rec.Prompt, banned) {
				t.Fatalf("on-demand document bodies must not be injected (%q) in turn %s", banned, rec.Turn)
			}
		}
	}
}

func TestRound5TargetedVerificationFollowUp(t *testing.T) {
	f, run := runScenario(t, "round5-verification", execfixture.Options{Criteria: testCriteria}, issues.PhaseInReview)
	requireNoViolations(t, run)
	records := run.Records()
	if len(records) != 3 || records[2].Phase != "verify" {
		t.Fatalf("the runtime must dispatch one targeted follow-up after an incomplete approval: %+v", records)
	}
	if len(records[2].Prompt) >= len(records[1].Prompt)+len(records[1].Instructions) {
		t.Fatalf("the follow-up must carry less than the original review context: %d bytes", len(records[2].Prompt))
	}
	view := f.View(t)
	for _, result := range view.Verification {
		if result.Status != "PASSED" {
			t.Fatalf("finalization requires every criterion established: %+v", view.Verification)
		}
	}
}

// Round 3: context crosses sessions only as the compact handoff the runtime
// builds, never as a replay of another session's transcript or prompt.
func TestRound3MultiSessionHandoffCarriesFindingsNotTranscripts(t *testing.T) {
	_, run := runScenario(t, "round2-revision", execfixture.Options{Criteria: testCriteria}, issues.PhaseInReview)
	requireNoViolations(t, run)
	records := run.Records()
	if len(records) != 4 {
		t.Fatalf("developer, reviewer, revision and re-review turns expected: %d", len(records))
	}
	developer, reviewer, revision, rereview := records[0], records[1], records[2], records[3]
	if developer.Session == reviewer.Session || developer.Session != revision.Session || reviewer.Session != rereview.Session {
		t.Fatalf("each duty keeps its own native session across revision: %s %s %s %s", developer.Session, reviewer.Session, revision.Session, rereview.Session)
	}
	if revision.Instructions != "" || rereview.Instructions != "" {
		t.Fatal("a resumed session must not be sent its bootstrap again")
	}
	// The resumed reviewer continues its conversation: only what changed, not
	// a second full review request on top of the delta.
	if !strings.Contains(rereview.Prompt, "revised the change you reviewed") || strings.Contains(rereview.Prompt, "Independently review the change") ||
		len(rereview.Prompt) >= len(reviewer.Prompt) {
		t.Fatalf("the re-review of a resumed session must be the delta only (%d bytes vs %d): %s", len(rereview.Prompt), len(reviewer.Prompt), rereview.Prompt)
	}
	for _, rec := range []scenario.PromptRecord{revision, rereview} {
		for _, foreign := range []string{developer.Prompt, reviewer.Prompt, developer.Instructions, reviewer.Instructions} {
			if foreign != "" && strings.Contains(rec.Prompt, foreign) {
				t.Fatalf("turn %s replays another turn's context", rec.Turn)
			}
		}
		// The first prompt of a session carries the objective and its unread
		// handoff (M1), instead of two tool round-trips that returned them.
		if len(rec.Prompt) > 3000 {
			t.Fatalf("the handoff prompt must stay compact: %d bytes", len(rec.Prompt))
		}
	}
	if len(revision.Observed.Messages) == 0 {
		t.Fatal("the revision turn must read the reviewer's findings through collaboration, not its prompt")
	}
}

// TestCurrentCheckoutHappyPath verifies the persisted policy at the harness
// boundary and checks that acceptance leaves the Director's branch intact.
func TestCurrentCheckoutHappyPath(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Criteria: testCriteria, Policy: working.Current})
	heads := make([]string, len(f.Repos))
	for i, dir := range f.Repos {
		execfixture.Git(t, dir, "checkout", "-b", "feature/current-checkout")
		heads[i] = execfixture.Git(t, dir, "rev-parse", "HEAD")
	}
	sc, err := scenario.Load("round1-simple")
	if err != nil {
		t.Fatal(err)
	}
	run := scenario.Queue(f, sc)
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)
	requireNoViolations(t, run)
	dev := f.AssigneeAdapter().Specs()
	rev := f.ReviewerAdapter().Specs()
	if len(dev) != 1 || len(rev) != 1 {
		t.Fatalf("expected one developer and one reviewer turn, got %d and %d", len(dev), len(rev))
	}
	if dev[0].Workdir != f.Repos[0] || len(dev[0].AddDirs) == 0 || dev[0].AddDirs[0] != f.Repos[1] {
		t.Fatalf("developer did not receive current checkouts: %q, %v", dev[0].Workdir, dev[0].AddDirs)
	}
	if rev[0].Workdir == f.Repos[0] {
		t.Fatal("reviewer must inspect an independent snapshot")
	}
	if len(view.Repositories) != len(f.Repos) {
		t.Fatalf("unexpected repository count: %d", len(view.Repositories))
	}
	for i, dir := range f.Repos {
		if view.Repositories[i].AssigneeDir != dir || view.Repositories[i].ReviewerDir == dir {
			t.Fatalf("incorrect recorded workspace binding for %s", dir)
		}
	}
	if _, err := f.Service.Accept(context.Background(), f.IssueID, "verified current checkout"); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, issues.PhaseAccepted)
	files := []string{"hello.txt", "lib.txt"}
	want := []string{"after\n", "v2\n"}
	for i, dir := range f.Repos {
		if got := execfixture.Git(t, dir, "rev-parse", "HEAD"); got != heads[i] {
			t.Fatalf("HEAD changed in %s: %s", dir, got)
		}
		if got := strings.TrimSpace(execfixture.Git(t, dir, "branch", "--show-current")); got != "feature/current-checkout" {
			t.Fatalf("branch changed in %s: %s", dir, got)
		}
		body, err := os.ReadFile(filepath.Join(dir, files[i]))
		if err != nil || string(body) != want[i] {
			t.Fatalf("current checkout delivery %s: %q, %v", dir, body, err)
		}
		if got := execfixture.Git(t, dir, "worktree", "list", "--porcelain"); strings.Contains(got, "-assignee-") {
			t.Fatalf("unexpected assignee worktree: %s", got)
		}
	}
}
