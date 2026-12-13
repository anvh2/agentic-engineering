//go:build nativeacceptance

package execution_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/cmd"
	"github.com/anvh2/agentic-engineering/app/config"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/go-logr/logr"
	"github.com/google/uuid"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"

	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// These deliberate live scenarios launch at most one native turn per provider
// and use paid inference. Each needs its own new AE_M1_EVIDENCE directory.
func TestNativeM1CodexImplementationClaudeReview(t *testing.T) {
	runNativeM1(t, teammodel.HarnessCodex, teammodel.HarnessClaude)
}

func TestNativeM1ClaudeImplementationCodexReview(t *testing.T) {
	runNativeM1(t, teammodel.HarnessClaude, teammodel.HarnessCodex)
}

func runNativeM1(t *testing.T, assigneeHarness, reviewerHarness string) {
	t.Helper()
	models := map[string]string{
		teammodel.HarnessClaude: os.Getenv("AE_M1_CLAUDE_MODEL"),
		teammodel.HarnessCodex:  os.Getenv("AE_M1_CODEX_MODEL"),
	}
	for harness, model := range models {
		if model == "" {
			models[harness] = "Default"
		}
	}
	dir := os.Getenv("AE_M1_EVIDENCE")
	knowledge := os.Getenv("AE_M1_KNOWLEDGE")
	if !filepath.IsAbs(dir) || !filepath.IsAbs(knowledge) || os.Getenv("AE_M1_LIVE") != "1" {
		t.Skip("requires explicit live authorization and isolated absolute paths")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	defer cancel()
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatalf("acceptance evidence directory must be new: %v", err)
	}
	fixture := filepath.Join(dir, "fixture")
	if err := os.Mkdir(fixture, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(value), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(".gitignore", ".worktrees/\n")
	write("greet.sh", "printf '%s\\n' hello\n")
	write("test.sh", "test \"$(sh greet.sh)\" = hello-m1\n")
	git := func(args ...string) string {
		t.Helper()
		command := exec.CommandContext(ctx, "git", args...)
		command.Dir = fixture
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v", args[0], err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	git("add", ".")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@localhost", "commit", "--quiet", "-m", "fixture")
	base := git("rev-parse", "HEAD")

	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir, cfg.NativeTurnLimit = dir, 1
	log := logr.Discard()
	service, board, agents, stop, err := cmd.StartAcceptanceRuntime(ctx, cfg, log)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	assignee := teamapi.Profile{
		ID:            uuid.NewString(),
		Name:          "Implementation",
		Username:      "implementation",
		Role:          "Developer",
		Harness:       assigneeHarness,
		Model:         models[assigneeHarness],
		KnowledgeRoot: knowledge,
		Languages:     []string{"shell"},
	}
	reviewer := teamapi.Profile{
		ID:            uuid.NewString(),
		Name:          "Review",
		Username:      "review",
		Role:          "Reviewer",
		Harness:       reviewerHarness,
		Model:         models[reviewerHarness],
		KnowledgeRoot: knowledge,
		Languages:     []string{"shell"},
	}
	if err := agents.Save(ctx, []teamapi.Profile{assignee, reviewer}); err != nil {
		t.Fatal(err)
	}
	project := projectapi.Project{
		ID:           "fixture",
		Name:         "Acceptance fixture",
		Repositories: []projectapi.Repository{{ID: "fixture-repository", Name: "fixture", Path: fixture}},
	}
	if _, err := board.Projects.Save(ctx, []projectapi.Project{project}); err != nil {
		t.Fatal(err)
	}
	issue := workapi.Issue{
		ID:              uuid.NewString(),
		IssueKey:        "LIVE",
		Project:         "fixture",
		Title:           "Adjust greeting",
		Description:     "Edit greet.sh to print hello-m1 instead of hello. Run sh test.sh and report the result. Leave the commit and other files unchanged. Afterwards greet.sh prints exactly hello-m1.",
		Assignee:        assignee.ID,
		Reviewer:        reviewer.ID,
		Priority:        workmodel.NoPriority,
		Status:          workmodel.Todo,
		WorkspacePolicy: workmodel.Current,
		CommitPolicy:    workmodel.NoCommits,
	}
	if _, err := board.Issues.Save(ctx, issue); err != nil {
		t.Fatal(err)
	}
	req := workflowapi.StartRequest{IssueID: issue.ID}
	if _, err := service.Start(ctx, req); err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
			view, err := service.Get(ctx, issue.ID)
			if err != nil {
				t.Fatal(err)
			}
			if view.Active {
				continue
			}
			t.Logf("phase=%s error=%q runs=%d reviews=%d commands=%d messages=%d", view.Phase, view.Error, len(view.Runs), len(view.Reviews), len(view.Commands), len(view.Messages))
			for _, activity := range view.Activity {
				if activity.Kind == "preflight" {
					t.Log(activity.Text)
				}
			}
			for _, run := range view.Runs {
				t.Logf("harness=%s purpose=%s state=%s usage_rows=%d evidence_sha256=%s", run.Harness, run.Purpose, run.State, len(run.Usage), run.EvidenceSHA256)
			}
			if view.Phase != workflowapi.PhaseInReview || len(view.Runs) != 2 {
				t.Fatalf("native acceptance did not reach Director review: %s", view.Error)
			}
			if git("rev-parse", "HEAD") != base || !strings.Contains(git("diff", "--", "greet.sh"), "+printf '%s\\n' hello-m1") {
				t.Fatal("expected delivered code in the selected current checkout with unchanged HEAD")
			}
			check := exec.CommandContext(ctx, "/bin/sh", "test.sh")
			check.Dir = fixture
			if err := check.Run(); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}
