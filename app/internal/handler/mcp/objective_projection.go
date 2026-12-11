package mcp

import (
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/core"
)

// Omitted projections retain the existing response contract.
type objectiveInput struct {
	TaskID        string `json:"task_id,omitempty" jsonschema:"Return only this objective's task"`
	TaskOffset    int    `json:"task_offset,omitempty" jsonschema:"Task page offset; use with task_limit"`
	TaskLimit     int    `json:"task_limit,omitempty" jsonschema:"Optional page size, maximum 50; omitted preserves legacy response"`
	OmitSummaries bool   `json:"omit_summaries,omitempty" jsonschema:"Omit previously read task summaries; requirements and revisions remain"`
}

func projectObjective(view core.ObjectiveView, in objectiveInput) (core.ObjectiveView, error) {
	if in.TaskOffset < 0 || in.TaskLimit < 0 || in.TaskLimit > 50 || len(in.TaskID) > 128 || (in.TaskOffset > 0 && in.TaskLimit == 0) {
		return core.ObjectiveView{}, erp.InvalidArgument
	}
	if in.TaskID != "" {
		found := false
		for _, task := range view.Tasks {
			if task.ID == in.TaskID {
				view.Tasks = []core.Task{task}
				found = true
				break
			}
		}
		if !found {
			return core.ObjectiveView{}, erp.InvalidArgument
		}
	}
	if in.TaskLimit > 0 {
		start := min(in.TaskOffset, len(view.Tasks))
		end := min(start+in.TaskLimit, len(view.Tasks))
		view.TasksHasMore = end < len(view.Tasks)
		view.TasksNextOffset = end
		view.Tasks = view.Tasks[start:end]
	}
	if in.OmitSummaries {
		view.Tasks = append([]core.Task{}, view.Tasks...)
		for i := range view.Tasks {
			view.Tasks[i].Summary = ""
		}
	}
	return view, nil
}
