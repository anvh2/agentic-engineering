package execution_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// hire adds an agent with the profile of another one, on any harness.
func hire(t *testing.T, f *execfixture.Fixture, like models.Agent, name, username string, harness models.Harness) models.Agent {
	t.Helper()
	like.ID, like.Name, like.Username, like.Harness = 0, name, username, harness
	id, err := f.DB.SaveAgent(context.Background(), like)
	if err != nil {
		t.Fatal(err)
	}
	like.ID = id
	return like
}

func assign(t *testing.T, f *execfixture.Fixture, change func(*models.Issue)) {
	t.Helper()
	issue, err := f.DB.Issue(context.Background(), f.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	change(&issue.Issue)
	if _, err := f.Work.Save(context.Background(), issue.Issue); err != nil {
		t.Fatal(err)
	}
}

func startContinued(t *testing.T, f *execfixture.Fixture) executionapi.Execution {
	t.Helper()
	view, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Continue: true})
	if err != nil {
		t.Fatalf("continue: %v", err)
	}
	return view
}

// inSession answers from a native session of its own, which the Codex mock
// would otherwise derive from the shared worktree.
func inSession(id string, response agentmock.Response) agentmock.Response {
	response.Result.NativeSessionID = id
	return response
}

func worktrees(t *testing.T, repository string) []string {
	t.Helper()
	var out []string
	for line := range strings.Lines(execfixture.Git(t, repository, "worktree", "list", "--porcelain")) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "worktree "); ok {
			out = append(out, path)
		}
	}
	return out
}

func TestContinueHandsUnfinishedWorkToAnotherProvider(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	partial := partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError)
	partial.Events = failingTests(agent.Claude)
	f.AssigneeAdapter().Queue(partial)
	f.Start(t)
	limited := f.Wait(t, models.ExecutionPhaseFailed)
	before := worktrees(t, f.Repos[0])

	second := hire(t, f, f.Assignee, "Codex Dev", "codexdev", models.HarnessCodex)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
		t.Fatalf("a plain retry with another agent: %v", err)
	}

	finish := inSession("codex-dev", f.Implement(map[string]string{"1/lib.txt": "v2\n"}))
	write := finish.Do
	finish.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		if content, err := os.ReadFile(filepath.Join(spec.Workdir, "hello.txt")); err != nil || string(content) != "partial\n" {
			t.Errorf("the earlier agent's partial work is not there: %q %v", content, err)
		}
		return write(ctx, spec)
	}
	f.Codex.Queue(finish)
	f.Codex.Queue(inSession("codex-rev", f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex))))
	startContinued(t, f)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	if view.ID == limited.ID || view.Metadata.ContinuedFrom != limited.ID || view.Attempt != 2 || view.AttemptsLeft != 2 {
		t.Fatalf("execution %d after %d, continued from %d, attempt %d, %d left", view.ID, limited.ID, view.Metadata.ContinuedFrom, view.Attempt, view.AttemptsLeft)
	}
	if after := worktrees(t, f.Repos[0]); !slices.Equal(after, before) {
		t.Fatalf("worktrees changed: %v, want %v", after, before)
	}
	first, turn, review := f.Claude.Specs()[0], f.Codex.Specs()[0], f.Codex.Specs()[1]
	if turn.Workdir != first.Workdir || review.Workdir != first.Workdir || turn.NativeSessionID != "" || review.NativeSessionID != "" {
		t.Fatalf("turn in %q resuming %q, review in %q resuming %q", turn.Workdir, turn.NativeSessionID, review.Workdir, review.NativeSessionID)
	}
	requireContains(t, turn.Prompt,
		"Objective (from the runtime", testCriteria,
		"Continue from them; do not start over",
		"usage limit",
		"changed primary: hello.txt (+1 -1)",
		"- go test ./...: failed (exit 1) [assignee]")
	if strings.Contains(turn.Prompt, "This is a retry in existing worktrees") || strings.Contains(turn.Prompt, "Your teammate is now") {
		t.Fatalf("a new session was told what only an old one needs: %s", turn.Prompt)
	}
	requireContains(t, review.Prompt, "Objective (from the runtime", "- go test ./...: failed (exit 1) [assignee]")
	if strings.Contains(review.Prompt, "The review of this issue began in another session") {
		t.Fatalf("the first review was told that another one came before it: %s", review.Prompt)
	}
	if len(view.Runs) != 3 || view.Runs[0].Participant.AgentID != f.Assignee.ID || view.Runs[1].Participant.AgentID != second.ID {
		t.Fatalf("runs = %+v", runIdentity(view.Runs))
	}
	notes := strings.Join(f.Contents(t, f.IssueID), "\n")
	requireContains(t, notes, "Continued the work of attempt 1 in the same worktrees", "Codex Dev (@codexdev) takes over from Dev Agent (@dev)")
	if strings.Contains(notes, "Kept the earlier worktree") {
		t.Fatalf("a continuation leaves no worktree behind: %s", notes)
	}
	f.CheckInvariants(t)
}

