package desktop

import (
	"context"
	"os"
	"path/filepath"

	teamapi "github.com/anvh2/agentic-engineering/app/internal/service/team/api"

	projectapi "github.com/anvh2/agentic-engineering/app/internal/service/project/api"

	workapi "github.com/anvh2/agentic-engineering/app/internal/service/work/api"

	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	collaborationapi "github.com/anvh2/agentic-engineering/app/internal/service/collaboration/api"
	deliveryapi "github.com/anvh2/agentic-engineering/app/internal/service/delivery/api"
	runtimeapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime/api"
	workflowapi "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow/api"
	doctorapi "github.com/anvh2/agentic-engineering/app/internal/service/team/doctor/api"

	configsvc "github.com/anvh2/agentic-engineering/app/internal/service/configuration"

	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"

	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	knowledgemodel "github.com/anvh2/agentic-engineering/app/internal/service/knowledge/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"

	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"

	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
)

// IssueService is the trusted issue API available to the desktop.
type IssueService interface {
	Start(context.Context, workflowapi.StartRequest) (workflowapi.Execution, error)
	Stop(string) (workflowapi.Execution, error)
	Comment(context.Context, string, string, string) (workflowapi.CommentResult, error)
	SendConversationMessage(context.Context, string, string, string, int, []string) (workflowapi.CommentResult, error)
	Accept(context.Context, string, string) (workflowapi.Execution, error)
	PreviewDelivery(context.Context, string, delivery.Policy) (deliveryapi.PlanView, error)
	AcceptWithDelivery(context.Context, string, string, workflowapi.DeliveryChoice) (workflowapi.Execution, error)
	Get(context.Context, string) (workflowapi.Execution, error)
	List(context.Context) ([]workflowapi.Execution, error)
}

// IssueSources resolve the services the issue runtime calls. Each returns
// erp.NotReady until the application finished starting.
type IssueSources struct {
	Issues         func() (IssueService, error)
	Conversations  func() (*collaboration.Conversations, error)
	Previews       func() (*runtime.Previews, error)
	Launcher       func() (*runtime.Launcher, error)
	Projects       func() (*project.Service, error)
	Work           func() (*work.Service, error)
	Team           func() (*team.Registry, error)
	Settings       func() (*configsvc.Service, error)
	Library        func() (*knowledge.Library, error)
	ConfigurePaths func(map[string]string)
}

type IssueRuntime struct {
	session *Session
	sources IssueSources
}

func NewIssueRuntime(session *Session, sources IssueSources) *IssueRuntime {
	return &IssueRuntime{session: session, sources: sources}
}

func (r *IssueRuntime) current() (IssueService, context.Context, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := r.sources.Issues()
	return service, ctx, err
}

func (r *IssueRuntime) ListTeamAgents() ([]teamapi.Profile, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return nil, err
	}
	return registry.List(ctx)
}

// TeamAgentActivity reports each agent's recorded runs for the Team list.
func (r *IssueRuntime) TeamAgentActivity() ([]teamapi.AgentActivity, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return nil, err
	}
	return registry.Activity(ctx)
}

// ListInactiveTeamAgents lists the deactivated agents.
func (r *IssueRuntime) ListInactiveTeamAgents() ([]teamapi.Profile, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return nil, err
	}
	return registry.Inactive(ctx)
}

// SetTeamAgentActive deactivates an agent, keeping its history, or activates it again.
func (r *IssueRuntime) SetTeamAgentActive(id string, active bool) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return err
	}
	return registry.SetActive(ctx, id, active)
}

// DeleteTeamAgent removes an agent that has no issues, runs or chats on record.
func (r *IssueRuntime) DeleteTeamAgent(id string) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return err
	}
	return registry.Delete(ctx, id)
}

func (r *IssueRuntime) SaveTeamAgents(profiles []teamapi.Profile) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return err
	}
	return registry.Save(ctx, profiles)
}

