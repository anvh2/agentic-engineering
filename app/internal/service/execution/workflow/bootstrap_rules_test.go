package workflow

import (
	"strings"
	"testing"

	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"

	runtimemodel "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"

	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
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
			p.profile = team.Profile{Name: "A", Username: "a", Role: "Developer", Harness: harness}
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
