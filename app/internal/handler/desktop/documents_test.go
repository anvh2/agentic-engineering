package desktop

import (
	"context"
	"errors"
	"testing"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

type recordedDocuments struct {
	DocumentService
	created documentapi.Create
	updated documentapi.Update
	actor   models.Actor
	query   documentapi.Query
}

func (r *recordedDocuments) Create(ctx context.Context, create documentapi.Create) (documentapi.Document, error) {
	r.created, r.actor = create, models.ActorFrom(ctx)
	return documentapi.Document{}, nil
}

func (r *recordedDocuments) Update(ctx context.Context, update documentapi.Update) (documentapi.Document, error) {
	r.updated = update
	return documentapi.Document{}, nil
}

func (r *recordedDocuments) List(_ context.Context, query documentapi.Query) ([]documentapi.Summary, error) {
	r.query = query
	return nil, nil
}

func TestTheDesktopWritesDocumentsAsTheOwner(t *testing.T) {
	session := &Session{}
	service := &recordedDocuments{}
	documents := NewProjectDocuments(session, func() (DocumentService, error) { return service, nil })
	if _, err := documents.CreateDocument(1, 4, "design", "Retry", "# Retry"); err == nil {
		t.Fatal("a call before the session started succeeded")
	}
	session.Set(context.Background())
	if _, err := documents.CreateDocument(1, 4, "design", "Retry", "# Retry"); err != nil {
		t.Fatal(err)
	}
	if service.created.Author != owner || service.actor != models.ActorHuman || service.created.Type != models.DocumentTypeDesign || service.created.ObjectiveID != 4 {
		t.Fatalf("created = %+v as %s", service.created, service.actor)
	}
	if _, err := documents.UpdateDocument(1, 3, "Retry", "# v4", "tightened scope"); err != nil {
		t.Fatal(err)
	}
	if service.updated.Base != 3 || service.updated.Author != owner || service.updated.Note != "tightened scope" {
		t.Fatalf("updated = %+v", service.updated)
	}
	if _, err := documents.ListDocuments(1, "decision", "sqlite"); err != nil || service.query.Type != models.DocumentTypeDecision || service.query.Text != "sqlite" {
		t.Fatalf("list query = %+v, %v", service.query, err)
	}
	notReady := NewProjectDocuments(session, func() (DocumentService, error) { return nil, erp.NotReady })
	if _, err := notReady.GetDocument(1, 0); !errors.Is(err, erp.NotReady) {
		t.Fatalf("before the runtime is ready err = %v", err)
	}
}