// SelectedProject saves the Director's project selection when asked, and
// returns the stored one.
func (r *IssueRuntime) SelectedProject(projectID string, save bool) (string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return "", err
	}
	settings, err := r.sources.Settings()
	if err != nil {
		return "", err
	}
	return settings.SelectedProject(ctx, projectID, save)
}

// ConfigureHarnessPaths saves any given executable choices, applies the saved
// ones to execution preflight and returns them.
func (r *IssueRuntime) ConfigureHarnessPaths(paths map[string]string) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	settings, err := r.sources.Settings()
	if err != nil {
		return nil, err
	}
	saved, err := settings.HarnessPaths(ctx, paths)
	if err != nil {
		return nil, err
	}
	r.sources.ConfigurePaths(saved)
	return saved, nil
}

// WorkingProjects saves the given projects, if any, and returns every project.
func (r *IssueRuntime) WorkingProjects(records []projectapi.Project) ([]projectapi.Project, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	projects, err := r.sources.Projects()
	if err != nil {
		return nil, err
	}
	if len(records) == 0 {
		return projects.List(ctx)
	}
	return projects.Save(ctx, records)
}

func (r *IssueRuntime) ListWorkingIssues() ([]workapi.Issue, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	board, err := r.sources.Work()
	if err != nil {
		return nil, err
	}
	return board.Board(ctx)
}

func (r *IssueRuntime) SaveWorkingIssue(record workapi.Issue) (workapi.Issue, error) {
	ctx, err := r.session.get()
	if err != nil {
		return workapi.Issue{}, err
	}
	board, err := r.sources.Work()
	if err != nil {
		return workapi.Issue{}, err
	}
	return board.Save(ctx, record)
}

// CompleteIssueManually is the Director's confirmed override that moves an
// issue without an accepted execution to Done, with the reason kept in its
// activity history.
func (r *IssueRuntime) CompleteIssueManually(issueID, reason string, revision int64) (workapi.Issue, error) {
	ctx, err := r.session.get()
	if err != nil {
		return workapi.Issue{}, err
	}
	board, err := r.sources.Work()
	if err != nil {
		return workapi.Issue{}, err
	}
	result, err := board.CompleteManually(ctx, issueID, reason, revision)
	return result, workflow.PublicError(err)
}

// StartIssue executes an issue, or resumes a failed or stopped execution.
func (r *IssueRuntime) StartIssue(req workflowapi.StartRequest) (workflowapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return workflowapi.Execution{}, err
	}
	result, err := service.Start(ctx, req)
	return result, workflow.PublicError(err)
}

// StopIssue interrupts the issue's execution.
func (r *IssueRuntime) StopIssue(issueID string) (workflowapi.Execution, error) {
	service, _, err := r.current()
	if err != nil {
		return workflowapi.Execution{}, err
	}
	result, err := service.Stop(issueID)
	return result, workflow.PublicError(err)
}

// CommentOnIssue records a Director comment and delivers it to mentioned agents.
func (r *IssueRuntime) CommentOnIssue(issueID, requestID, body string) (workflowapi.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return workflowapi.CommentResult{}, err
	}
	result, err := service.Comment(ctx, issueID, requestID, body)
	return result, workflow.PublicError(err)
}

// SendConversationMessage routes to explicit participant identities.
func (r *IssueRuntime) SendConversationMessage(issueID, requestID, body string, attempt int, agentIDs []string) (workflowapi.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return workflowapi.CommentResult{}, err
	}
	result, err := service.SendConversationMessage(ctx, issueID, requestID, body, attempt, agentIDs)
	return result, workflow.PublicError(err)
}

// AcceptIssue records the Director's acceptance of a reviewed result.
func (r *IssueRuntime) AcceptIssue(issueID, note string) (workflowapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return workflowapi.Execution{}, err
	}
	result, err := service.Accept(ctx, issueID, note)
	return result, workflow.PublicError(err)
}

