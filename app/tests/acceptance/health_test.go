package acceptance_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/external/workspace"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// The Health Service scenario. A Go backend and a JavaScript frontend live in
// two disposable Git repositories. The mock Developer writes real code and runs
// the real `go test` and `node --test` in its worktrees; the mock Reviewer
// inspects the submitted snapshot in its own worktrees, runs the same commands
// itself and decides from what it finds. Nothing in the application decides the
// outcome: SQLite, Git, worktrees, the runner, MCP and the review gates are real.

const healthCriteria = "Backend GET /health returns 200 with {\"status\":\"ok\"}.\n" +
	"Frontend shows the healthy state.\n" +
	"Frontend shows the unavailable state.\n" +
	"Backend tests pass.\n" +
	"Frontend tests pass."

const (
	goTest   = "go test ./..."
	nodeTest = "node --test"
)

func backendServer(status string) string {
	return fmt.Sprintf(`package backend

import (
	"encoding/json"
	"net/http"
)

// NewMux serves the service endpoints.
func NewMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"status": %q}); err != nil {
			http.Error(w, "encode health", http.StatusInternalServerError)
		}
	})
	return mux
}
`, status)
}

func backendTest(status string) string {
	return fmt.Sprintf(`package backend

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	rec := httptest.NewRecorder()
	NewMux().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status code = %%d", rec.Code)
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["status"] != %q {
		t.Fatalf("body = %%q, %%v", rec.Body.String(), err)
	}
}

func TestHealthRejectsOtherMethods(t *testing.T) {
	rec := httptest.NewRecorder()
	NewMux().ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/health", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status code = %%d", rec.Code)
	}
}
`, status)
}

const frontendStatus = `export function render(state) {
  if (state === "healthy") return "Service healthy";
  if (state === "unavailable") return "Service unavailable";
  return "Checking service";
}

export async function check(fetchFn) {
  try {
    const response = await fetchFn("/health");
    if (!response.ok) return "unavailable";
    const body = await response.json();
    return body.status === "ok" ? "healthy" : "unavailable";
  } catch {
    return "unavailable";
  }
}
`

const frontendTest = `import test from "node:test";
import assert from "node:assert/strict";
import { check, render } from "./status.mjs";

test("healthy state", async () => {
  const state = await check(async () => ({ ok: true, json: async () => ({ status: "ok" }) }));
  assert.equal(render(state), "Service healthy");
});

test("unavailable when the request fails", async () => {
  const state = await check(async () => { throw new Error("offline"); });
  assert.equal(render(state), "Service unavailable");
});

test("unavailable on a non-200 response", async () => {
  const state = await check(async () => ({ ok: false, json: async () => ({}) }));
  assert.equal(render(state), "Service unavailable");
});
`

type healthScenario struct{ f *execfixture.Fixture }

// newHealth seeds the two repositories and opens the application over them.
func newHealth(t *testing.T) healthScenario {
	t.Helper()
	opts := execfixture.Options{Criteria: healthCriteria, MCP: true}
	seed := execfixture.Create(t, t.TempDir(), opts)
	write := func(repo, name, body string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(seed.Repos[0], "go.mod", "module example.com/m1-test-backend\n\ngo 1.22\n")
	write(seed.Repos[0], "server.go", "package backend\n\nimport \"net/http\"\n\n// NewMux serves the service endpoints.\nfunc NewMux() *http.ServeMux { return http.NewServeMux() }\n")
	write(seed.Repos[1], "status.mjs", "export function render() { return \"\"; }\n")
	for _, repo := range seed.Repos {
		execfixture.Git(t, repo, "add", "-A")
		execfixture.Git(t, repo, "-c", "user.name=Test", "-c", "user.email=test@localhost", "commit", "--quiet", "-m", "m1 baseline")
	}
	return healthScenario{f: execfixture.Open(t, seed, opts)}
}

func run(dir, name string, args ...string) (string, bool) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err == nil
}

// develop writes the change and runs both test suites in the Developer's own
// worktrees. A failing suite fails the turn, as a real developer would stop.
func (h healthScenario) develop(status string) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{FinalText: "Implemented /health and the frontend states."},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			err := execfixture.WriteFiles(spec, map[string]string{
				"0/server.go": backendServer(status), "0/server_test.go": backendTest(status),
				"1/status.mjs": frontendStatus, "1/status.test.mjs": frontendTest,
			})
			if err != nil {
				return err
			}
			if out, ok := run(spec.Workdir, "go", "test", "./..."); !ok {
				return fmt.Errorf("developer's go test failed:\n%s", out)
			}
			if out, ok := run(spec.AddDirs[0], "node", "--test"); !ok {
				return fmt.Errorf("developer's node --test failed:\n%s", out)
			}
			return h.f.Submit(ctx, spec, "Added GET /health and the frontend states; go test and node --test pass.")
		},
	}
}

