package execution_test

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/agentmock"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// Every role finds project context in both duties of an execution and on both
// harnesses: access follows the turn, not the role. The credential of a turn
// is in nothing that Antra stored. AgentMock proves Antra's side only.
func TestEveryRoleFindsContextInAnExecution(t *testing.T) {
	for _, harness := range []models.Harness{models.HarnessClaude, models.HarnessCodex} {
		for _, role := range []string{"Lead", "Architect", "Developer", "Reviewer"} {
			t.Run(string(harness)+"/"+role, func(t *testing.T) {
				f := execfixture.New(t, execfixture.Options{MCP: true, AssigneeHarness: harness, ReviewerHarness: harness})
				limits := approvedDocument(t, f, f.Project, "Limits", limitsText, true)
				listContext(t, f, documentEntry(limits, "The limits", true))
				roleID := map[string]int64{"Developer": f.Assignee.RoleID, "Reviewer": f.Reviewer.RoleID}[role]
				if roleID == 0 {
					var err error
					if roleID, err = f.DB.SaveRole(t.Context(), models.Role{Name: role, Instructions: "Act as " + role + ".", Status: models.RoleStatusActive}); err != nil {
						t.Fatal(err)
					}
				}
				for _, member := range []models.Agent{f.Assignee, f.Reviewer} {
					member.RoleID = roleID
					if _, err := f.DB.SaveAgent(t.Context(), member); err != nil {
						t.Fatal(err)
					}
				}

				searching := func(session string, response agentmock.Response) agentmock.Response {
					work := response.Do
					response.Do = func(ctx context.Context, spec agent.TurnSpec) error {
						found, err := contextTool(ctx, spec, "search_context", map[string]any{"query": "results default"})
						if err != nil || !strings.Contains(found, limits+"@r1") {
							t.Errorf("%s found %s, %v", session, found, err)
						}
						return work(ctx, spec)
					}
					response = reading(response, limits)
					if harness == models.HarnessCodex {
						response = inSession(session, response)
					}
					return response
				}
				f.AssigneeAdapter().Queue(searching("assignee", f.Implement(change)))
				f.ReviewerAdapter().Queue(searching("reviewer", f.Review(models.ReviewVerdictApproved, verification(), nil)))
				f.Start(t)
				view := f.Wait(t, models.ExecutionPhaseInReview)

				turns, err := f.DB.Turns(t.Context(), view.ID, 10)
				if err != nil || len(turns) != 2 {
					t.Fatalf("turns = %d, %v", len(turns), err)
				}
				for _, turn := range turns {
					if taken := turn.Metadata.Context; taken == nil || len(taken.Calls) != 2 {
						t.Errorf("record of turn %d = %+v", turn.ID, taken)
					}
				}
				specs := f.AssigneeAdapter().Specs()
				if f.AssigneeAdapter() != f.ReviewerAdapter() {
					specs = append(specs, f.ReviewerAdapter().Specs()...)
				}
				if len(specs) != 2 {
					t.Fatalf("specs = %d", len(specs))
				}
				for _, spec := range specs {
					if !strings.Contains(spec.Instructions, "with the role "+role) || !strings.Contains(spec.Instructions, "antra guide context-discovery") {
						t.Errorf("instructions = %.600s", spec.Instructions)
					}
					if spec.CLIDirectory == "" || len(spec.Worktrees) != 2 {
						t.Errorf("CLI %q, worktrees %v", spec.CLIDirectory, spec.Worktrees)
					}
					requireNotStored(t, f.Dir, spec.Token)
				}
			})
		}
	}
}

// requireNotStored reads every file under dir for a secret.
func requireNotStored(t *testing.T, dir, secret string) {
	t.Helper()
	if secret == "" {
		t.Fatal("no credential to look for")
	}
	files := 0
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		files++
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(secret)) {
			t.Errorf("%s holds the credential of a turn", filepath.Base(path))
		}
		return nil
	})
	if err != nil || files == 0 {
		t.Fatalf("%d files read, %v", files, err)
	}
}
