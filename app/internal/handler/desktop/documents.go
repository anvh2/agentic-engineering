package desktop

import (
	"context"
	"strings"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// DocumentService is the document service the Documents view and the chat
// plan card use: the same one the CLI uses.
type DocumentService interface {
	List(ctx context.Context, query documentapi.Query) ([]documentapi.Summary, error)
	Get(ctx context.Context, id, revision int64) (documentapi.Document, error)
	Create(ctx context.Context, create documentapi.Create) (documentapi.Document, error)
	Update(ctx context.Context, update documentapi.Update) (documentapi.Document, error)
	Approve(ctx context.Context, id, revision int64) (documentapi.Document, error)
	Orchestrate(ctx context.Context, id int64, state models.Orchestration) (documentapi.Document, error)
	Templates() []documentapi.Template
	ConversationDocuments(ctx context.Context, conversationID int64) ([]documentapi.Shown, error)
	IssuePlans(ctx context.Context, projectID int64) ([]documentapi.IssuePlan, error)
	SetFollowUps(ctx context.Context, id int64, state models.FollowUps) (documentapi.Document, error)
	FollowUp(ctx context.Context, id int64) (documentapi.FollowUp, error)
	DueFollowUps(ctx context.Context) ([]documentapi.FollowUp, error)
	SetHome(ctx context.Context, home documentapi.SetHome) (documentapi.Document, error)
	HomeOptions(ctx context.Context, id int64) (documentapi.HomeOptions, error)
}

// ProjectDocuments serves the Owner's document operations. Every write is
// the Owner's: the desktop is the only place a revision is approved.
type ProjectDocuments struct {
	session *Session
	ready   func() (DocumentService, error)
}

func NewProjectDocuments(session *Session, ready func() (DocumentService, error)) *ProjectDocuments {
	return &ProjectDocuments{session: session, ready: ready}
}

var owner = documentapi.Author{Name: documentapi.OwnerAuthor, Actor: models.ActorHuman}

func (d *ProjectDocuments) current() (DocumentService, context.Context, error) {
	ctx, err := d.session.get()
	if err != nil {
		return nil, nil, err
	}
	service, err := d.ready()
	return service, models.WithActor(ctx, models.ActorHuman), err
}

// ListDocuments lists a project's documents; text searches titles and the
// latest Markdown, and an empty type means every type.
func (d *ProjectDocuments) ListDocuments(projectID int64, kind, text string) ([]documentapi.Summary, error) {
	service, ctx, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.List(ctx, documentapi.Query{ProjectID: projectID, Type: models.DocumentType(strings.ToUpper(kind)), Text: text})
}

// GetDocument reads a document at a revision, the latest when zero.
func (d *ProjectDocuments) GetDocument(id, revision int64) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.Get(ctx, id, revision)
}

func (d *ProjectDocuments) CreateDocument(projectID int64, kind, title, content string) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.Create(ctx, documentapi.Create{ProjectID: projectID, Type: models.DocumentType(strings.ToUpper(kind)), Title: title, Content: content, Author: owner})
}

// UpdateDocument stores the Owner's edit of revision base as a new revision.
func (d *ProjectDocuments) UpdateDocument(id, base int64, title, content, note string) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.Update(ctx, documentapi.Update{DocumentID: id, Base: base, Title: title, Content: content, Note: note, Author: owner})
}

// ApproveDocument approves revision, which must be the latest.
func (d *ProjectDocuments) ApproveDocument(id, revision int64) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.Approve(ctx, id, revision)
}

// OrchestratePlan runs, pauses or stops a plan's orchestration.
func (d *ProjectDocuments) OrchestratePlan(id int64, state string) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.Orchestrate(ctx, id, models.Orchestration(strings.ToUpper(state)))
}

func (d *ProjectDocuments) DocumentTemplates() ([]documentapi.Template, error) {
	service, _, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.Templates(), nil
}

// IssuePlans lists the plan each issue of a project was created from, for
// the plan reference on the Working Board and in Issue Details.
func (d *ProjectDocuments) IssuePlans(projectID int64) ([]documentapi.IssuePlan, error) {
	service, ctx, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.IssuePlans(ctx, projectID)
}

// ConversationDocuments lists the revisions shown in a direct conversation,
// for its plan cards.
func (d *ProjectDocuments) ConversationDocuments(conversationID int64) ([]documentapi.Shown, error) {
	service, ctx, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.ConversationDocuments(ctx, conversationID)
}

// SetPlanHome gives a plan its home conversation (ADR-024): the existing one
// conversationID names, or a new one with agentID when it is zero. version is
// the document version the Owner saw. Only the desktop offers it.
func (d *ProjectDocuments) SetPlanHome(id, version, conversationID, agentID int64) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.SetHome(ctx, documentapi.SetHome{DocumentID: id, Version: version, ConversationID: conversationID, AgentID: agentID})
}

// PlanHomeOptions lists the Leads and conversations a plan's home can be.
func (d *ProjectDocuments) PlanHomeOptions(id int64) (documentapi.HomeOptions, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.HomeOptions{}, err
	}
	return service.HomeOptions(ctx, id)
}

// SetPlanFollowUps turns a plan's Lead follow-ups on or off (ADR-024). Only
// the Owner, through the desktop, turns them on.
func (d *ProjectDocuments) SetPlanFollowUps(id int64, state string) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.SetFollowUps(ctx, id, models.FollowUps(strings.ToUpper(state)))
}

// PlanFollowUp reads where a plan's follow-ups stand, for its card.
func (d *ProjectDocuments) PlanFollowUp(id int64) (documentapi.FollowUp, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.FollowUp{}, err
	}
	return service.FollowUp(ctx, id)
}

// DueFollowUps lists the running plans whose Lead has a follow-up due; the
// desktop gives each Lead its turn.
func (d *ProjectDocuments) DueFollowUps() ([]documentapi.FollowUp, error) {
	service, ctx, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.DueFollowUps(ctx)
}