// PreviewDelivery returns the delivery plan the Director reviews before
// accepting under a policy, with every blocker. It only reads.
func (r *IssueRuntime) PreviewDelivery(issueID, policy string) (deliveryapi.PlanView, error) {
	service, ctx, err := r.current()
	if err != nil {
		return deliveryapi.PlanView{}, err
	}
	result, err := service.PreviewDelivery(ctx, issueID, delivery.Policy(policy))
	return result, workflow.PublicError(err)
}

// AcceptIssueWithDelivery accepts the reviewed result and delivers it under the
// chosen policy. The choice names the plan revision the Director reviewed.
func (r *IssueRuntime) AcceptIssueWithDelivery(issueID, note string, choice workflowapi.DeliveryChoice) (workflowapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return workflowapi.Execution{}, err
	}
	result, err := service.AcceptWithDelivery(ctx, issueID, note, choice)
	return result, workflow.PublicError(err)
}

// GetIssueExecution returns an issue's execution; its phase is empty when the
// issue was not executed since the app started.
func (r *IssueRuntime) GetIssueExecution(issueID string) (workflowapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return workflowapi.Execution{}, err
	}
	result, err := service.Get(ctx, issueID)
	return result, workflow.PublicError(err)
}

// IssueConversation returns one bounded page of an issue's conversation, newest
// page first. attempt zero reads every attempt; beforeSeq pages toward older
// messages; limit zero selects the default page size.
func (r *IssueRuntime) IssueConversation(projectID, issueID string, attempt int, beforeSeq int64, limit int) (collaborationapi.ConversationPage, error) {
	ctx, err := r.session.get()
	if err != nil {
		return collaborationapi.ConversationPage{}, err
	}
	conversations, err := r.sources.Conversations()
	if err != nil {
		return collaborationapi.ConversationPage{}, err
	}
	return conversations.Page(ctx, projectID, issueID, attempt, beforeSeq, limit)
}

// ListIssueExecutions summarizes every execution with its runs and usage.
func (r *IssueRuntime) ListIssueExecutions() ([]workflowapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.List(ctx)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) WorkingRoles(records map[string]string) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return nil, err
	}
	return registry.Roles(ctx, records)
}

// WorkingRoleRecords lists the roles with their origin so the UI can show
// imported roles as read-only.
func (r *IssueRuntime) WorkingRoleRecords() ([]teammodel.Role, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return nil, err
	}
	return registry.RoleRecords(ctx)
}

func (r *IssueRuntime) WorkingGlobalKnowledge(kind knowledgemodel.Kind, records map[string]string) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	library, err := r.sources.Library()
	if err != nil {
		return nil, err
	}
	return library.GlobalKnowledge(ctx, kind, records)
}

// DeleteWorkingGlobalKnowledge removes one global record the Director no
// longer wants agents to receive.
func (r *IssueRuntime) DeleteWorkingGlobalKnowledge(kind knowledgemodel.Kind, name string) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	library, err := r.sources.Library()
	if err != nil {
		return nil, err
	}
	return library.DeleteGlobalKnowledge(ctx, kind, name)
}

func (r *IssueRuntime) WorkingKnowledgeSource(source knowledgemodel.Source) (knowledgemodel.Source, error) {
	ctx, err := r.session.get()
	if err != nil {
		return knowledgemodel.Source{}, err
	}
	library, err := r.sources.Library()
	if err != nil {
		return knowledgemodel.Source{}, err
	}
	return library.KnowledgeSource(ctx, source)
}

func (r *IssueRuntime) WorkingDesktopSettings(settings configuration.DesktopSettings, save bool) (configuration.DesktopSettings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return configuration.DesktopSettings{}, err
	}
	service, err := r.sources.Settings()
	if err != nil {
		return configuration.DesktopSettings{}, err
	}
	return service.DesktopSettings(ctx, settings, save)
}

