package qa_test

import (
	"context"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Regression for QA-001 (R3.1, fixed in e25aa15): a repository outside the
// issue's scope must not fail its preflight. Before R3.1 every linked repository got a worktree and a hard
// preflight; the issue here is scoped to the Go repository only.
func TestQA001UnrelatedRepositoryDoesNotBlockTheIssue(t *testing.T) {
	tools := toolDir(t, map[string]string{"go": `echo "go version go1.26.0 linux/amd64"`})
	t.Setenv("PATH", isolatedPATH(tools))
	loginShell(t)
	f := execfixture.New(t, execfixture.Options{})
	p := f.AddProject(t, "SCOPE", nil,
		map[string]string{"go.mod": "module example.com/api\n\ngo 1.22\n", "main.go": "package main\n"},
		// A Rust service linked to the same project. The issue never touches
		// it and cargo is not installed on this machine.
		map[string]string{"Cargo.toml": "[package]\nname = \"ledger\"\n", "src/main.rs": "fn main() {}\n"},
	)
	// The Owner scopes the issue to the Go repository (R3.1).
	ctx := context.Background()
	project, err := f.DB.Project(ctx, p.Project)
	if err != nil {
		t.Fatal(err)
	}
	var goRepo int64
	for _, r := range project.Repositories {
		if r.LocalPath == p.Repos[0] {
			goRepo = r.ID
		}
	}
	if goRepo == 0 {
		t.Fatalf("no linked repository at %s", p.Repos[0])
	}
	issue, err := f.DB.Issue(ctx, p.IssueID)
	if err != nil {
		t.Fatal(err)
	}
	issue.Scope = models.IssueScope{RepositoryIDs: []int64{goRepo}}
	if _, err := f.Work.Save(ctx, issue.Issue); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/main.go": "package main\n\nfunc main() {}\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed("go build ./..."), nil))
	f.StartIssue(t, p.IssueID, false)
	view := f.WaitIssueIdle(t, p.IssueID)
	if view.Phase != models.ExecutionPhaseInReview {
		t.Fatalf("phase = %s (%s); a Go change in SCOPE-a must not fail because SCOPE-b (Rust) has no cargo on the PATH", view.Phase, view.Metadata.Error)
	}
}
