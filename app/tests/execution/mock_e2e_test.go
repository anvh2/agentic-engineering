package execution_test

import (
	"context"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

func TestAgentMockFullHappyPathAndContextBuilder(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{Description: testCriteria})
	if err := f.DB.SaveKnowledge(ctx, models.KnowledgeStatusPublished, map[string]string{
		"Approved Principle": "GLOBAL_APPROVED_DOC: Evidence over assumptions.",
	}); err != nil {
		t.Fatal(err)
	}
	if err := f.DB.SaveKnowledge(ctx, models.KnowledgeStatusDraft, map[string]string{
		"Unpublished Draft": "SECRET_UNPUBLISHED_DRAFT: Must never be injected.",
	}); err != nil {
		t.Fatal(err)
	}

	developer, err := f.DB.Role(ctx, f.Assignee.RoleID)
	if err != nil {
		t.Fatal(err)
	}
	developer.Instructions = "ROLE_DEV_RULE: Write clean Go code and run tests."
	developer, err = f.Agents.SaveRole(ctx, developer)
	if err != nil {
		t.Fatal(err)
	}
	reviewer, err := f.DB.Role(ctx, f.Reviewer.RoleID)
	if err != nil {
		t.Fatal(err)
	}
	reviewer.Instructions = "ROLE_REV_RULE: Verify acceptance criteria independently."
	if _, err := f.Agents.SaveRole(ctx, reviewer); err != nil {
		t.Fatal(err)
	}

	project, err := f.DB.Project(ctx, f.Project)
	if err != nil {
		t.Fatal(err)
	}
	project.Metadata.Profile.Instructions = "PROJECT_PROFILE_INSTR: Keep changes minimal."
	project, err = f.Projects.Save(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	member, err := f.DB.AgentWithRole(ctx, f.Assignee.ID)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := runtime.NewContextBuilder(f.DB, knowledge.BuildKnowledgeContext).Build(ctx, exemodels.ContextSource{Agent: member, Project: &project})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"ROLE_DEV_RULE", "GLOBAL_APPROVED_DOC", "PROJECT_PROFILE_INSTR"} {
		if !strings.Contains(preview.EffectiveInstructions, want) {
			t.Errorf("preview missing %s: %s", want, preview.EffectiveInstructions)
		}
	}
	if strings.Contains(preview.EffectiveInstructions, "SECRET_UNPUBLISHED_DRAFT") {
		t.Fatal("preview injected unpublished DRAFT")
	}

	implement := f.Implement(change)
	do := implement.Do
	implement.Do = func(ctx context.Context, spec agent.TurnSpec) error {
		mutated := developer
		mutated.Instructions = "MUTATED_MID_RUN_ROLE"
		if _, err := f.Agents.SaveRole(ctx, mutated); err != nil {
			return err
		}
		return do(ctx, spec)
	}
	f.AssigneeAdapter().Queue(implement)
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(execfixture.KindOf(f.Harnesses.ReviewerHarness))))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	if len(view.Runs) != 2 {
		t.Fatalf("runs = %+v", view.Runs)
	}
	for name, instructions := range map[string]string{
		"assignee": f.AssigneeAdapter().Specs()[0].Instructions,
		"reviewer": f.ReviewerAdapter().Specs()[0].Instructions,
	} {
		for _, want := range []string{"GLOBAL_APPROVED_DOC", "PROJECT_PROFILE_INSTR"} {
			if !strings.Contains(instructions, want) {
				t.Errorf("%s instructions missing %s", name, want)
			}
		}
		if strings.Contains(instructions, "SECRET_UNPUBLISHED_DRAFT") {
			t.Errorf("%s instructions injected unpublished DRAFT", name)
		}
	}
	if !strings.Contains(f.AssigneeAdapter().Specs()[0].Instructions, "ROLE_DEV_RULE") ||
		strings.Contains(f.AssigneeAdapter().Specs()[0].Instructions, "MUTATED_MID_RUN_ROLE") {
		t.Fatal("the assignee did not keep its frozen role context")
	}
	if !strings.Contains(f.ReviewerAdapter().Specs()[0].Instructions, "ROLE_REV_RULE") {
		t.Fatal("reviewer instructions missing its role")
	}
	accepted, err := f.Service.Accept(ctx, f.IssueID, "Looks great")
	if err != nil || accepted.Phase != models.ExecutionPhaseAccepted || f.IssueStatus(t) != models.IssueStatusDone {
		t.Fatalf("accept = %s, %v, issue %s", accepted.Phase, err, f.IssueStatus(t))
	}
}
