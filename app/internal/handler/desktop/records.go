package desktop

import (
	"context"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	workapi "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	exemodels "github.com/anvh2/agentic-engineering/app/internal/service/execution/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
)

type Records interface {
	Settings(context.Context) (models.Settings, error)
	Projects(context.Context) ([]projectapi.Project, error)
	Issues(context.Context) ([]workapi.Issue, error)
	Agents(context.Context, models.AgentStatus) ([]teamapi.Agent, error)
	AgentActivity(context.Context) ([]teamapi.Activity, error)
	Roles(context.Context) ([]models.Role, error)
	Knowledge(context.Context, models.KnowledgeStatus) ([]models.Knowledge, error)
}

type SourceSync struct {
	Source models.KnowledgeSource `json:"source"`
	Roles  teamapi.RoleSyncResult `json:"roles"`
}

func (r *IssueRuntime) records() (Records, context.Context, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, nil, err
	}
	records, err := r.sources.Records()
	return records, ctx, err
}

func (r *IssueRuntime) Settings() (models.Settings, error) {
	logger := r.log.WithName("IssueRuntime.Settings")
	records, ctx, err := r.records()
	if err != nil {
		return models.Settings{}, err
	}
	settings, err := records.Settings(ctx)
	if err != nil {
		logger.Error(err, "Records.Settings")
		return models.Settings{}, erp.Internal
	}
	return settings, nil
}

func (r *IssueRuntime) SelectProject(projectID int64) (models.Settings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Settings{}, err
	}
	service, err := r.sources.Settings()
	if err != nil {
		return models.Settings{}, err
	}
	return service.SelectProject(ctx, projectID)
}

func (r *IssueRuntime) SaveDesktopSettings(desktop models.DesktopSettings) (models.Settings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Settings{}, err
	}
	service, err := r.sources.Settings()
	if err != nil {
		return models.Settings{}, err
	}
	return service.SaveDesktop(ctx, desktop)
}

// SaveClaudeIsolation stores how far Antra narrows the Claude sessions it
// starts. It applies to sessions started afterwards; a live session keeps the
// set it started under.
func (r *IssueRuntime) SaveClaudeIsolation(mode string, levers []string) (models.Settings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Settings{}, err
	}
	service, err := r.sources.Settings()
	if err != nil {
		return models.Settings{}, err
	}
	return service.SaveClaudeIsolation(ctx, models.ClaudeIsolation(mode), levers)
}

func (r *IssueRuntime) SaveHarnessPaths(paths map[models.Harness]string) (models.Settings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Settings{}, err
	}
	service, err := r.sources.Settings()
	if err != nil {
		return models.Settings{}, err
	}
	saved, err := service.SaveHarnessPaths(ctx, paths)
	if err != nil {
		return models.Settings{}, err
	}
	r.sources.ConfigurePaths(saved.Metadata.HarnessPaths)
	return saved, nil
}

func (r *IssueRuntime) ListProjects() ([]projectapi.Project, error) {
	logger := r.log.WithName("IssueRuntime.ListProjects")
	records, ctx, err := r.records()
	if err != nil {
		return nil, err
	}
	projects, err := records.Projects(ctx)
	if err != nil {
		logger.Error(err, "Records.Projects")
		return nil, erp.Internal
	}
	return projects, nil
}

func (r *IssueRuntime) SaveProject(input projectapi.Project) (projectapi.Project, error) {
	ctx, err := r.session.get()
	if err != nil {
		return projectapi.Project{}, err
	}
	service, err := r.sources.Projects()
	if err != nil {
		return projectapi.Project{}, err
	}
	return service.Save(ctx, input)
}

func (r *IssueRuntime) ListWorkingIssues() ([]workapi.Issue, error) {
	logger := r.log.WithName("IssueRuntime.ListWorkingIssues")
	records, ctx, err := r.records()
	if err != nil {
		return nil, err
	}
	issues, err := records.Issues(ctx)
	if err != nil {
		logger.Error(err, "Records.Issues")
		return nil, erp.Internal
	}
	return issues, nil
}

func (r *IssueRuntime) SaveWorkingIssue(issue models.Issue) (workapi.Issue, error) {
	ctx, err := r.session.get()
	if err != nil {
		return workapi.Issue{}, err
	}
	service, err := r.sources.Work()
	if err != nil {
		return workapi.Issue{}, err
	}
	return service.Save(ctx, issue)
}

func (r *IssueRuntime) CompleteIssueManually(issueID, version int64, reason string) (workapi.Issue, error) {
	ctx, err := r.session.get()
	if err != nil {
		return workapi.Issue{}, err
	}
	service, err := r.sources.Work()
	if err != nil {
		return workapi.Issue{}, err
	}
	result, err := service.CompleteManually(ctx, issueID, version, reason)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) IssueConversation(projectID, issueID int64, attempt int, beforeID int64, limit int) (collaborationapi.ConversationPage, error) {
	ctx, err := r.session.get()
	if err != nil {
		return collaborationapi.ConversationPage{}, err
	}
	service, err := r.sources.Conversations()
	if err != nil {
		return collaborationapi.ConversationPage{}, err
	}
	query := collaborationapi.ConversationQuery{IssueID: issueID, AttemptNumber: attempt, BeforeID: beforeID, Limit: limit}
	return service.Conversation(ctx, projectID, query)
}

func (r *IssueRuntime) ListTeamAgents() ([]teamapi.Agent, error) {
	return r.agentsIn(models.AgentStatusActive)
}

func (r *IssueRuntime) ListInactiveTeamAgents() ([]teamapi.Agent, error) {
	return r.agentsIn(models.AgentStatusInactive)
}

