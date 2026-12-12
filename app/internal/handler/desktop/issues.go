package desktop

import (
	"context"
	"os"
	"path/filepath"

	deliveries "github.com/anvh2/agentic-engineering/app/internal/service/delivery"
	delivery "github.com/anvh2/agentic-engineering/app/internal/service/delivery/model"
	issues "github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/team/doctor"
	teammodel "github.com/anvh2/agentic-engineering/app/internal/service/team/model"
	working "github.com/anvh2/agentic-engineering/app/internal/service/work/model"
)

// IssueService is the trusted issue API available to the desktop.
type IssueService interface {
	Projects(context.Context, []working.Project, bool) ([]working.Project, error)
	Board(context.Context) ([]working.Issue, error)
	ImportBoard(context.Context, []working.Issue) ([]working.Issue, error)
	SaveIssue(context.Context, working.Issue) (working.Issue, error)
	CompleteManually(ctx context.Context, issueID, reason string, revision int64) (working.Issue, error)
	Start(context.Context, issues.StartRequest) (issues.Execution, error)
	Stop(string) (issues.Execution, error)
	Comment(context.Context, string, string, string) (issues.CommentResult, error)
	SendConversationMessage(context.Context, string, string, string, int, []string) (issues.CommentResult, error)
	Accept(context.Context, string, string) (issues.Execution, error)
	PreviewDelivery(context.Context, string, delivery.Policy) (deliveries.PlanView, error)
	AcceptWithDelivery(context.Context, string, string, issues.DeliveryChoice) (issues.Execution, error)
	Get(context.Context, string) (issues.Execution, error)
	Conversation(ctx context.Context, projectID, issueID string, attempt int, beforeSeq int64, limit int) (issues.ConversationPage, error)
	List(context.Context) ([]issues.Execution, error)
	PreviewExecutionContext(context.Context, string, string) (issues.ExecutionContextPreview, error)
	PreviewLaunch(context.Context, string, []string) (issues.LaunchPreview, error)
}

type IssueRuntime struct {
	session        *Session
	ready          func() (IssueService, error)
	readyTeam      func() (*team.Registry, error)
	configurePaths func(map[string]string)
	// browserImport allows the one-time import of earlier builds' browser
	// records; false for an explicit data directory, which starts empty.
	browserImport bool
}

func NewIssueRuntime(session *Session, ready func() (IssueService, error), readyTeam func() (*team.Registry, error), configurePaths func(map[string]string), browserImport bool) *IssueRuntime {
	return &IssueRuntime{session: session, ready: ready, readyTeam: readyTeam, configurePaths: configurePaths, browserImport: browserImport}
}

// AcceptsBrowserImport reports whether this data directory takes the records
// earlier builds kept in browser storage. The storage itself is never cleared.
func (r *IssueRuntime) AcceptsBrowserImport() bool {
	return r.browserImport
}

func (r *IssueRuntime) current() (IssueService, context.Context, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := r.ready()
	return service, ctx, err
}

// ImportTeam loads the canonical registry, seeding it on first launch.
func (r *IssueRuntime) ImportTeam(profiles []team.Profile) ([]team.Profile, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	if !r.browserImport {
		profiles = nil
	}
	return registry.Import(ctx, profiles)
}

func (r *IssueRuntime) ListTeamAgents() ([]team.Profile, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.List(ctx)
}

// TeamAgentActivity reports each agent's recorded runs for the Team list.
func (r *IssueRuntime) TeamAgentActivity() ([]teammodel.AgentActivity, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.Activity(ctx)
}

// ListInactiveTeamAgents lists the deactivated agents.
func (r *IssueRuntime) ListInactiveTeamAgents() ([]team.Profile, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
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
	registry, err := r.readyTeam()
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
	registry, err := r.readyTeam()
	if err != nil {
		return err
	}
	return registry.Delete(ctx, id)
}

func (r *IssueRuntime) SaveTeamAgents(profiles []team.Profile) error {
	ctx, err := r.session.get()
	if err != nil {
		return err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return err
	}
	return registry.Save(ctx, profiles)
}

// SelectedProject saves the Director's project selection when asked, and
// returns the stored one.
func (r *IssueRuntime) SelectedProject(project string, save bool) (string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return "", err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return "", err
	}
	return registry.SelectedProject(ctx, project, save)
}

