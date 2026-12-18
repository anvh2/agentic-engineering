//go:build qarepro

package qa_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// QA-007: an isolated issue starts from the last commit of the canonical
// checkout and silently leaves out the Owner's uncommitted changes there.
// The agent then works on code that differs from what the Owner sees, and
// nothing in the Execution Log says so.
func TestQA007UncommittedCanonicalChangesAreReported(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	if err := os.WriteFile(filepath.Join(f.Repos[0], "hello.txt"), []byte("owner edit, not committed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.AssigneeAdapter().Queue(f.Implement(map[string]string{"0/other.txt": "x\n"}))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, execfixture.Passed(""), nil))
	f.Start(t)
	f.Wait(t, models.ExecutionPhaseInReview)
	var log []string
	for _, note := range f.Notes(t, f.IssueID) {
		log = append(log, note.Kind+": "+note.Text)
	}
	text := strings.ToLower(strings.Join(log, "\n"))
	if !strings.Contains(text, "uncommitted") && !strings.Contains(text, "not committed") {
		t.Fatalf("the Execution Log does not mention that the canonical checkout had uncommitted changes the worktree leaves out:\n%s", strings.Join(log, "\n"))
	}
}
