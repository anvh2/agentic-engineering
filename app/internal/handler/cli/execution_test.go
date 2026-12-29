package cli

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// runs is an in-memory issue workflow: one execution per issue, Start keys
// replay like the real service, and every call is counted.
type runs struct {
	mu       sync.Mutex
	byIssue  map[int64]executionapi.Execution
	keys     map[string]int64
	starts   int
	stops    int
	actors   []models.Actor
	messages []leadMessage
}

func newRuns() *runs {
	return &runs{byIssue: map[int64]executionapi.Execution{}, keys: map[string]int64{}}
}

func (r *runs) Start(ctx context.Context, req executionapi.StartRequest) (executionapi.Execution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actors = append(r.actors, models.ActorFrom(ctx))
	if issue, ok := r.keys[req.Key]; ok {
		return r.byIssue[issue], nil
	}
	if current, ok := r.byIssue[req.IssueID]; ok && current.Active {
		return executionapi.Execution{}, erp.IssueRunning
	}
	r.starts++
	e := executionapi.Execution{
		Execution:       models.Execution{ID: int64(100 + r.starts), IssueID: req.IssueID, Phase: models.ExecutionPhaseRunning, Version: 1},
		IssueKey:        "AEP-" + string(rune('0'+req.IssueID)),
		Attempt:         1,
		AttemptsLeft:    2,
		Active:          true,
		MaxReviewRounds: 3,
		Assignee:        executionapi.AgentRef{Username: "dev"},
		Reviewer:        executionapi.AgentRef{Username: "rev"},
		Repositories:    []executionapi.RepositoryState{{Name: "antra", Checkout: models.ExecutionRepository{Dir: "/tmp/wt", Branch: "ae/aep-1", Base: "main"}}},
	}
	cost := int64(1_250_000)
	e.Runs = []executionapi.Turn{{
		ExecutionTurn:   models.ExecutionTurn{ID: 9, Status: models.TurnStatus("RUNNING"), Prompt: "secret prompt", FinalText: "secret final"},
		Participant:     models.ExecutionParticipant{Username: "dev", Duty: models.Duty("ASSIGNEE")},
		NativeSessionID: "native-1",
		AttemptNumber:   1,
		Usage:           []models.Usage{{CostMicroUSD: &cost}},
	}}
	r.byIssue[req.IssueID] = e
	r.keys[req.Key] = req.IssueID
	return e, nil
}

func (r *runs) Stop(ctx context.Context, issueID int64) (executionapi.Execution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.actors = append(r.actors, models.ActorFrom(ctx))
	e, ok := r.byIssue[issueID]
	if !ok {
		return executionapi.Execution{}, erp.IssueNotFound
	}
	r.stops++
	e.Phase, e.Active, e.Version = models.ExecutionPhaseStopped, false, e.Version+1
	e.Metadata.Cause = models.ExecutionCause("OWNER_STOPPED")
	r.byIssue[issueID] = e
	return e, nil
}

func (r *runs) Get(_ context.Context, issueID int64) (executionapi.Execution, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byIssue[issueID], nil
}

func (r *runs) counts() (starts, stops int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.starts, r.stops
}

var (
	// Runtime grants carry the agent id only, like cmd/cli.go agentAccess.
	leadAgent       = Scope{AgentID: 11, ProjectID: 1, Label: "chat"}
	allProjectsLead = Scope{AgentID: 11, ProjectID: 0, Label: "chat"}
	retiredLead     = Scope{AgentID: 12, ProjectID: 1, Label: "chat"}
)

// withLeads adds an active Lead (11) and an inactive Lead (12) to the team.
func withLeads(h *harness) {
	lead := models.Role{ID: 4, Name: "lead", Status: models.RoleStatusActive}
	h.backend.mu.Lock()
	h.backend.agents = append(h.backend.agents,
		teamapi.Agent{Agent: models.Agent{ID: 11, Username: "alex", Name: "Lead Agent", Status: models.AgentStatusActive}, Role: lead},
		teamapi.Agent{Agent: models.Agent{ID: 12, Username: "gone", Name: "Gone Lead", Status: models.AgentStatusInactive}, Role: lead},
	)
	h.backend.mu.Unlock()
}

func commentBodies(h *harness, issueID int64) []string {
	h.backend.mu.Lock()
	defer h.backend.mu.Unlock()
	var out []string
	for _, issue := range h.backend.issues {
		if issue.ID == issueID {
			for _, comment := range issue.Comments {
				out = append(out, string(comment.Actor)+": "+comment.Content)
			}
		}
	}
	return out
}

