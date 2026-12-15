package execfixture

import (
	"context"
	"path/filepath"
	"testing"

	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type Extra struct {
	Project int64
	Repos   []string
	IssueID int64
}

func (f *Fixture) AddProject(t *testing.T, key string, tools map[string]models.ProjectTool, repositories ...map[string]string) Extra {
	t.Helper()
	extra := Extra{}
	input := projectapi.Project{Project: models.Project{Name: key, Key: key, DeliveryPolicy: models.DeliveryPolicyKeepIsolated,
		Metadata: models.ProjectMetadata{Tools: tools}}}
	for i, files := range repositories {
		dir := filepath.Join(f.Dir, key+"-repo-"+string(rune('a'+i)))
		InitRepository(t, dir, withIgnore(files))
		extra.Repos = append(extra.Repos, dir)
		input.Repositories = append(input.Repositories, models.Repository{Name: key + "-" + string(rune('a'+i)), LocalPath: dir})
	}
	var err error
	extra.Project, err = f.DB.SaveProject(context.Background(), input)
	must(t, "save project", err)
	extra.IssueID = f.AddIssue(t, extra.Project, key)
	return extra
}

func (f *Fixture) AddIssue(t *testing.T, projectID int64, key string) int64 {
	t.Helper()
	id, err := f.DB.CreateIssue(context.Background(), models.Issue{
		ProjectID:       projectID,
		Title:           "Work in " + key,
		Description:     "Change the repositories of " + key + ".",
		AssigneeID:      &f.Assignee.ID,
		ReviewerID:      &f.Reviewer.ID,
		Priority:        models.IssuePriorityHigh,
		Status:          models.IssueStatusTodo,
		WorkspacePolicy: models.WorkspacePolicyIsolated,
		CommitPolicy:    models.CommitPolicyNoCommits,
	})
	must(t, "save issue", err)
	return id
}

func withIgnore(files map[string]string) map[string]string {
	out := map[string]string{".gitignore": ".worktrees/\nnode_modules/\n"}
	for name, content := range files {
		out[name] = content
	}
	return out
}