func TestContinueKeepsOpenFindingsAndTheReviewersSession(t *testing.T) {
	const finding = "The greeting in hello.txt must end with an exclamation mark."
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, finding, failingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "after?\n"}, limitError))
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Verdict != models.ReviewVerdictChangesRequested {
		t.Fatalf("setup: verdict %q", view.Metadata.Verdict)
	}
	reviewed := f.ReviewerAdapter().Specs()[0]

	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "after!\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	startContinued(t, f)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	turn, review := f.AssigneeAdapter().Specs()[2], f.ReviewerAdapter().Specs()[1]
	requireContains(t, turn.Prompt, finding, "the reviewer requested changes, which are still open", "Continue from them; do not start over")
	if turn.NativeSessionID != "" {
		t.Fatalf("another agent went on in the first one's session %q", turn.NativeSessionID)
	}
	if review.NativeSessionID == "" || review.NativeSessionID != agentmock.SessionID(agent.Codex, reviewed) || review.SessionInstructions != reviewed.Instructions {
		t.Fatalf("the reviewer lost its session: %q after %q", review.NativeSessionID, agentmock.SessionID(agent.Codex, reviewed))
	}
	requireContains(t, review.Prompt, "Your session, the worktrees and the change in them are the same", "Your teammate is now Second Dev (@dev2)")
	if strings.Contains(review.Prompt, "Objective (from the runtime") {
		t.Fatalf("a resumed session was sent the objective it holds: %s", review.Prompt)
	}
	if len(view.Metadata.SessionFrom) != 0 || view.Metadata.ReviewRounds != 1 {
		t.Fatalf("sessions still to adopt: %v; review rounds = %d, want a new count", view.Metadata.SessionFrom, view.Metadata.ReviewRounds)
	}
}

func TestContinueGivesASubmittedChangeToAnotherReviewer(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(claimed(f, change, passingTests(agent.Claude)...))
	f.ReviewerAdapter().Queue(partialTurn(nil, "Codex turn failed: You've hit your usage limit."))
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); !view.Metadata.Submitted {
		t.Fatalf("setup: %+v", view.Metadata)
	}

	second := hire(t, f, f.Reviewer, "Claude Rev", "claudrev", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.ReviewerID = &second.ID })
	f.Claude.Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	started := startContinued(t, f)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	turns := f.Claude.Specs()
	if len(turns) != 2 || view.Metadata.Verdict != models.ReviewVerdictApproved {
		t.Fatalf("%d Claude turns, verdict %q; the assignee has nothing left to do", len(turns), view.Metadata.Verdict)
	}
	requireContains(t, turns[1].Prompt, "Objective (from the runtime", "Updated the greeting.", "- go test ./...: passed [assignee]")
	handoffs := slices.DeleteFunc(f.Conversation(t, f.IssueID, 0), func(m collaborationapi.Message) bool {
		return m.Type != models.MessageTypeHandoff || m.ExecutionID == nil || *m.ExecutionID != started.ID
	})
	if len(handoffs) != 1 {
		t.Fatalf("the change is handed over once in the new execution, got %d", len(handoffs))
	}
	f.CheckInvariants(t)
}

func TestAnAgentThatMovedToAnotherHarnessContinuesInANewSession(t *testing.T) {
	for _, restart := range []bool{false, true} {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
		f.Start(t)
		f.Wait(t, models.ExecutionPhaseFailed)
		moved := f.Assignee
		moved.Harness = models.HarnessCodex
		if _, err := f.DB.SaveAgent(context.Background(), moved); err != nil {
			t.Fatal(err)
		}
		if restart {
			f.Restart(t)
		}
		if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueRetryChanged) {
			t.Fatalf("restart %t: a plain retry on another harness: %v", restart, err)
		}
		f.Codex.Queue(inSession("codex-dev", f.Implement(change)))
		f.Codex.Queue(inSession("codex-rev", f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex))))
		startContinued(t, f)
		view := f.Wait(t, models.ExecutionPhaseInReview)
		if turn := f.Codex.Specs()[0]; turn.NativeSessionID != "" || view.Assignee.Harness != models.HarnessCodex {
			t.Fatalf("restart %t: resumed %q on %s", restart, turn.NativeSessionID, view.Assignee.Harness)
		}
	}
}