func TestLeadStartsAnExecutionAndTheStartIsAttributedToTheAgent(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	code, stdout, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1")
	if code != 0 {
		t.Fatalf("start = %d, %q", code, stderr)
	}
	if !strings.Contains(stdout, "Started AEP-1 execution 101") || !strings.Contains(stdout, "session native-1") {
		t.Fatalf("stdout = %q", stdout)
	}
	if strings.Contains(stdout, "secret") {
		t.Fatalf("the plain output leaked turn text: %q", stdout)
	}
	if starts, _ := h.runs.counts(); starts != 1 {
		t.Fatalf("starts = %d", starts)
	}
	if got := commentBodies(h, 1); len(got) != 1 || got[0] != "RUNTIME: Started by lead alex through the antra CLI (execution 101)." {
		t.Fatalf("attribution = %q", got)
	}
	notified, actors := h.backend.snapshot()
	if len(notified) == 0 || notified[len(notified)-1] != 1 {
		t.Fatalf("notified = %v", notified)
	}
	for _, actor := range append(actors, h.runs.actors...) {
		if actor != models.ActorRuntime {
			t.Fatalf("a control was attributed to %q", actor)
		}
	}
}

func TestRepeatedStartKeyLaunchesOnceAndRecordsOneAttribution(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	key := uuid.NewString()
	for range 3 {
		if code, _, stderr := h.run(t, leadAgent, "issue", "start", "1", "--key", key); code != 0 {
			t.Fatalf("start = %d, %q", code, stderr)
		}
	}
	if starts, _ := h.runs.counts(); starts != 1 {
		t.Fatalf("starts = %d, want one launch for one key", starts)
	}
	if got := commentBodies(h, 1); len(got) != 1 {
		t.Fatalf("attributions = %q", got)
	}
	if code, _, _ := h.run(t, leadAgent, "issue", "start", "1"); code != ExitConflict {
		t.Fatalf("a second key on a running execution = %d, want conflict", code)
	}
}

func TestConcurrentStartsWithDifferentKeysLaunchOnlyOneExecution(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	client := h.client(t, leadAgent)
	results := make(chan error, 2)
	for _, key := range []string{uuid.NewString(), uuid.NewString()} {
		go func(key string) {
			_, err := client.StartIssue(context.Background(), "AEP-1", StartRequest{Key: key})
			results <- err
		}(key)
	}
	var succeeded, conflicted int
	for range 2 {
		err := <-results
		if err == nil {
			succeeded++
			continue
		}
		if code(err) == CodeConflict {
			conflicted++
			continue
		}
		t.Fatalf("concurrent start = %v, want one success and one conflict", err)
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("concurrent starts = %d successes, %d conflicts", succeeded, conflicted)
	}
	if starts, _ := h.runs.counts(); starts != 1 {
		t.Fatalf("workflow starts = %d, want one", starts)
	}
}

func TestOnlyAnActiveLeadMayStartOrStop(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	for _, scope := range []Scope{projectAgent, directorChat, retiredLead} {
		for _, op := range []string{"start", "stop"} {
			code, _, stderr := h.run(t, scope, "issue", op, "AEP-1", "--json")
			if code != ExitUnauthorized {
				t.Fatalf("%s by agent %d = %d, %q", op, scope.AgentID, code, stderr)
			}
			var body struct{ Error Error }
			if err := json.Unmarshal([]byte(stderr), &body); err == nil && body.Error.Code != CodeForbidden {
				t.Fatalf("%s by agent %d error = %+v", op, scope.AgentID, body.Error)
			}
		}
	}
	if starts, stops := h.runs.counts(); starts != 0 || stops != 0 {
		t.Fatalf("refused callers reached the workflow: starts %d stops %d", starts, stops)
	}
	if got := commentBodies(h, 1); len(got) != 0 {
		t.Fatalf("refused controls recorded comments: %q", got)
	}
}

func TestLeadCannotControlAnotherProjectsIssue(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, _ := h.run(t, leadAgent, "issue", "start", "OTH-2"); code != ExitUnauthorized {
		t.Fatalf("start in another project = %d", code)
	}
	if code, _, _ := h.run(t, leadAgent, "issue", "execution", "OTH-2"); code != ExitUnauthorized {
		t.Fatalf("read in another project = %d", code)
	}
	if starts, _ := h.runs.counts(); starts != 0 {
		t.Fatalf("starts = %d", starts)
	}
}

