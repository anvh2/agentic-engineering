package desktop

import (
	"context"

	deliveryapi "github.com/anvh2/agentic-engineering/app/api/delivery"
	executionapi "github.com/anvh2/agentic-engineering/app/api/execution"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/service/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/runtime"
	"github.com/anvh2/agentic-engineering/app/internal/service/execution/workflow"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	"github.com/anvh2/agentic-engineering/app/internal/service/project"
	"github.com/anvh2/agentic-engineering/app/internal/service/project/terminal"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
	"github.com/anvh2/agentic-engineering/app/internal/service/work"
	"github.com/go-logr/logr"
)

type IssueService interface {
	Start(context.Context, executionapi.StartRequest) (executionapi.Execution, error)
	Stop(context.Context, int64) (executionapi.Execution, error)
	Comment(context.Context, int64, string, string) (executionapi.CommentResult, error)
	SendConversationMessage(context.Context, int64, string, string, int, []int64) (executionapi.CommentResult, error)
	LeadMessage(ctx context.Context, issueID int64, lead, to, key, body string) (executionapi.CommentResult, error)
	Accept(context.Context, int64, string) (executionapi.Execution, error)
	PreviewDelivery(context.Context, int64, models.DeliveryPolicy) (deliveryapi.PlanView, error)
	AcceptWithDelivery(context.Context, int64, string, executionapi.DeliveryChoice) (executionapi.Execution, error)
	Get(context.Context, int64) (executionapi.Execution, error)
	List(context.Context) ([]executionapi.Execution, error)
}

type IssueSources struct {
	Issues         func() (IssueService, error)
	Records        func() (Records, error)
	Conversations  func() (collaboration.Service, error)
	Previews       func() (*runtime.Previews, error)
	Launcher       func() (*runtime.Launcher, error)
	Projects       func() (project.Service, error)
	Work           func() (work.Service, error)
	Team           func() (team.Service, error)
	Settings       func() (configuration.Service, error)
	Library        func() (knowledge.Library, error)
	ConfigurePaths func(map[models.Harness]string)
}

type IssueRuntime struct {
	session           *Session
	sources           IssueSources
	log               logr.Logger
	workspaceTerminal terminal.Manager
}

func NewIssueRuntime(session *Session, sources IssueSources, log logr.Logger) *IssueRuntime {
	return &IssueRuntime{session: session, sources: sources, log: log}
}

func (r *IssueRuntime) current() (IssueService, context.Context, error) {
	ctx, err := r.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := r.sources.Issues()
	return service, ctx, err
}

func (r *IssueRuntime) StartIssue(req executionapi.StartRequest) (executionapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.Execution{}, err
	}
	result, err := service.Start(ctx, req)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) StopIssue(issueID int64) (executionapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.Execution{}, err
	}
	result, err := service.Stop(ctx, issueID)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) CommentOnIssue(issueID int64, key, body string) (executionapi.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.CommentResult{}, err
	}
	result, err := service.Comment(ctx, issueID, key, body)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) SendConversationMessage(issueID int64, key, body string, attempt int, agentIDs []int64) (executionapi.CommentResult, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.CommentResult{}, err
	}
	result, err := service.SendConversationMessage(ctx, issueID, key, body, attempt, agentIDs)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) AcceptIssue(issueID int64, note string) (executionapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.Execution{}, err
	}
	result, err := service.Accept(ctx, issueID, note)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) PreviewDelivery(issueID int64, policy string) (deliveryapi.PlanView, error) {
	service, ctx, err := r.current()
	if err != nil {
		return deliveryapi.PlanView{}, err
	}
	result, err := service.PreviewDelivery(ctx, issueID, models.DeliveryPolicy(policy))
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) AcceptIssueWithDelivery(issueID int64, note string, choice executionapi.DeliveryChoice) (executionapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.Execution{}, err
	}
	result, err := service.AcceptWithDelivery(ctx, issueID, note, choice)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) GetIssueExecution(issueID int64) (executionapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return executionapi.Execution{}, err
	}
	result, err := service.Get(ctx, issueID)
	return result, workflow.PublicError(err)
}

func (r *IssueRuntime) ListIssueExecutions() ([]executionapi.Execution, error) {
	service, ctx, err := r.current()
	if err != nil {
		return nil, err
	}
	result, err := service.List(ctx)
	return result, workflow.PublicError(err)
}