func TestContinueGoesOnAfterTheRetryLimit(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	for range 3 {
		f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, "tool crashed"))
		f.Start(t)
		f.Wait(t, models.ExecutionPhaseFailed)
	}
	if view := f.View(t); view.AttemptsLeft != 0 {
		t.Fatalf("attempts left = %d", view.AttemptsLeft)
	}
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID}); !errors.Is(err, erp.IssueAttemptsExhausted) {
		t.Fatalf("retry after three failures: %v", err)
	}
	f.AssigneeAdapter().Queue(f.Implement(change, cumulativeUsage(agent.Claude, 100, 10, ptr(0.02))))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	startContinued(t, f)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	turns := f.AssigneeAdapter().Specs()
	if last := turns[3]; last.NativeSessionID != turns[0].NewSessionID || last.Workdir != turns[0].Workdir || strings.Contains(last.Prompt, "Objective (from the runtime") {
		t.Fatalf("the same agent did not go on in its session: %+v", last)
	}
	if view.Attempt != 4 || view.AttemptsLeft != 2 || view.Metadata.FirstAttemptNumber != 4 {
		t.Fatalf("attempt %d of a generation from %d, %d left", view.Attempt, view.Metadata.FirstAttemptNumber, view.AttemptsLeft)
	}
}

func TestContinueForwardsADirectorMessageToTheNewAgent(t *testing.T) {
	const decision = "Keep the old greeting as a comment."
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev "+decision); err != nil {
		t.Fatal(err)
	}
	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	startContinued(t, f)
	f.Wait(t, models.ExecutionPhaseInReview)
	prompt := f.AssigneeAdapter().Specs()[1].Prompt
	requireContains(t, prompt, decision, "during an earlier attempt of this same work")
	if strings.Count(prompt, decision) != 1 {
		t.Fatalf("the message was sent twice: %s", prompt)
	}
	for _, message := range f.Conversation(t, f.IssueID, 0) {
		if !strings.Contains(message.Content, decision) {
			continue
		}
		want := []models.MessageDelivery{{Recipient: "dev", Status: models.MessageDeliveryFailed, ForwardedTo: "dev2"}, {Recipient: "dev2", Status: models.MessageDeliveryDelivered}}
		if got := message.Metadata.Deliveries; len(got) != 2 || got[0] != want[0] || got[1].Recipient != want[1].Recipient || got[1].Status != want[1].Status {
			t.Fatalf("deliveries = %+v, want %+v", got, want)
		}
	}
}

func TestContinueRepeatsTheDirectorsUnreadNotes(t *testing.T) {
	const read, unread = "Mind the trailing newline.", "Prefer the shorter greeting."
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	comment := func(body string) {
		t.Helper()
		if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), body); err != nil {
			t.Fatal(err)
		}
	}
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	comment(read)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, "Too long.", nil))
	f.AssigneeAdapter().Queue(partialTurn(nil, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	comment(unread)
	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "hi\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	startContinued(t, f)
	f.Wait(t, models.ExecutionPhaseInReview)
	for name, prompt := range map[string]string{"assignee": f.AssigneeAdapter().LastSpec().Prompt, "reviewer": f.ReviewerAdapter().LastSpec().Prompt} {
		if strings.Count(prompt, unread) != 1 || strings.Contains(prompt, read) {
			t.Fatalf("the %s must get the unread note once and not the read one: %s", name, prompt)
		}
	}
}

func TestContinueSwapsBothAgents(t *testing.T) {
	const note = "Both of you: keep the file names."
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	if _, err := f.Service.Comment(context.Background(), f.IssueID, uuid.NewString(), "@dev @rev "+note); err != nil {
		t.Fatal(err)
	}
	third := hire(t, f, f.Reviewer, "Claude Rev", "clauderev", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID, issue.ReviewerID = &f.Reviewer.ID, &third.ID })
	f.Codex.Queue(f.Implement(change))
	f.Claude.Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	startContinued(t, f)
	f.Wait(t, models.ExecutionPhaseInReview)
	for name, prompt := range map[string]string{"assignee": f.Codex.LastSpec().Prompt, "reviewer": f.Claude.LastSpec().Prompt} {
		if strings.Count(prompt, note) != 1 {
			t.Fatalf("the %s got the message %d times: %s", name, strings.Count(prompt, note), prompt)
		}
	}
}