func TestAnAllProjectsLeadGrantCannotControlAnotherProjectsIssue(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	for _, op := range []string{"start", "stop"} {
		if code, _, _ := h.run(t, allProjectsLead, "issue", op, "OTH-2"); code != ExitUnauthorized {
			t.Fatalf("%s with an all-projects grant = %d, want forbidden", op, code)
		}
	}
	if starts, stops := h.runs.counts(); starts != 0 || stops != 0 {
		t.Fatalf("refused controls reached the workflow: starts %d, stops %d", starts, stops)
	}
	if got := commentBodies(h, 2); len(got) != 0 {
		t.Fatalf("refused controls recorded comments: %q", got)
	}
}

func TestLeadCannotStopAnIdleExecution(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, stderr := h.run(t, leadAgent, "issue", "stop", "AEP-1"); code != ExitNotFound || !strings.Contains(stderr, "has no execution") {
		t.Fatalf("stop without execution = %d, %q", code, stderr)
	}
	h.runs.mu.Lock()
	h.runs.byIssue[1] = executionapi.Execution{
		Execution: models.Execution{ID: 101, IssueID: 1, Phase: models.ExecutionPhaseInReview, Version: 1},
		IssueKey:  "AEP-1",
		Active:    false,
	}
	h.runs.mu.Unlock()
	if code, _, stderr := h.run(t, leadAgent, "issue", "stop", "AEP-1"); code != ExitConflict || !strings.Contains(stderr, "no running execution") {
		t.Fatalf("stop idle execution = %d, %q", code, stderr)
	}
	if _, stops := h.runs.counts(); stops != 0 {
		t.Fatalf("idle stop reached the workflow: %d calls", stops)
	}
	if got := commentBodies(h, 1); len(got) != 0 {
		t.Fatalf("idle stop recorded comments: %q", got)
	}
}

func TestLeadStopsTheExecutionAndAnyProjectAgentReadsIt(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, stderr := h.run(t, projectAgent, "issue", "execution", "AEP-1"); code != ExitNotFound {
		t.Fatalf("execution before start = %d, %q", code, stderr)
	}
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1"); code != 0 {
		t.Fatalf("start = %d, %q", code, stderr)
	}
	code, stdout, stderr := h.run(t, leadAgent, "issue", "stop", "AEP-1")
	if code != 0 || !strings.Contains(stdout, "Stopped AEP-1 execution 101") || !strings.Contains(stdout, "STOPPED (OWNER_STOPPED)") {
		t.Fatalf("stop = %d, %q, %q", code, stdout, stderr)
	}
	code, stdout, stderr = h.run(t, projectAgent, "issue", "execution", "AEP-1", "--json")
	if code != 0 {
		t.Fatalf("execution = %d, %q", code, stderr)
	}
	var result ExecutionResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	e := result.Execution
	if e.ID != 101 || e.Phase != "STOPPED" || e.Active || len(e.Turns) != 1 || e.Turns[0].NativeSession != "native-1" ||
		e.Usage.CostMicroUSD != 1_250_000 || len(e.Repositories) != 1 || e.Repositories[0].Dir != "/tmp/wt" {
		t.Fatalf("execution view = %+v", e)
	}
	if strings.Contains(stdout, "secret") {
		t.Fatalf("the JSON view leaked turn text: %q", stdout)
	}
	if got := commentBodies(h, 1); len(got) != 2 || !strings.Contains(got[1], "Stopped by lead alex") {
		t.Fatalf("attributions = %q", got)
	}
}

func TestStartRejectsMalformedRequests(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	for _, args := range [][]string{
		{"issue", "start", "AEP-1", "--key", "NOT-A-UUID"},
		{"issue", "start", "AEP-1", "--key", strings.ToUpper(uuid.NewString())},
	} {
		if code, _, _ := h.run(t, leadAgent, args...); code != ExitUsage {
			t.Fatalf("%v = %d, want usage", args, code)
		}
	}
	if code, _, _ := h.run(t, leadAgent, "issue", "start", "AEP-1", "--fresh", "--continue"); code != ExitUsage {
		t.Fatalf("--fresh --continue = %d", code)
	}
	if starts, _ := h.runs.counts(); starts != 0 {
		t.Fatalf("starts = %d", starts)
	}
}

