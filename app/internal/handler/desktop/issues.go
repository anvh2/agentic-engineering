package desktop

import (
	"context"

	"github.com/anvh2/agentic-engineering/app/internal/service/issues"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
)

// TeamSync is the Team and its executable overrides configured in the UI.
type TeamSync struct {
	Agents       []team.Profile    `json:"agents"`
	HarnessPaths map[string]string `json:"harnessPaths"`
}

// IssueService is the trusted issue API available to the desktop.
type IssueService interface {
	Start(context.Context, issues.StartRequest) (issues.Execution, error)
	Stop(string) (issues.Execution, error)
	Comment(context.Context, string, string) (issues.CommentResult, error)
	Accept(context.Context, string, string) (issues.Execution, error)
	Get(context.Context, string) (issues.Execution, error)
	List(context.Context) ([]issues.Execution, error)
}

type IssueRuntime struct {
	session  *Session
	ready    func() (IssueService, error)
	syncTeam func(TeamSync) []team.Rejection
}

func NewIssueRuntime(session *Session, ready func() (IssueService, error), syncTeam func(TeamSync) []team.Rejection) *IssueRuntime {
	return &IssueRuntime{session: session, ready: ready, syncTeam: syncTeam}
}

func (r *IssueRuntime) current() (IssueService, context.Context, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := r.ready()
	return service, ctx, err
}

// SyncTeam replaces the configured profiles and reports rejected entries.
func (r *IssueRuntime) SyncTeam(req TeamSync) []team.Rejection {
	return r.syncTeam(req)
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
func (r *IssueRuntime) CommentOnIssue(issueID, body string) (issues.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return issues.CommentResult{}, err
	}
	result, err := service.Comment(ctx, issueID, body)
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

// ListIssueExecutions summarizes every execution with its runs and usage.
func (r *IssueRuntime) ListIssueExecutions() ([]issues.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.List(ctx)
	return result, issues.PublicError(err)
}
