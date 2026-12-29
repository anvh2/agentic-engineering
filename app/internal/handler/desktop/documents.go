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
	Templates() []documentapi.Template
	ConversationDocuments(ctx context.Context, conversationID int64) ([]documentapi.Shown, error)
	Evidence(ctx context.Context, plan int64, filter documentapi.EvidenceFilter) ([]documentapi.Evidence, error)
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

// CreateDocument creates a document under an objective, or a standalone one
// when objectiveID is zero.
func (d *ProjectDocuments) CreateDocument(projectID, objectiveID int64, kind, title, content string) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	create := documentapi.Create{
		ProjectID:   projectID,
		ObjectiveID: objectiveID,
		Type:        models.DocumentType(strings.ToUpper(kind)),
		Title:       title,
		Content:     content,
		Author:      owner,
	}
	return service.Create(ctx, create)
}

// UpdateDocument stores the Owner's edit of revision base as a new revision.
func (d *ProjectDocuments) UpdateDocument(id, base int64, title, content, note string) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	update := documentapi.Update{
		DocumentID: id,
		Base:       base,
		Title:      title,
		Content:    content,
		Note:       note,
		Author:     owner,
	}
	return service.Update(ctx, update)
}

// ApproveDocument approves revision, which must be the latest, of a document
// that belongs to no objective; an objective is approved with its documents.
func (d *ProjectDocuments) ApproveDocument(id, revision int64) (documentapi.Document, error) {
	service, ctx, err := d.current()
	if err != nil {
		return documentapi.Document{}, err
	}
	return service.Approve(ctx, id, revision)
}

func (d *ProjectDocuments) DocumentTemplates() ([]documentapi.Template, error) {
	service, _, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.Templates(), nil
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

// PlanEvidence lists what was recorded for a plan, oldest first and without
// the images. The Owner reads it; agents and Antra record it.
func (d *ProjectDocuments) PlanEvidence(planID int64) ([]documentapi.Evidence, error) {
	service, ctx, err := d.current()
	if err != nil {
		return nil, err
	}
	return service.Evidence(ctx, planID, documentapi.EvidenceFilter{})
}