func TestExecutionCommandsAnswerNotReadyWithoutTheWorkflow(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	h.ready.Store(false)
	if code, _, _ := h.run(t, leadAgent, "issue", "start", "AEP-1"); code != ExitUnavailable {
		t.Fatalf("start while not ready = %d", code)
	}
}

func TestALeadCannotStartFreshOrContinueWorkWhoseAttemptsAreUsedUp(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1", "--fresh"); code != ExitUnauthorized || !strings.Contains(stderr, "only the Director starts fresh") {
		t.Fatalf("fresh start by a Lead = %d, %q", code, stderr)
	}
	h.runs.mu.Lock()
	h.runs.byIssue[1] = executionapi.Execution{
		Execution: models.Execution{ID: 90, IssueID: 1, Phase: models.ExecutionPhaseFailed}, IssueKey: "AEP-1", AttemptsLeft: 0,
	}
	h.runs.mu.Unlock()
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1", "--continue"); code != ExitUnauthorized || !strings.Contains(stderr, "the Director decides") {
		t.Fatalf("continue of exhausted work = %d, %q", code, stderr)
	}
	if starts, _ := h.runs.counts(); starts != 0 {
		t.Fatalf("starts = %d", starts)
	}
	h.runs.mu.Lock()
	stopped := h.runs.byIssue[1]
	stopped.Phase, stopped.AttemptsLeft = models.ExecutionPhaseStopped, 2
	h.runs.byIssue[1] = stopped
	h.runs.mu.Unlock()
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1", "--continue"); code != 0 {
		t.Fatalf("continue of stopped work with attempts left = %d, %q", code, stderr)
	}
}

func TestALeadStartsAfterReviewOnlyWhenEveryUnfinishedDependencyPassedReview(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	dependent := h.backend.seed(1, "Dependent", models.IssueStatusTodo)
	h.goals.pending = "AEP-1"
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1"); code != 0 {
		t.Fatalf("start the dependency = %d, %q", code, stderr)
	}

	if code, _, stderr := h.run(t, leadAgent, "issue", "start", dependent.Key, "--after-review"); code != ExitConflict || !strings.Contains(stderr, "AEP-1") {
		t.Fatalf("dependency still running = %d, %q; want a conflict naming it", code, stderr)
	}
	if code, _, _ := h.run(t, projectAgent, "issue", "start", dependent.Key, "--after-review"); code != ExitUnauthorized {
		t.Fatalf("a non-Lead start after review = %d", code)
	}
	h.goals.mu.Lock()
	h.goals.reviewed = true
	h.goals.mu.Unlock()

	key := uuid.NewString()
	for range 2 {
		if code, _, stderr := h.run(t, leadAgent, "issue", "start", dependent.Key, "--after-review", "--key", key); code != 0 {
			t.Fatalf("start after review = %d, %q", code, stderr)
		}
	}
	if starts, _ := h.runs.counts(); starts != 2 {
		t.Fatalf("starts = %d, want the dependency and the dependent once each", starts)
	}
	got := commentBodies(h, dependent.ID)
	if len(got) != 1 || !strings.Contains(got[0], "after the independent review of AEP-1; the Lead answers for its integration") {
		t.Fatalf("attributions = %q", got)
	}
}

func (r *runs) Integrate(_ context.Context, issueID int64, at string) ([]executionapi.IntegrationCheck, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byIssue[issueID].Metadata.Verdict != models.ReviewVerdictApproved {
		return nil, erp.Conflictf("the issue has no independently reviewed change")
	}
	if at == "" {
		return []executionapi.IntegrationCheck{{Repository: "antra", Branch: "main"}}, nil
	}
	return []executionapi.IntegrationCheck{{Repository: "antra", Branch: "main", Commit: at, Integrated: true}}, nil
}

func TestALeadStartOfPlannedWorkWaitsForItsObjective(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	h.goals.gate = erp.Conflictf("AEP-1 waits for AEP-3 to be done, or reviewed and integrated")
	code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1")
	if code != ExitConflict || !strings.Contains(stderr, "waits for AEP-3") {
		t.Fatalf("start = %d %q", code, stderr)
	}
	if starts, _ := h.runs.counts(); starts != 0 {
		t.Fatalf("starts = %d", starts)
	}
	h.goals.gate = nil
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1"); code != 0 {
		t.Fatalf("start after the gate opens = %d %q", code, stderr)
	}
}