// revise reads the Reviewer's findings over MCP, as the revision prompt tells
// it to, and corrects the status value only if the findings ask for that.
func (h healthScenario) revise(feedback *[]string) agentmock.Response {
	fixed := h.develop("ok")
	return agentmock.Response{
		Result: fixed.Result,
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			err := h.f.WithCollaborator(ctx, spec, func(c execfixture.Collaborator) error {
				bodies, err := c.Messages(ctx)
				*feedback = bodies
				return err
			})
			if err != nil {
				return err
			}
			if !strings.Contains(strings.Join(*feedback, "\n"), "lower case") {
				return fmt.Errorf("the Developer received no actionable finding: %q", *feedback)
			}
			return fixed.Do(ctx, spec)
		},
	}
}

var okContract = regexp.MustCompile(`"status":\s*"ok"`)

// review runs the suites in the reviewer's worktrees, reads the contract from
// the submitted source and returns a verdict that follows from both.
func (h healthScenario) review(kind agent.Kind) agentmock.Response {
	var contractOK bool
	return agentmock.Response{
		Observe: func(_ context.Context, spec agent.TurnSpec) ([]agent.Event, error) {
			_, goOK := run(spec.Workdir, "go", "test", "./...")
			_, nodeOK := run(spec.AddDirs[0], "node", "--test")
			source, err := os.ReadFile(filepath.Join(spec.Workdir, "server.go"))
			if err != nil {
				return nil, err
			}
			contractOK = okContract.Match(source) && goOK && nodeOK
			events := agentmock.CommandEvents(kind, 1, goTest, goOK)
			return append(events, agentmock.CommandEvents(kind, 2, nodeTest, nodeOK)...), nil
		},
		Result: agent.TurnResult{FinalText: "Reviewed the submitted snapshot."},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			return h.f.WithCollaborator(ctx, spec, func(c execfixture.Collaborator) error {
				if contractOK {
					return c.Review(ctx, core.VerdictApproved, "All criteria hold on the submitted snapshot.", execfixture.Passed("", "", "", goTest, nodeTest))
				}
				report := `[{"id":"AC-1","status":"FAILED","evidence":"server.go does not return {\"status\":\"ok\"}; the contract is lower case."},` +
					`{"id":"AC-2","status":"PASSED","evidence":"status.mjs renders the healthy state."},` +
					`{"id":"AC-3","status":"PASSED","evidence":"status.mjs renders the unavailable state."},` +
					`{"id":"AC-4","status":"PASSED","evidence":"Ran it in the review worktree.","command":"go test ./..."},` +
					`{"id":"AC-5","status":"PASSED","evidence":"Ran it in the review worktree.","command":"node --test"}]`
				return c.Review(ctx, core.VerdictChangesRequested, "Change the status value to lower case: the contract is {\"status\":\"ok\"}.", report)
			})
		},
	}
}

