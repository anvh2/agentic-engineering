package issues

import (
	"strings"
	"testing"

	coordination "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/model"
	team "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
)

func TestOverridesIsADeterministicHierarchy(t *testing.T) {
	levels := []Authority{AuthorityRuntimeSafety, AuthorityRuntimeGit, AuthorityProject, AuthorityRole, AuthorityTask, AuthorityDirector}
	for _, source := range levels {
		for _, target := range levels {
			got := Overrides(source, target)
			switch {
			case target.Binding():
				if got {
					t.Errorf("%d must never override the binding level %d", source, target)
				}
			case source == AuthorityDirector && target != AuthorityDirector, source == AuthorityTask && (target == AuthorityProject || target == AuthorityRole):
				if !got {
					t.Errorf("%d must override the guidance level %d", source, target)
				}
			default:
				if got {
					t.Errorf("%d must not override %d", source, target)
				}
			}
		}
	}
	// The AEP-12 case, stated directly.
	if Overrides(AuthorityTask, AuthorityRuntimeGit) || Overrides(AuthorityDirector, AuthorityRuntimeSafety) {
		t.Fatal("neither a task nor a Director message may lift a runtime rule")
	}
}

func TestEveryBootstrapStatesWhichRulesNoMessageLifts(t *testing.T) {
	for _, harness := range []string{team.HarnessCodex, team.HarnessClaude} {
		for _, duty := range []coordination.Duty{coordination.DutyAssignee, coordination.DutyReviewer} {
			e := &execution{}
			p := &e.assignee
			if duty == coordination.DutyReviewer {
				p = &e.reviewer
			}
			p.duty = duty
			p.profile = team.Profile{Name: "A", Username: "a", Role: "Developer", Harness: harness}
			if !strings.Contains(instructions(e, p, Knowledge{}, ExecutionContextPreview{}), bindingNotice) {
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