func (r *IssueRuntime) agentsIn(status models.AgentStatus) ([]teamapi.Agent, error) {
	logger := r.log.WithName("IssueRuntime.ListTeamAgents")
	records, ctx, err := r.records()
	if err != nil {
		return nil, err
	}
	agents, err := records.Agents(ctx, status)
	if err != nil {
		logger.Error(err, "Records.Agents")
		return nil, erp.Internal
	}
	return agents, nil
}

func (r *IssueRuntime) TeamAgentActivity() ([]teamapi.Activity, error) {
	logger := r.log.WithName("IssueRuntime.TeamAgentActivity")
	records, ctx, err := r.records()
	if err != nil {
		return nil, err
	}
	activity, err := records.AgentActivity(ctx)
	if err != nil {
		logger.Error(err, "Records.AgentActivity")
		return nil, erp.Internal
	}
	return activity, nil
}

func (r *IssueRuntime) SaveTeamAgent(agent models.Agent) (models.Agent, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Agent{}, err
	}
	service, err := r.sources.Team()
	if err != nil {
		return models.Agent{}, err
	}
	return service.SaveAgent(ctx, agent)
}

func (r *IssueRuntime) SetTeamAgentActive(id int64, active bool) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	service, err := r.sources.Team()
	if err != nil {
		return err
	}
	status := models.AgentStatusInactive
	if active {
		status = models.AgentStatusActive
	}
	return service.SetAgentStatus(ctx, id, status)
}

func (r *IssueRuntime) DeleteTeamAgent(id int64) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	service, err := r.sources.Team()
	if err != nil {
		return err
	}
	return service.DeleteAgent(ctx, id)
}

func (r *IssueRuntime) ListRoles() ([]models.Role, error) {
	logger := r.log.WithName("IssueRuntime.ListRoles")
	records, ctx, err := r.records()
	if err != nil {
		return nil, err
	}
	roles, err := records.Roles(ctx)
	if err != nil {
		logger.Error(err, "Records.Roles")
		return nil, erp.Internal
	}
	return roles, nil
}

func (r *IssueRuntime) SaveRole(role models.Role) (models.Role, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Role{}, err
	}
	service, err := r.sources.Team()
	if err != nil {
		return models.Role{}, err
	}
	return service.SaveRole(ctx, role)
}

func (r *IssueRuntime) SaveRoleSkillExclusions(roleID int64, harness string, names []string) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	service, err := r.sources.Team()
	if err != nil {
		return err
	}
	return service.SaveRoleSkillExclusions(ctx, roleID, models.Harness(harness), names)
}

func (r *IssueRuntime) ListKnowledge(status string) ([]models.Knowledge, error) {
	logger := r.log.WithName("IssueRuntime.ListKnowledge")
	records, ctx, err := r.records()
	if err != nil {
		return nil, err
	}
	documents, err := records.Knowledge(ctx, models.KnowledgeStatus(status))
	if err != nil {
		logger.Error(err, "Records.Knowledge")
		return nil, erp.Internal
	}
	return documents, nil
}

func (r *IssueRuntime) SaveKnowledge(status string, documents map[string]string) ([]models.Knowledge, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	library, err := r.sources.Library()
	if err != nil {
		return nil, err
	}
	return library.Save(ctx, models.KnowledgeStatus(status), documents)
}

func (r *IssueRuntime) DeleteKnowledge(status, name string) ([]models.Knowledge, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	library, err := r.sources.Library()
	if err != nil {
		return nil, err
	}
	return library.Delete(ctx, models.KnowledgeStatus(status), name)
}

func (r *IssueRuntime) SyncKnowledgeSource(source models.KnowledgeSource) (SourceSync, error) {
	ctx, err := r.session.get()
	if err != nil {
		return SourceSync{}, err
	}
	library, err := r.sources.Library()
	if err != nil {
		return SourceSync{}, err
	}
	saved, roles, err := library.SyncSource(ctx, source)
	if err != nil {
		return SourceSync{}, err
	}
	return SourceSync{Source: saved, Roles: roles}, nil
}

func (r *IssueRuntime) PreviewExecutionContext(agentID, projectID int64) (exemodels.ContextPreview, error) {
	ctx, err := r.session.get()
	if err != nil {
		return exemodels.ContextPreview{}, err
	}
	previews, err := r.sources.Previews()
	if err != nil {
		return exemodels.ContextPreview{}, err
	}
	result, err := previews.Context(ctx, agentID, projectID)
	return result, workflow.PublicError(err)
}

// SaveLaunchPolicy stores whether saved skill exclusions are requirements and
// whether a chat session's first message carries the mandatory knowledge.
func (r *IssueRuntime) SaveLaunchPolicy(requireExclusions, inlineChatKnowledge bool) (models.Settings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return models.Settings{}, err
	}
	service, err := r.sources.Settings()
	if err != nil {
		return models.Settings{}, err
	}
	return service.SaveLaunchPolicy(ctx, requireExclusions, inlineChatKnowledge)
}

// NativeHarnessSettings describes what Antra changes in the harness's native
// launch under the stored choice: every lever, the fixed changes and the
// effective launch.
func (r *IssueRuntime) NativeHarnessSettings(harness string) (exemodels.HarnessSettings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return exemodels.HarnessSettings{}, err
	}
	launcher, err := r.sources.Launcher()
	if err != nil {
		return exemodels.HarnessSettings{}, err
	}
	return launcher.HarnessSettings(ctx, models.Harness(harness))
}

func (r *IssueRuntime) PreviewRoleLaunch(harness string, names []string) (exemodels.LaunchPreview, error) {
	ctx, err := r.session.get()
	if err != nil {
		return exemodels.LaunchPreview{}, err
	}
	launcher, err := r.sources.Launcher()
	if err != nil {
		return exemodels.LaunchPreview{}, err
	}
	return launcher.Preview(ctx, models.Harness(harness), names)
}