func TestContinueAddsARepository(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	project, err := f.DB.Project(context.Background(), f.Project)
	if err != nil {
		t.Fatal(err)
	}
	secondary := project.Repositories[1].ID
	assign(t, f, func(issue *models.Issue) { issue.Scope.RepositoryIDs = []int64{secondary} })
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/lib.txt": "v2\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, "hello.txt is missing.", nil))
	f.AssigneeAdapter().Queue(partialTurn(nil, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)

	assign(t, f, func(issue *models.Issue) { issue.Scope.RepositoryIDs = nil })
	f.AssigneeAdapter().Queue(partialTurn(nil, overloadError))
	startContinued(t, f)
	f.Wait(t, models.ExecutionPhaseFailed)
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"1/hello.txt": "after\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	turns := f.AssigneeAdapter().Specs()
	last := turns[len(turns)-1]
	if last.Workdir != turns[0].Workdir || len(view.Metadata.Repositories) != 2 || view.Metadata.Repositories[0].RepositoryID != secondary {
		t.Fatalf("turn in %q after %q, repositories %+v", last.Workdir, turns[0].Workdir, view.Metadata.Repositories)
	}
	requireContains(t, last.Prompt, "The Director added a repository to this objective: primary", "hello.txt is missing.")
	requireContains(t, f.ReviewerAdapter().LastSpec().Prompt, "The Director added a repository to this objective: primary", "- primary: not part of the previous review; run")
}

func TestARetryAfterAFailedContinuationKeepsTheWork(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	f.SetResolver(func(models.Harness, string) (string, error) { return "", errors.New("log in to Claude Code first") })
	startContinued(t, f)
	failed := f.Wait(t, models.ExecutionPhaseFailed)
	if len(failed.Metadata.UncountedAttemptNumbers) != 2 {
		t.Fatalf("a continuation in which no turn started used up an attempt: %v", failed.Metadata.UncountedAttemptNumbers)
	}
	f.SetResolver(func(models.Harness, string) (string, error) { return "", nil })
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"1/lib.txt": "v2\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	turns := f.AssigneeAdapter().Specs()
	if last := turns[len(turns)-1]; last.Workdir != turns[0].Workdir || view.ID != failed.ID {
		t.Fatalf("the retry left the inherited worktree: %q after %q", last.Workdir, turns[0].Workdir)
	}
	requireContains(t, f.AssigneeAdapter().LastSpec().Prompt, "changed primary: hello.txt", "Continue from them; do not start over")
	if files := view.Metadata.Repositories[0].Files; len(files) != 1 || files[0].Path != "hello.txt" {
		t.Fatalf("the earlier change is not part of the result: %+v", files)
	}
}

func TestContinuingAnEscalation(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(blockedTurn(f, 1))
	f.Start(t)
	if view := f.Wait(t, models.ExecutionPhaseFailed); view.Metadata.Cause != models.ExecutionCauseEscalation {
		t.Fatalf("setup: cause %q", view.Metadata.Cause)
	}
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Continue: true}); !errors.Is(err, erp.IssueEscalationNeedsDecision) {
		t.Fatalf("the same agents without a decision: %v", err)
	}
	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	startContinued(t, f)
	f.Wait(t, models.ExecutionPhaseInReview)
	requireContains(t, f.AssigneeAdapter().Specs()[1].Prompt, "the issue does not say which API version to target")
}

func TestAContinuationSurvivesFailureAndRestart(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, "Not yet.", failingTests(agent.Codex)))
	f.AssigneeAdapter().Queue(partialTurn(nil, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })

	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "mine\n"}, overloadError))
	startContinued(t, f)
	f.Wait(t, models.ExecutionPhaseFailed)
	f.Restart(t)
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "done\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if view.Attempt != 3 || view.Metadata.ContinuedFrom == 0 {
		t.Fatalf("attempt %d, continued from %d", view.Attempt, view.Metadata.ContinuedFrom)
	}
	last := f.AssigneeAdapter().LastSpec()
	if last.NativeSessionID == "" || !strings.Contains(last.Prompt, "Not yet.") {
		t.Fatalf("the retry lost the session or the findings: %+v", last)
	}
	if review := f.ReviewerAdapter().LastSpec(); review.NativeSessionID == "" || !strings.Contains(review.Prompt, "Second Dev (@dev2)") {
		t.Fatalf("the reviewer lost its session across the continuation: %+v", review)
	}
}