// PreviewExecutionContext composes the read-only execution context for an agent
// and the globally selected project without starting an agent or execution.
func (r *IssueRuntime) PreviewExecutionContext(agentID, projectID string) (runtimeapi.ExecutionContextPreview, error) {
	ctx, err := r.session.get()
	if err != nil {
		return runtimeapi.ExecutionContextPreview{}, err
	}
	previews, err := r.sources.Previews()
	if err != nil {
		return runtimeapi.ExecutionContextPreview{}, err
	}
	result, err := previews.Context(ctx, agentID, projectID)
	return result, workflow.PublicError(err)
}

// WorkingRoleSkillPreferences returns stored exclusions for one role and harness.
func (r *IssueRuntime) WorkingRoleSkillPreferences(role, harness string) ([]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return nil, err
	}
	return registry.RoleSkillPreferences(ctx, role, harness)
}

// SaveWorkingRoleSkillPreferences saves desired exclusions, not effective settings.
func (r *IssueRuntime) SaveWorkingRoleSkillPreferences(role, harness string, names []string) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	registry, err := r.sources.Team()
	if err != nil {
		return err
	}
	return registry.SaveRoleSkillPreferences(ctx, role, harness, names)
}

// PreviewRoleLaunch resolves a draft of a role's exclusions exactly as the
// next turn will: the same runtime profile and agent.ResolveLaunch. harness is
// CLAUDE or CODEX.
func (r *IssueRuntime) PreviewRoleLaunch(harness string, names []string) (runtimeapi.LaunchPreview, error) {
	ctx, err := r.session.get()
	if err != nil {
		return runtimeapi.LaunchPreview{}, err
	}
	launcher, err := r.sources.Launcher()
	if err != nil {
		return runtimeapi.LaunchPreview{}, err
	}
	return launcher.Preview(ctx, harness, names)
}

// DiscoverSelectedWorkspaceMCP uses only the persisted selected project's default
// repository. It never accepts a filesystem path from the frontend, and it
// returns server names only.
func (r *IssueRuntime) DiscoverSelectedWorkspaceMCP(name string) doctorapi.MCPInventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctorapi.MCPInventory{
			Servers:  []doctorapi.MCPServer{},
			Warnings: []string{"User home unavailable"},
		}
	}
	discover := func(project string) doctorapi.MCPInventory { return doctor.DiscoverClaudeMCP(home, project) }
	switch name {
	case "CLAUDE":
	case "CODEX":
		discover = func(project string) doctorapi.MCPInventory { return doctor.DiscoverCodexMCP(codexHome(home), project) }
	default:
		return doctorapi.MCPInventory{
			Servers:  []doctorapi.MCPServer{},
			Warnings: []string{"Workspace MCP discovery is unsupported for this harness"},
		}
	}
	if path := r.selectedDoctorWorkspace(); path != "" {
		return discover(path)
	}
	result := discover("")
	result.Warnings = append(result.Warnings, "Selected project default repository unavailable; showing global declarations only")
	return result
}

func (r *IssueRuntime) selectedDoctorWorkspace() string {
	selected, err := r.SelectedProject("", false)
	if err == nil && selected != "" {
		projects, listErr := r.WorkingProjects(nil)
		if listErr == nil {
			for _, project := range projects {
				if project.ID != selected {
					continue
				}
				for _, repo := range project.Repositories {
					if repo.ID != project.DefaultRepository || !filepath.IsAbs(repo.Path) {
						continue
					}
					if info, statErr := os.Stat(repo.Path); statErr == nil && info.IsDir() {
						return filepath.Clean(repo.Path)
					}
				}
			}
		}
	}
	return ""
}

// DiscoverSelectedWorkspaceSkills inventories global and selected repository skills.
func (r *IssueRuntime) DiscoverSelectedWorkspaceSkills(name string) doctorapi.Inventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctorapi.Inventory{Skills: []doctorapi.Skill{}, Warnings: []string{"User home unavailable"}}
	}
	path := r.selectedDoctorWorkspace()
	result := doctor.DiscoverSkills(home, path, name)
	if path == "" {
		result.Warnings = append(result.Warnings, "Selected project default repository unavailable; showing global skills only")
	}
	return result
}