// ConfigureHarnessPaths saves any given executable choices, applies the saved
// ones to execution preflight and returns them.
func (r *IssueRuntime) ConfigureHarnessPaths(paths map[string]string, importing bool) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	if importing && !r.browserImport {
		paths = nil
	}
	saved, err := registry.HarnessPaths(ctx, paths, importing)
	if err != nil {
		return nil, err
	}
	r.configurePaths(saved)
	return saved, nil
}

func (r *IssueRuntime) WorkingProjects(records []working.Project, importing bool) ([]working.Project, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	return service.Projects(ctx, records, importing)
}

func (r *IssueRuntime) ListWorkingIssues() ([]working.Issue, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	return service.Board(ctx)
}

func (r *IssueRuntime) ImportWorkingIssues(records []working.Issue) ([]working.Issue, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	if !r.browserImport {
		records = nil
	}
	return service.ImportBoard(ctx, records)
}

func (r *IssueRuntime) SaveWorkingIssue(record working.Issue) (working.Issue, error) {
	service, ctx, err := r.current()
	if err != nil {
		return working.Issue{}, err
	}
	return service.SaveIssue(ctx, record)
}

// CompleteIssueManually is the Director's confirmed override that moves an
// issue without an accepted execution to Done, with the reason kept in its
// activity history.
func (r *IssueRuntime) CompleteIssueManually(issueID, reason string, revision int64) (working.Issue, error) {
	service, ctx, err := r.current()
	if err != nil {
		return working.Issue{}, err
	}
	result, err := service.CompleteManually(ctx, issueID, reason, revision)
	return result, issues.PublicError(err)
}

// StartIssue executes an issue, or resumes a failed or stopped execution.
func (r *IssueRuntime) StartIssue(req issues.StartRequest) (issues.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.Execution{}, err
	}
	result, err := service.Start(ctx, req)
	return result, issues.PublicError(err)
}

// StopIssue interrupts the issue's execution.
func (r *IssueRuntime) StopIssue(issueID string) (issues.Execution, error) {
	service, _, err := r.current()
	if err != nil {
		return issues.Execution{}, err
	}
	result, err := service.Stop(issueID)
	return result, issues.PublicError(err)
}

// CommentOnIssue records a Director comment and delivers it to mentioned agents.
func (r *IssueRuntime) CommentOnIssue(issueID, requestID, body string) (issues.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.CommentResult{}, err
	}
	result, err := service.Comment(ctx, issueID, requestID, body)
	return result, issues.PublicError(err)
}

// SendConversationMessage routes to explicit participant identities.
func (r *IssueRuntime) SendConversationMessage(issueID, requestID, body string, attempt int, agentIDs []string) (issues.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.CommentResult{}, err
	}
	result, err := service.SendConversationMessage(ctx, issueID, requestID, body, attempt, agentIDs)
	return result, issues.PublicError(err)
}

// AcceptIssue records the Director's acceptance of a reviewed result.
func (r *IssueRuntime) AcceptIssue(issueID, note string) (issues.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.Execution{}, err
	}
	result, err := service.Accept(ctx, issueID, note)
	return result, issues.PublicError(err)
}

// PreviewDelivery returns the delivery plan the Director reviews before
// accepting under a policy, with every blocker. It only reads.
func (r *IssueRuntime) PreviewDelivery(issueID, policy string) (deliveries.PlanView, error) {
	service, ctx, err := r.current()
	if err != nil {
		return deliveries.PlanView{}, err
	}
	result, err := service.PreviewDelivery(ctx, issueID, delivery.Policy(policy))
	return result, issues.PublicError(err)
}

// AcceptIssueWithDelivery accepts the reviewed result and delivers it under the
// chosen policy. The choice names the plan revision the Director reviewed.
func (r *IssueRuntime) AcceptIssueWithDelivery(issueID, note string, choice issues.DeliveryChoice) (issues.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.Execution{}, err
	}
	result, err := service.AcceptWithDelivery(ctx, issueID, note, choice)
	return result, issues.PublicError(err)
}

// GetIssueExecution returns an issue's execution; its phase is empty when the
// issue was not executed since the app started.
func (r *IssueRuntime) GetIssueExecution(issueID string) (issues.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.Execution{}, err
	}
	result, err := service.Get(ctx, issueID)
	return result, issues.PublicError(err)
}

// IssueConversation returns one bounded page of an issue's conversation, newest
// page first. attempt zero reads every attempt; beforeSeq pages toward older
// messages; limit zero selects the default page size.
func (r *IssueRuntime) IssueConversation(projectID, issueID string, attempt int, beforeSeq int64, limit int) (issues.ConversationPage, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.ConversationPage{}, err
	}
	result, err := service.Conversation(ctx, projectID, issueID, attempt, beforeSeq, limit)
	return result, issues.PublicError(err)
}