func TestAContinuedSessionReportsItsUsageOnce(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, "Not yet.", nil, cumulativeUsage(agent.Codex, 100, 10, nil)))
	f.AssigneeAdapter().Queue(partialTurn(nil, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	second := hire(t, f, f.Assignee, "Second Dev", "dev2", models.HarnessClaude)
	assign(t, f, func(issue *models.Issue) { issue.AssigneeID = &second.ID })
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/hello.txt": "done\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex), cumulativeUsage(agent.Codex, 260, 35, nil)))
	startContinued(t, f)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	var reported [][2]int64
	for _, run := range view.Runs {
		for _, usage := range run.Usage {
			if run.Participant.Duty == models.DutyReviewer {
				reported = append(reported, [2]int64{*usage.UncachedInput, *usage.Output})
			}
		}
	}
	if want := [][2]int64{{100, 10}, {160, 25}}; !slices.Equal(reported, want) {
		t.Fatalf("reviewer usage per turn = %v, want %v", reported, want)
	}
}

func TestContinueRefusals(t *testing.T) {
	limited := func(t *testing.T, options execfixture.Options) *execfixture.Fixture {
		t.Helper()
		options.Description = testCriteria
		f := execfixture.New(t, options)
		f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
		f.Start(t)
		f.Wait(t, models.ExecutionPhaseFailed)
		return f
	}
	request := func(f *execfixture.Fixture) executionapi.StartRequest {
		return executionapi.StartRequest{IssueID: f.IssueID, Continue: true}
	}
	refuse := func(t *testing.T, f *execfixture.Fixture, req executionapi.StartRequest, want error) {
		t.Helper()
		calls := f.Claude.Calls() + f.Codex.Calls()
		if _, err := f.Service.Start(context.Background(), req); !errors.Is(err, want) {
			t.Fatalf("error = %v, want %v", err, want)
		}
		if got := f.Claude.Calls() + f.Codex.Calls(); got != calls {
			t.Fatalf("a refused start ran %d turns", got-calls)
		}
	}
	t.Run("nothing to continue", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{})
		refuse(t, f, request(f), erp.IssueNothingToContinue)
	})
	t.Run("fresh and continue together", func(t *testing.T) {
		f := limited(t, execfixture.Options{})
		req := request(f)
		req.Fresh = true
		refuse(t, f, req, erp.IssueInvalid)
	})
	t.Run("the reviewer wrote the work", func(t *testing.T) {
		f := limited(t, execfixture.Options{})
		assign(t, f, func(issue *models.Issue) { issue.AssigneeID, issue.ReviewerID = &f.Reviewer.ID, &f.Assignee.ID })
		refuse(t, f, request(f), erp.IssueReviewerWroteWork)
	})
	t.Run("another base branch", func(t *testing.T) {
		f := limited(t, execfixture.Options{})
		execfixture.Git(t, f.Repos[0], "branch", "release")
		execfixture.Git(t, f.Repos[1], "branch", "release")
		assign(t, f, func(issue *models.Issue) { issue.Scope.BaseBranch = "release" })
		refuse(t, f, request(f), erp.IssueContinueChanged)
	})
	t.Run("a repository left the scope", func(t *testing.T) {
		f := limited(t, execfixture.Options{})
		repository := f.View(t).Metadata.Repositories[1].RepositoryID
		assign(t, f, func(issue *models.Issue) { issue.Scope.RepositoryIDs = []int64{repository} })
		refuse(t, f, request(f), erp.IssueContinueChanged)
	})
	t.Run("the worktree is gone", func(t *testing.T) {
		f := limited(t, execfixture.Options{})
		if err := os.RemoveAll(f.AssigneeAdapter().Specs()[0].Workdir); err != nil {
			t.Fatal(err)
		}
		refuse(t, f, request(f), erp.IssueWorkspaceChanged)
	})
	t.Run("a result waits for the Director", func(t *testing.T) {
		f := execfixture.New(t, execfixture.Options{Description: testCriteria})
		runToReview(t, f)
		refuse(t, f, request(f), erp.IssueInvalid)
	})
}

func TestAContinuationIsReplayedByItsKey(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	f.AssigneeAdapter().Queue(partialTurn(map[string]string{"0/hello.txt": "partial\n"}, limitError))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseFailed)
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Codex)))
	request := executionapi.StartRequest{IssueID: f.IssueID, Key: "continue-1", Continue: true}
	first, err := f.Service.Start(context.Background(), request)
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.Service.Start(context.Background(), request)
	if err != nil || again.ID != first.ID {
		t.Fatalf("replay = %d %v, want %d", again.ID, err, first.ID)
	}
	f.Wait(t, models.ExecutionPhaseInReview)
	for name, other := range map[string]executionapi.StartRequest{
		"retry": {IssueID: f.IssueID, Key: "continue-1"},
		"fresh": {IssueID: f.IssueID, Key: "continue-1", Fresh: true},
	} {
		if _, err := f.Service.Start(context.Background(), other); !errors.Is(err, erp.Conflict) {
			t.Fatalf("the key of a continuation reused for a %s: %v", name, err)
		}
	}
}
