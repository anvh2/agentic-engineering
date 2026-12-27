package execution_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

const reviewDocument = "knowledge/standards/review/STANDARD.md"
const implementDocument = "knowledge/standards/implement/STANDARD.md"
const revisionDocument = "knowledge/standards/revision/STANDARD.md"

func knowledgeSessionOptions() execfixture.Options {
	return execfixture.Options{
		Description:     testCriteria,
		AssigneeHarness: "CLAUDE",
		ReviewerHarness: "CLAUDE",
		Knowledge: []execfixture.KnowledgeDoc{
			{
				ID:   "dna",
				Path: "knowledge/ENGINEERING.md",
				Kind: "engineering",
				Load: "bootstrap",
				Body: "# DNA\n",
			},
			{
				ID:           "review-rules",
				Path:         reviewDocument,
				Kind:         "standards",
				Load:         "on-demand",
				Roles:        []string{"reviewer"},
				Capabilities: []string{"quality"},
				Body:         "# Review rules\n",
			},
			{
				ID:           "implement-rules",
				Path:         implementDocument,
				Kind:         "standards",
				Load:         "on-demand",
				Roles:        []string{"developer"},
				Capabilities: []string{"greeting"},
				Body:         "# Implement rules\n",
			},
			{
				ID:           "revision-rules",
				Path:         revisionDocument,
				Kind:         "standards",
				Load:         "on-demand",
				Roles:        []string{"developer"},
				Capabilities: []string{"quality"},
				Body:         "# Revision rules\n",
			},
		},
	}
}

func knowledgePath(t *testing.T, spec agent.TurnSpec, document string) (string, string) {
	t.Helper()
	if len(spec.AddDirs) == 0 {
		t.Fatal("reviewer has no on-demand knowledge directory")
	}
	dir := spec.AddDirs[len(spec.AddDirs)-1]
	path := filepath.Join(dir, document)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("indexed knowledge path is unavailable: %s: %v", path, err)
	}
	return dir, path
}

func specsWithAccess(specs []agent.TurnSpec, access agent.Access) []agent.TurnSpec {
	var selected []agent.TurnSpec
	for _, spec := range specs {
		if spec.Access == access {
			selected = append(selected, spec)
		}
	}
	return selected
}

func TestKnowledgePathsAndAccessStayStableAcrossTurnsAndRecovery(t *testing.T) {
	f := execfixture.New(t, knowledgeSessionOptions())
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictChangesRequested, `[{"id":"AC-1","status":"FAILED","evidence":"lib.txt unchanged"}]`, nil))
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	f.Start(t)
	view := f.Wait(t, models.ExecutionPhaseInReview)
	specs := specsWithAccess(f.ReviewerAdapter().Specs(), agent.AccessReview)
	if len(specs) != 2 {
		t.Fatalf("reviewer turns = %d", len(specs))
	}
	dir, path := knowledgePath(t, specs[0], reviewDocument)
	if !strings.Contains(specs[0].Instructions, path) || !strings.Contains(specs[1].SessionInstructions, path) {
		t.Fatalf("stored bootstrap did not name the live knowledge path %s", path)
	}
	if !reflect.DeepEqual(specs[0].AddDirs, specs[1].AddDirs) || specs[0].SessionID != specs[1].SessionID || specs[1].NativeSessionID == "" {
		t.Fatalf("reviewer access or native session changed: %v / %v", specs[0].AddDirs, specs[1].AddDirs)
	}
	// The map of antra repo covers the worktrees, not the knowledge directory.
	for _, spec := range append(specs, f.AssigneeAdapter().Specs()...) {
		if len(spec.Worktrees) != len(view.Repositories) || slices.Contains(spec.Worktrees, dir) || spec.CLIDirectory == "" {
			t.Fatalf("worktrees = %v, CLI directory %q", spec.Worktrees, spec.CLIDirectory)
		}
	}
	reviewerRuns := 0
	for _, run := range view.Runs {
		if run.Participant.Duty == models.DutyReviewer {
			reviewerRuns++
		}
	}
	if reviewerRuns != 2 {
		t.Fatalf("reviewer runs = %d", reviewerRuns)
	}
	f.Restart(t)
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("recovery removed a resumable knowledge directory: %v", err)
	}
	if _, err := f.Service.Accept(context.Background(), f.IssueID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("accepted session retained its knowledge directory: %v", err)
	}
}

func TestKnowledgeDirectorySurvivesRetryAndIsReplacedByFreshStart(t *testing.T) {
	f := execfixture.New(t, knowledgeSessionOptions())
	exhaustRetries(t, f)
	old := f.View(t)
	oldSpecs := specsWithAccess(f.AssigneeAdapter().Specs(), agent.AccessImplement)
	if len(oldSpecs) == 0 {
		t.Fatal("no assignee knowledge session")
	}
	oldDir, _ := knowledgePath(t, oldSpecs[0], implementDocument)
	for _, spec := range oldSpecs[1:] {
		if spec.AddDirs[len(spec.AddDirs)-1] != oldDir {
			t.Fatal("retry changed the knowledge access directory")
		}
	}
	f.AssigneeAdapter().Queue(f.Implement(change))
	f.ReviewerAdapter().Queue(f.Review(models.ReviewVerdictApproved, verification(), passingTests(agent.Claude)))
	if _, err := f.Service.Start(context.Background(), executionapi.StartRequest{IssueID: f.IssueID, Fresh: true}); err != nil {
		t.Fatal(err)
	}
	f.Wait(t, models.ExecutionPhaseInReview)
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("fresh start retained the abandoned knowledge directory: %v", err)
	}
	newSpecs := specsWithAccess(f.AssigneeAdapter().Specs(), agent.AccessImplement)
	newDir, _ := knowledgePath(t, newSpecs[len(newSpecs)-1], implementDocument)
	if newDir == oldDir || f.View(t).ID == old.ID {
		t.Fatal("fresh start reused the old logical session")
	}
}
