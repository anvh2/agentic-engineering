package execution_test

import (
	"strings"
	"testing"

	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// What the runtime knows to be missing in a worktree is told to both agents, so
// neither spends requests on finding out. Nothing is added when nothing is
// missing, which includes a package that declares no dependencies.
func TestAgentsAreToldWhatTheirWorktreesLack(t *testing.T) {
	f := execfixture.New(t, execfixture.Options{})
	web := f.AddProject(t, "WEB", nil, map[string]string{"package.json": `{"dependencies":{"left-pad":"1.3.0"}}` + "\n"})
	plain := f.AddProject(t, "TXT", nil, map[string]string{"note.txt": "one\n", "package.json": "{}\n"})

	run := func(issueID string, files map[string]string) map[string]string {
		queueSuccess(f, files)
		f.StartIssue(t, issueID, false)
		f.WaitIssue(t, issueID, workflowapi.PhaseInReview)
		return map[string]string{"assignee": f.AssigneeAdapter().LastSpec().Prompt, "reviewer": f.ReviewerAdapter().LastSpec().Prompt}
	}
	for role, prompt := range run(web.IssueID, map[string]string{"0/index.js": "1\n"}) {
		if !strings.Contains(prompt, "package.json has no installed node_modules") {
			t.Errorf("the %s was not told about the missing dependencies: %s", role, prompt)
		}
	}
	for role, prompt := range run(plain.IssueID, map[string]string{"0/note.txt": "two\n"}) {
		if strings.Contains(prompt, "The runtime checked your environment") {
			t.Errorf("the %s got an environment note with nothing missing: %s", role, prompt)
		}
	}
}
