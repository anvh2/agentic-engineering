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
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/healthfix"
)

const (
	healthCriteria = healthfix.Criteria
	goTest         = healthfix.GoTest
	nodeTest       = healthfix.NodeTest
)

type healthScenario struct{ f *execfixture.Fixture }

func newHealth(t *testing.T) healthScenario {
	t.Helper()
	opts := execfixture.Options{Description: healthCriteria, MCP: true}
	seed := execfixture.Create(t, t.TempDir(), opts)
	write := func(repo, name, body string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(seed.Repos[0], "go.mod", healthfix.BaselineGoMod)
	write(seed.Repos[0], "server.go", healthfix.BaselineServer)
	write(seed.Repos[1], "status.mjs", healthfix.BaselineFrontend)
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

func (h healthScenario) develop(status string) agentmock.Response {
	return agentmock.Response{
		Result: agent.TurnResult{
			FinalText: "Added GET /health and the frontend states; go test and node --test pass.",
		},
		Do: func(ctx context.Context, spec agent.TurnSpec) error {
			err := execfixture.WriteFiles(spec, map[string]string{
				"0/server.go": healthfix.BackendServer(status), "0/server_test.go": healthfix.BackendTest(status),
				"1/status.mjs": healthfix.FrontendStatus, "1/status.test.mjs": healthfix.FrontendTest,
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
			return nil
		},
	}
}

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
					return c.Review(ctx, models.ReviewVerdictApproved, "All criteria hold on the submitted snapshot.", execfixture.Passed("", "", "", goTest, nodeTest))
				}
				report := `[{"id":"AC-1","status":"FAILED","evidence":"server.go does not return {\"status\":\"ok\"}; the contract is lower case."},` +
					`{"id":"AC-2","status":"PASSED","evidence":"status.mjs renders the healthy state."},` +
					`{"id":"AC-3","status":"PASSED","evidence":"status.mjs renders the unavailable state."},` +
					`{"id":"AC-4","status":"PASSED","evidence":"Ran it in the review worktree.","command":"go test ./..."},` +
					`{"id":"AC-5","status":"PASSED","evidence":"Ran it in the review worktree.","command":"node --test"}]`
				return c.Review(ctx, models.ReviewVerdictChangesRequested, "Change the status value to lower case: the contract is {\"status\":\"ok\"}.", report)
			})
		},
	}
}

func TestE2E06HealthServiceLifecycle(t *testing.T) {
	h := newHealth(t)
	f := h.f
	f.AssigneeAdapter().Queue(h.develop("ok"))
	f.ReviewerAdapter().Queue(h.review(agent.Codex))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	duties := []models.Duty{}
	for _, r := range view.Runs {
		duties = append(duties, r.Participant.Duty)
	}
	reviews := f.Reviews(t, f.IssueID)
	if !slices.Equal(duties, []models.Duty{models.DutyAssignee, models.DutyReviewer}) ||
		len(reviews) != 1 || reviews[0].Verdict != models.ReviewVerdictApproved {
		t.Fatalf("runs=%v reviews=%+v", duties, reviews)
	}
	observed := map[string]bool{}
	for _, c := range view.Commands {
		if c.Succeeded && c.Duty == models.DutyReviewer {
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
		if r.Delivery != workspace.DeliveryApplies || r.Checkout.SnapshotCommit == "" || !strings.Contains(r.Patch, want) || r.Checkout.PatchChecksum == "" {
			t.Fatalf("delivery evidence for %s: %+v", r.Name, r)
		}
	}
	for _, repo := range f.Repos {
		if status := execfixture.Git(t, repo, "status", "--porcelain"); strings.TrimSpace(status) != "" {
			t.Fatalf("checkout %s changed before acceptance:\n%s", repo, status)
		}
	}
	if f.IssueStatus(t) != models.IssueStatusInReview {
		t.Fatalf("board status = %s", f.IssueStatus(t))
	}

	f.Restart(t)
	accepted, err := f.Service.Accept(context.Background(), f.IssueID, "Reviewed the diff and both test runs.")
	if err != nil || accepted.Phase != models.ExecutionPhaseAccepted || f.IssueStatus(t) != models.IssueStatusDone {
		t.Fatalf("accept: %v %s", err, accepted.Phase)
	}

	for i, r := range accepted.Repositories {
		patch, err := os.ReadFile(r.Checkout.PatchPath)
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

func TestE2E07ReviewFindsDefectAndRevisionIsAutonomous(t *testing.T) {
	h := newHealth(t)
	f := h.f
	f.AssigneeAdapter().Queue(h.develop("OK"))
	f.ReviewerAdapter().Queue(h.review(agent.Codex))
	var feedback []string
	f.AssigneeAdapter().Queue(h.revise(&feedback))
	f.ReviewerAdapter().Queue(h.review(agent.Codex))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)

	duties := []models.Duty{}
	for _, r := range view.Runs {
		duties = append(duties, r.Participant.Duty)
	}
	if !slices.Equal(duties, []models.Duty{models.DutyAssignee, models.DutyReviewer, models.DutyAssignee, models.DutyReviewer}) {
		t.Fatalf("runs = %v", duties)
	}
	reviews := f.Reviews(t, f.IssueID)
	if view.Metadata.ReviewRounds != 2 || len(reviews) != 2 ||
		reviews[0].Verdict != models.ReviewVerdictChangesRequested || reviews[1].Verdict != models.ReviewVerdictApproved {
		t.Fatalf("rounds=%d reviews=%+v", view.Metadata.ReviewRounds, reviews)
	}
	if reviews[0].Metadata.Review == nil || !strings.Contains(reviews[0].Metadata.Review.Summary, "lower case") {
		t.Fatalf("feedback not recorded: %+v", reviews[0])
	}
	if patch := view.Repositories[0].Patch; !strings.Contains(patch, `"status": "ok"`) || strings.Contains(patch, `"OK"`) {
		t.Fatalf("approved snapshot still holds the defect:\n%s", patch)
	}
	if view.Runs[2].NativeSessionID != view.Runs[0].NativeSessionID {
		t.Fatalf("revision did not resume the session: %+v", view.Runs)
	}
	if !strings.Contains(strings.Join(feedback, "\n"), "lower case") {
		t.Fatalf("Developer read %q", feedback)
	}
	if f.IssueStatus(t) != models.IssueStatusInReview || view.Phase == models.ExecutionPhaseAccepted {
		t.Fatalf("board status = %s", f.IssueStatus(t))
	}
	f.Restart(t)
	if again := f.Reviews(t, f.IssueID); len(again) != 2 || again[0].Verdict != models.ReviewVerdictChangesRequested {
		t.Fatalf("review history after restart: %+v", again)
	}
}
