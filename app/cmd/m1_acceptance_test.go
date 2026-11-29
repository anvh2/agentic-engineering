//go:build nativeacceptance

package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr"
	"github.com/google/uuid"

	"github.com/anvh2/agentic-engineering/app/config"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// This deliberate live scenario can launch at most one native turn per provider.
func TestNativeM1CodexImplementationClaudeReview(t *testing.T) {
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
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = fixture
		out, err := cmd.CombinedOutput()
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
	runtime, err := startIssues(ctx, cfg, log, &nativeTeam{}, func(string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.close(ctx, cfg.ShutdownTimeout, log)
	assignee := team.Profile{
		ID:            uuid.NewString(),
		Name:          "Implementation",
		Username:      "implementation",
		Role:          "Developer",
		Harness:       team.HarnessCodex,
		Model:         os.Getenv("AE_M1_CODEX_MODEL"),
		KnowledgeRoot: knowledge,
		Languages:     []string{"shell"},
	}
	reviewer := team.Profile{
		ID:            uuid.NewString(),
		Name:          "Review",
		Username:      "review",
		Role:          "Reviewer",
		Harness:       team.HarnessClaude,
		KnowledgeRoot: knowledge,
		Languages:     []string{"shell"},
	}
	if err := runtime.agents.Save(ctx, []team.Profile{assignee, reviewer}); err != nil {
		t.Fatal(err)
	}
	issue := working.Issue{
		ID:              uuid.NewString(),
		IssueKey:        "LIVE",
		Project:         "fixture",
		Title:           "Adjust greeting",
		Description:     "Edit greet.sh to print hello-m1 instead of hello. Run sh test.sh and report the result. Leave the commit and other files unchanged.",
		Criteria:        "greet.sh prints exactly hello-m1.",
		Assignee:        assignee.ID,
		Reviewer:        reviewer.ID,
		Priority:        working.NoPriority,
		Status:          working.Todo,
		WorkspacePolicy: working.Current,
		CommitPolicy:    working.NoCommits,
	}
	if _, err := runtime.service.SaveIssue(ctx, issue); err != nil {
		t.Fatal(err)
	}
	project := working.Project{
		ID:           "fixture",
		Name:         "Acceptance fixture",
		Repositories: []working.Repository{{ID: "fixture-repository", Name: "fixture", Path: fixture}},
	}
	if _, err := runtime.service.Projects(ctx, []working.Project{project}, false); err != nil {
		t.Fatal(err)
	}
	req := issues.StartRequest{IssueID: issue.ID}
	if _, err := runtime.service.Start(ctx, req); err != nil {
		t.Fatal(err)
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-ticker.C:
			view, err := runtime.service.Get(ctx, issue.ID)
			if err != nil {
				t.Fatal(err)
			}
			if view.Active {
				continue
			}
			t.Logf("phase=%s runs=%d reviews=%d commands=%d messages=%d criteria=%v", view.Phase, len(view.Runs), len(view.Reviews), len(view.Commands), len(view.Messages), view.Verification)
			for _, run := range view.Runs {
				t.Logf("harness=%s purpose=%s state=%s usage_rows=%d evidence_sha256=%s", run.Harness, run.Purpose, run.State, len(run.Usage), run.EvidenceSHA256)
			}
			if view.Phase != issues.PhaseInReview || len(view.Runs) != 2 {
				t.Fatalf("native acceptance did not reach Director review: %s", view.Error)
			}
			if git("rev-parse", "HEAD") != base || !strings.Contains(git("diff", "--", "greet.sh"), "+printf '%s\\n' hello-m1") {
				t.Fatal("expected delivered code in the selected current checkout with unchanged HEAD")
			}
			cmd := exec.CommandContext(ctx, "/bin/sh", "test.sh")
			cmd.Dir = fixture
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			return
		}
	}
}
