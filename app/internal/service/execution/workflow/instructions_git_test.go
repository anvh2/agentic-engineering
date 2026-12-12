package issues

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// A Codex assignee's workspace-write sandbox refuses to stage or commit in an
// isolated worktree (its Git index and object store lie outside the workspace;
// verified with `codex sandbox -P :workspace`), while ALLOW_COMMITS tells it
// commits are permitted. Only that agent is told, so no other turn pays for it.
func TestCodexAssigneeIsToldItsSandboxCannotWriteGitMetadata(t *testing.T) {
	profile := func(harness, name string) team.Profile {
		return team.Profile{Name: name, Username: strings.ToLower(name), Role: "Developer", Harness: harness}
	}
	for _, policy := range []working.CommitPolicy{working.AllowCommits, working.NoCommits} {
		for _, c := range []struct {
			name     string
			assignee string
			duty     coordination.Duty
			want     bool
		}{
			{"Codex assignee", team.HarnessCodex, coordination.DutyAssignee, true},
			{"Claude assignee", team.HarnessClaude, coordination.DutyAssignee, false},
			{"Codex reviewer", team.HarnessCodex, coordination.DutyReviewer, false},
			{"Claude reviewer", team.HarnessClaude, coordination.DutyReviewer, false},
		} {
			e := &execution{request: StartRequest{CommitPolicy: policy}}
			e.assignee.profile, e.reviewer.profile = profile(c.assignee, "Ann"), profile(team.HarnessClaude, "Rob")
			p := &e.assignee
			if c.duty == coordination.DutyReviewer {
				e.reviewer.profile, e.assignee.profile = profile(c.assignee, "Rob"), profile(team.HarnessClaude, "Ann")
				p = &e.reviewer
			}
			p.duty = c.duty
			got := strings.Contains(instructions(e, p, runtime.Knowledge{}, runtime.ExecutionContextPreview{}), codexGitMetadataRule)
			if got != c.want {
				t.Errorf("%s under %s: rule present = %v, want %v", c.name, policy, got, c.want)
			}
		}
	}
}
