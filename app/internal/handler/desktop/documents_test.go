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
	plan    int64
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

func (r *recordedDocuments) Evidence(_ context.Context, plan int64, _ documentapi.EvidenceFilter) ([]documentapi.Evidence, error) {
	r.plan = plan
	return []documentapi.Evidence{{Key: "EV-1"}}, nil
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

func TestTheDesktopReadsTheEvidenceOfAPlan(t *testing.T) {
	session := &Session{}
	service := &recordedDocuments{}
	documents := NewProjectDocuments(session, func() (DocumentService, error) { return service, nil })
	if _, err := documents.PlanEvidence(9); err == nil {
		t.Fatal("a call before the session started succeeded")
	}
	session.Set(context.Background())
	evidence, err := documents.PlanEvidence(9)
	if err != nil || service.plan != 9 || len(evidence) != 1 || evidence[0].Key != "EV-1" {
		t.Fatalf("evidence of plan %d = %+v, %v", service.plan, evidence, err)
	}
}