// ListIssueExecutions summarizes every execution with its runs and usage.
func (r *IssueRuntime) ListIssueExecutions() ([]issues.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.List(ctx)
	return result, issues.PublicError(err)
}

func (r *IssueRuntime) WorkingRoles(records map[string]string, importing bool) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.Roles(ctx, records, importing)
}

// WorkingRoleRecords lists the roles with their origin so the UI can show
// imported roles as read-only.
func (r *IssueRuntime) WorkingRoleRecords() ([]teammodel.RoleRecord, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.RoleRecords(ctx)
}

func (r *IssueRuntime) WorkingGlobalKnowledge(kind string, records map[string]string, importing bool) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.GlobalKnowledge(ctx, kind, records, importing)
}

// DeleteWorkingGlobalKnowledge removes one global record the Director no
// longer wants agents to receive.
func (r *IssueRuntime) DeleteWorkingGlobalKnowledge(kind, name string) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.DeleteGlobalKnowledge(ctx, kind, name)
}

func (r *IssueRuntime) WorkingKnowledgeSource(source map[string]string, importing bool) (map[string]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return nil, err
	}
	return registry.KnowledgeSource(ctx, source, importing)
}

func (r *IssueRuntime) WorkingDesktopSettings(settings team.DesktopSettings, importing, save bool) (team.DesktopSettings, error) {
	ctx, err := r.session.get()
	if err != nil {
		return team.DesktopSettings{}, err
	}
	registry, err := r.readyTeam()
	if err != nil {
		return team.DesktopSettings{}, err
	}
	return registry.DesktopSettings(ctx, settings, importing, save)
}

// PreviewExecutionContext composes the read-only execution context for an agent
// and the globally selected project without starting an agent or execution.
func (r *IssueRuntime) PreviewExecutionContext(agentID, projectID string) (issues.ExecutionContextPreview, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.ExecutionContextPreview{}, err
	}
	result, err := service.PreviewExecutionContext(ctx, agentID, projectID)
	return result, issues.PublicError(err)
}

// WorkingRoleSkillPreferences returns stored exclusions for one role and harness.
func (r *IssueRuntime) WorkingRoleSkillPreferences(role, harness string) ([]string, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, err
	}
	registry, err := r.readyTeam()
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
	registry, err := r.readyTeam()
	if err != nil {
		return err
	}
	return registry.SaveRoleSkillPreferences(ctx, role, harness, names)
}

// PreviewRoleLaunch resolves a draft of a role's exclusions exactly as the
// next turn will: the same runtime profile and agent.ResolveLaunch. harness is
// CLAUDE or CODEX.
func (r *IssueRuntime) PreviewRoleLaunch(harness string, names []string) (issues.LaunchPreview, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.LaunchPreview{}, err
	}
	result, err := service.PreviewLaunch(ctx, harness, names)
	return result, issues.PublicError(err)
}

// DiscoverSelectedWorkspaceMCP uses only the persisted selected project's default
// repository. It never accepts a filesystem path from the frontend, and it
// returns server names only.
func (r *IssueRuntime) DiscoverSelectedWorkspaceMCP(name string) doctor.MCPInventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctor.MCPInventory{Servers: []doctor.MCPServer{}, Warnings: []string{"User home unavailable"}}
	}
	discover := func(project string) doctor.MCPInventory { return doctor.DiscoverClaudeMCP(home, project) }
	switch name {
	case "Claude":
	case "Codex":
		discover = func(project string) doctor.MCPInventory { return doctor.DiscoverCodexMCP(codexHome(home), project) }
	default:
		return doctor.MCPInventory{Servers: []doctor.MCPServer{}, Warnings: []string{"Workspace MCP discovery is unsupported for this harness"}}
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
		projects, listErr := r.WorkingProjects(nil, false)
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
func (r *IssueRuntime) DiscoverSelectedWorkspaceSkills(name string) doctor.Inventory {
	home, err := os.UserHomeDir()
	if err != nil {
		return doctor.Inventory{Skills: []doctor.Skill{}, Warnings: []string{"User home unavailable"}}
	}
	path := r.selectedDoctorWorkspace()
	result := doctor.DiscoverSkills(home, path, name)
	if path == "" {
		result.Warnings = append(result.Warnings, "Selected project default repository unavailable; showing global skills only")
	}
	return result
}
