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

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/cmd"
	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
	"github.com/go-logr/logr"
)

func TestNativeM1CodexImplementationClaudeReview(t *testing.T) {
	runNativeM1(t, models.HarnessCodex, models.HarnessClaude)
}

func TestNativeM1ClaudeImplementationCodexReview(t *testing.T) {
	runNativeM1(t, models.HarnessClaude, models.HarnessCodex)
}

func runNativeM1(t *testing.T, assigneeHarness, reviewerHarness models.Harness) {
	t.Helper()
	modelOf := map[models.Harness]string{
		models.HarnessClaude: os.Getenv("AE_M1_CLAUDE_MODEL"),
		models.HarnessCodex:  os.Getenv("AE_M1_CODEX_MODEL"),
	}
	for harness, model := range modelOf {
		if model == "" {
			modelOf[harness] = "Default"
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

	db, err := sqlite.OpenStore(ctx, filepath.Join(dir, "collaboration.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	member := func(name, username, role string, harness models.Harness) int64 {
		t.Helper()
		roleID, err := db.SaveRole(ctx, models.Role{Name: role, Instructions: "Act as " + role + ".", Status: models.RoleStatusActive})
		if err != nil {
			t.Fatal(err)
		}
		id, err := db.SaveAgent(ctx, models.Agent{
			Name:     name,
			Username: username,
			RoleID:   roleID,
			Status:   models.AgentStatusActive,
			Harness:  harness,
			Model:    modelOf[harness],
			Metadata: models.AgentMetadata{KnowledgeRoot: knowledge, Languages: []string{"shell"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	assignee := member("Implementation", "implementation", "Developer", assigneeHarness)
	reviewer := member("Review", "review", "Reviewer", reviewerHarness)
	projectID, err := db.SaveProject(ctx, projectapi.Project{
		Project:      models.Project{Name: "Acceptance fixture", Key: "LIVE", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "fixture", LocalPath: fixture}},
	})
	if err != nil {
		t.Fatal(err)
	}
	issueID, err := db.CreateIssue(ctx, models.Issue{
		ProjectID:       projectID,
		Title:           "Adjust greeting",
		Description:     "Edit greet.sh to print hello-m1 instead of hello. Run sh test.sh and report the result. Leave the commit and other files unchanged. Afterwards greet.sh prints exactly hello-m1.",
		AssigneeID:      &assignee,
		ReviewerID:      &reviewer,
		Priority:        models.IssuePriorityNoPriority,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyCurrent,
		CommitPolicy:    models.CommitPolicyNoCommits,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	service, _, _, stop, err := cmd.StartAcceptanceRuntime(ctx, cfg, logr.Discard())
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if _, err := service.Start(ctx, executionapi.StartRequest{IssueID: issueID}); err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
			view, err := service.Get(ctx, issueID)
			if err != nil {
				t.Fatal(err)
			}
			if view.Active {
				continue
			}
			t.Logf("phase=%s error=%q runs=%d commands=%d", view.Phase, view.Metadata.Error, len(view.Runs), len(view.Commands))
			for _, run := range view.Runs {
				t.Logf("harness=%s duty=%s status=%s usage_rows=%d log_checksum=%s", run.Participant.Harness, run.Participant.Duty, run.Status, len(run.Usage), run.Metadata.LogChecksum)
			}
			if view.Phase != models.ExecutionPhaseInReview || len(view.Runs) != 2 {
				t.Fatalf("native acceptance did not reach Director review: %s", view.Metadata.Error)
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
