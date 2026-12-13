package execfixture

import (
	"context"
	"path/filepath"
	"testing"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/google/uuid"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
	workmodel "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// Extra is a project seeded beside the fixture's own, sharing its Team.
type Extra struct {
	Project string
	Repos   []string
	IssueID string
}

// AddProject seeds a project with one repository per file set and a Todo issue
// that uses the fixture's assignee and reviewer. tools replaces the project's
// tool configuration.
func (f *Fixture) AddProject(t *testing.T, key string, tools map[string]projectmodel.ProjectTool, repositories ...map[string]string) Extra {
	t.Helper()
	extra := Extra{Project: "project-" + uuid.NewString()}
	project := projectapi.Project{ID: extra.Project, Name: key, Tools: tools}
	for i, files := range repositories {
		dir := filepath.Join(f.Dir, key+"-repo-"+string(rune('a'+i)))
		InitRepository(t, dir, withIgnore(files))
		extra.Repos = append(extra.Repos, dir)
		id := "repo-" + key + "-" + string(rune('a'+i)) + "-" + extra.Project
		project.Repositories = append(project.Repositories, projectapi.Repository{ID: id, Name: key + "-" + string(rune('a'+i)), Path: dir})
		if i == 0 {
			project.DefaultRepository = id
		}
	}
	must(t, "save project", f.DB.SaveWorkingProjects(context.Background(), []projectapi.Project{project}))
	extra.IssueID = f.AddIssue(t, extra.Project, key)
	return extra
}

// AddIssue adds a Todo issue to a project of the fixture.
func (f *Fixture) AddIssue(t *testing.T, project, key string) string {
	t.Helper()
	issue := workapi.Issue{
		ID:              uuid.NewString(),
		IssueKey:        key,
		Project:         project,
		Title:           "Work in " + key,
		Description:     "Change the repositories of " + key + ".",
		Assignee:        f.Assignee.ID,
		Reviewer:        f.Reviewer.ID,
		Priority:        workmodel.High,
		Status:          workmodel.Todo,
		WorkspacePolicy: workmodel.Isolated,
		CommitPolicy:    workmodel.NoCommits,
	}
	must(t, "save issue", f.DB.SaveWorkingIssue(context.Background(), issue))
	return issue.ID
}

func withIgnore(files map[string]string) map[string]string {
	out := map[string]string{".gitignore": ".worktrees/\nnode_modules/\n"}
	for name, content := range files {
		out[name] = content
	}
	return out
}