// E2E-06 Full lifecycle on the Health Service, including delivery to both
// repositories and the Director's acceptance (E2E-12).
func TestE2E06HealthServiceLifecycle(t *testing.T) {
	h := newHealth(t)
	f := h.f
	f.AssigneeAdapter().Queue(h.develop("ok"))
	f.ReviewerAdapter().Queue(h.review(agent.Codex))
	f.Start(t)
	view := f.Wait(t, issues.PhaseInReview)

	purposes := []string{}
	for _, r := range view.Runs {
		purposes = append(purposes, r.Purpose)
	}
	if !slices.Equal(purposes, []string{"implement", "review"}) || view.Reviews[0].Verdict != core.VerdictApproved {
		t.Fatalf("runs=%v reviews=%+v", purposes, view.Reviews)
	}
	if len(view.Verification) != 5 {
		t.Fatalf("verification = %+v", view.Verification)
	}
	for _, v := range view.Verification {
		if v.Status != "PASSED" {
			t.Fatalf("criterion %s is %s: %s", v.ID, v.Status, v.Evidence)
		}
	}
	observed := map[string]bool{}
	for _, c := range view.Commands {
		if c.Succeeded && c.Duty == core.DutyReviewer {
			observed[c.Command] = true
		}
	}
	if !observed[goTest] || !observed[nodeTest] {
		t.Fatalf("reviewer commands = %+v", view.Commands)
	}
	if len(view.Repositories) != 2 {
		t.Fatalf("repositories = %+v", view.Repositories)
	}
	for i, r := range view.Repositories {
		want := []string{"server.go", "status.mjs"}[i]
		if r.Delivery != workspace.DeliveryApplies || r.SnapshotCommit == "" || !strings.Contains(r.Patch, want) || r.PatchSHA256 == "" {
			t.Fatalf("delivery evidence for %s: %+v", r.Name, r)
		}
	}
	// The reviewer's worktrees were left unchanged and the checkouts untouched.
	for _, repo := range f.Repos {
		if status := execfixture.Git(t, repo, "status", "--porcelain"); strings.TrimSpace(status) != "" {
			t.Fatalf("checkout %s changed before acceptance:\n%s", repo, status)
		}
	}
	if f.IssueStatus(t) != working.InReview {
		t.Fatalf("board status = %s", f.IssueStatus(t))
	}

	// The Director accepts; the issue is Done and a second click changes nothing.
	f.Restart(t)
	accepted, err := f.Service.Accept(context.Background(), f.IssueID, "Reviewed the diff and both test runs.")
	if err != nil || accepted.Phase != issues.PhaseAccepted || f.IssueStatus(t) != working.Done {
		t.Fatalf("accept: %v %s", err, accepted.Phase)
	}

	// Deliver exactly what was reviewed: apply each patch to its checkout and
	// run the suites there, not in a worktree.
	for i, r := range accepted.Repositories {
		patch, err := os.ReadFile(r.PatchPath)
		if err != nil {
			t.Fatalf("patch %s: %v", r.Name, err)
		}
		repo := f.Repos[i]
		cmd := exec.Command("git", "apply", "--whitespace=nowarn", "-")
		cmd.Dir, cmd.Stdin = repo, strings.NewReader(string(patch))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("apply %s: %v\n%s", r.Name, err, out)
		}
	}
	if out, ok := run(f.Repos[0], "go", "test", "./..."); !ok {
		t.Fatalf("delivered backend fails its tests:\n%s", out)
	}
	if out, ok := run(f.Repos[1], "node", "--test"); !ok {
		t.Fatalf("delivered frontend fails its tests:\n%s", out)
	}
	if body, err := os.ReadFile(filepath.Join(f.Repos[0], "server.go")); err != nil || !okContract.Match(body) {
		t.Fatalf("delivered server.go: %v", err)
	}
}

// E2E-07 Independent review finds a defect that the Developer's own tests do
// not, the runtime sends the work back, the Developer revises without the
// Director, and only the corrected snapshot is approved.
func TestE2E07ReviewFindsDefectAndRevisionIsAutonomous(t *testing.T) {
	h := newHealth(t)
	f := h.f
	f.AssigneeAdapter().Queue(h.develop("OK")) // self-consistent defect: its own tests pass
	f.ReviewerAdapter().Queue(h.review(agent.Codex))
	var feedback []string
	f.AssigneeAdapter().Queue(h.revise(&feedback))
	f.ReviewerAdapter().Queue(h.review(agent.Codex))
	f.Start(t) // the only Director action until review is complete
	view := f.Wait(t, issues.PhaseInReview)

	purposes := []string{}
	for _, r := range view.Runs {
		purposes = append(purposes, r.Purpose)
	}
	if !slices.Equal(purposes, []string{"implement", "review", "revise", "review"}) {
		t.Fatalf("runs = %v", purposes)
	}
	if view.ReviewRounds != 2 || len(view.Reviews) != 2 ||
		view.Reviews[0].Verdict != core.VerdictChangesRequested || view.Reviews[1].Verdict != core.VerdictApproved {
		t.Fatalf("rounds=%d reviews=%+v", view.ReviewRounds, view.Reviews)
	}
	if !strings.Contains(view.Reviews[0].Summary, "lower case") {
		t.Fatalf("feedback not recorded: %+v", view.Reviews[0])
	}
	// The approved snapshot holds the corrected code, not the defective one.
	if patch := view.Repositories[0].Patch; !strings.Contains(patch, `"status": "ok"`) || strings.Contains(patch, `"OK"`) {
		t.Fatalf("approved snapshot still holds the defect:\n%s", patch)
	}
	// The revision resumed the Developer's own session and read the findings
	// from the Reviewer over MCP rather than from the Director.
	if view.Runs[2].NativeSessionID != view.Runs[0].NativeSessionID {
		t.Fatalf("revision did not resume the session: %+v", view.Runs)
	}
	if !strings.Contains(strings.Join(feedback, "\n"), "lower case") {
		t.Fatalf("Developer read %q", feedback)
	}
	// Nothing finished by itself: the issue waits in review for the Director.
	if f.IssueStatus(t) != working.InReview || view.Phase == issues.PhaseAccepted {
		t.Fatalf("board status = %s", f.IssueStatus(t))
	}
	// Review history survives a restart and is not overwritten.
	f.Restart(t)
	if again := f.View(t); len(again.Reviews) != 2 || again.Reviews[0].Verdict != core.VerdictChangesRequested {
		t.Fatalf("review history after restart: %+v", again.Reviews)
	}
}
