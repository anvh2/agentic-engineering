package mcp

import (
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
	"testing"
)

func TestObjectiveProjectionPreservesCriteriaAndScope(t *testing.T) {
	view := core.ObjectiveView{AcceptanceCriteria: "must test", Tasks: []core.Task{{ID: "a", Summary: "feedback", Revision: 3}, {ID: "b", Summary: "other"}}}
	page, err := projectObjective(view, objectiveInput{TaskLimit: 1, OmitSummaries: true})
	if err != nil || !page.TasksHasMore || page.TasksNextOffset != 1 || page.AcceptanceCriteria != view.AcceptanceCriteria || page.Tasks[0].Revision != 3 || page.Tasks[0].Summary != "" {
		t.Fatalf("projection %+v %v", page, err)
	}
	if view.Tasks[0].Summary != "feedback" {
		t.Fatal("mutated source")
	}
	if _, err := projectObjective(view, objectiveInput{TaskID: "outside-objective"}); err == nil {
		t.Fatal("accepted foreign task")
	}
	legacy, err := projectObjective(view, objectiveInput{})
	if err != nil || len(legacy.Tasks) != 2 || legacy.Tasks[0].Summary != "feedback" {
		t.Fatal("legacy contract changed")
	}
}
