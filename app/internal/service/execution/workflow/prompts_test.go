package workflow

import (
	"strings"
	"testing"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

func TestEveryBootstrapStatesWhichRulesNoMessageLifts(t *testing.T) {
	for _, harness := range []string{team.HarnessCodex, team.HarnessClaude} {
		for _, duty := range []runtimemodel.Duty{runtimemodel.DutyAssignee, runtimemodel.DutyReviewer} {
			e := &execution{}
			p := &e.assignee
			if duty == runtimemodel.DutyReviewer {
				p = &e.reviewer
			}
			p.duty = duty
			p.profile = teamapi.Profile{Name: "A", Username: "a", Role: "Developer", Harness: harness}
			if !strings.Contains(instructions(e, p, runtimeapi.Knowledge{}, runtimeapi.ExecutionContextPreview{}), bindingNotice) {
				t.Errorf("%s %s bootstrap lacks the binding notice", harness, duty)
			}
		}
	}
}

// The Git rule separates the sandbox's refusal (binding) from the advice not to
// try (overridable by a probe request), so a Director can ask for the attempt
// without the agent treating it as a conflict.
func TestCodexGitRuleSeparatesTheBindingRefusalFromTheAdvice(t *testing.T) {
	for _, want := range []string{"cannot write Git metadata", "refused whatever the commit policy says", "You never need them", "only when the task or the Director asks you to probe them", "never work around it"} {
		if !strings.Contains(codexGitMetadataRule, want) {
			t.Errorf("rule lacks %q: %s", want, codexGitMetadataRule)
		}
	}
	if strings.Contains(codexGitMetadataRule, "do not try them") {
		t.Error("an absolute prohibition outranks a Director's probe request and made AEP-12 decline it")
	}
	if !strings.Contains(respondPrompt, "runtime rules") {
		t.Error("a response to the Director must stay inside the runtime rules")
	}
}

// A Codex assignee's workspace-write sandbox refuses to stage or commit in an
// isolated worktree (its Git index and object store lie outside the workspace;
// verified with `codex sandbox -P :workspace`), while ALLOW_COMMITS tells it
// commits are permitted. Only that agent is told, so no other turn pays for it.
func TestCodexAssigneeIsToldItsSandboxCannotWriteGitMetadata(t *testing.T) {
	profile := func(harness, name string) teamapi.Profile {
		return teamapi.Profile{Name: name, Username: strings.ToLower(name), Role: "Developer", Harness: harness}
	}
	for _, policy := range []workmodel.CommitPolicy{workmodel.AllowCommits, workmodel.NoCommits} {
		for _, c := range []struct {
			name     string
			assignee string
			duty     runtimemodel.Duty
			want     bool
		}{
			{"Codex assignee", team.HarnessCodex, runtimemodel.DutyAssignee, true},
			{"Claude assignee", team.HarnessClaude, runtimemodel.DutyAssignee, false},
			{"Codex reviewer", team.HarnessCodex, runtimemodel.DutyReviewer, false},
			{"Claude reviewer", team.HarnessClaude, runtimemodel.DutyReviewer, false},
		} {
			e := &execution{request: workflowapi.StartRequest{CommitPolicy: policy}}
			e.assignee.profile, e.reviewer.profile = profile(c.assignee, "Ann"), profile(team.HarnessClaude, "Rob")
			p := &e.assignee
			if c.duty == runtimemodel.DutyReviewer {
				e.reviewer.profile, e.assignee.profile = profile(c.assignee, "Rob"), profile(team.HarnessClaude, "Ann")
				p = &e.reviewer
			}
			p.duty = c.duty
			got := strings.Contains(instructions(e, p, runtimeapi.Knowledge{}, runtimeapi.ExecutionContextPreview{}), codexGitMetadataRule)
			if got != c.want {
				t.Errorf("%s under %s: rule present = %v, want %v", c.name, policy, got, c.want)
			}
		}
	}
}
