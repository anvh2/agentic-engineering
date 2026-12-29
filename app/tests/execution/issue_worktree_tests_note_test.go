package execution_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-018 residual: Jest and Vitest run in the canonical checkout also collect
// the issue worktree's tests under .worktrees/. The Execution Log says so,
// with the setting that keeps them out.
func TestTheLogNamesATestRunnerThatWouldCollectTheWorktree(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	if err := os.WriteFile(filepath.Join(f.Repos[0], "package.json"), []byte(`{"devDependencies":{"jest":"^29.7.0"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	execfixture.Git(t, f.Repos[0], "add", "package.json")
	execfixture.Git(t, f.Repos[0], "-c", "user.name=Dev", "-c", "user.email=dev@localhost", "commit", "-q", "-m", "jest")
	runToReview(t, f)
	var log []string
	for _, note := range f.Notes(t, f.IssueID) {
		log = append(log, note.Text)
	}
	text := strings.Join(log, "\n")
	if !strings.Contains(text, "runs Jest") || !strings.Contains(text, "<rootDir>/.worktrees/") {
		t.Fatalf("the Execution Log does not name Jest and its ignore setting:\n%s", text)
	}
	if strings.Contains(text, "runs Vitest") {
		t.Fatalf("Vitest is not used here:\n%s", text)
	}
}
