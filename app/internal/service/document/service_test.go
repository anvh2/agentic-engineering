package document

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

var (
	agentAuthor = api.Author{Name: "lead", Actor: models.ActorRuntime}
	ownerAuthor = api.Author{Name: api.OwnerAuthor, Actor: models.ActorHuman}
)

type fixture struct {
	t       *testing.T
	service Service
	project int64
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.OpenStore(ctx, filepath.Join(t.TempDir(), "documents.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	project := models.Project{Name: "Antra", Key: "AEP", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}
	id, err := db.SaveProject(ctx, projectapi.Project{Project: project})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, service: New(Config{Store: db, Log: logr.Discard()}), project: id}
}

func (f *fixture) document(kind models.DocumentType, content string) api.Document {
	f.t.Helper()
	create := api.Create{
		ProjectID: f.project,
		Type:      kind,
		Title:     "Retry",
		Content:   content,
		Author:    agentAuthor,
	}
	created, err := f.service.Create(context.Background(), create)
	if err != nil {
		f.t.Fatal(err)
	}
	return created
}

func TestDocumentEditsAddRevisionsAndAStaleEditIsAConflict(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	created := f.document(models.DocumentTypePlan, "# Retry\n\nv1")
	if created.Key != "AEP-PLAN-1" || created.Revision != 1 || created.Shown.Author != "lead" || created.Shown.Actor != models.ActorRuntime {
		t.Fatalf("created = %+v", created)
	}
	edited, err := f.service.Update(ctx, api.Update{
		DocumentID: created.ID,
		Base:       1,
		Content:    "# Retry\n\nv2",
		Note:       "Owner edit",
		Author:     ownerAuthor,
	})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Revision != 2 || edited.Title != "Retry" || edited.Shown.Note != "Owner edit" || len(edited.Revisions) != 2 {
		t.Fatalf("edited = %+v", edited)
	}
	_, err = f.service.Update(ctx, api.Update{DocumentID: created.ID, Base: 1, Content: "an edit of revision 1", Author: agentAuthor})
	if !errors.Is(err, erp.Conflict) {
		t.Fatalf("stale edit err = %v, want a conflict", err)
	}
	if _, err := f.service.Approve(ctx, created.ID, 1); !errors.Is(err, erp.Conflict) {
		t.Fatalf("approving a revision that is not the latest err = %v", err)
	}
	if _, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: "ROADMAP", Title: "x", Author: agentAuthor}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("unknown type err = %v", err)
	}
	if _, err := f.service.Create(ctx, api.Create{ProjectID: f.project, Type: models.DocumentTypePlan, Title: " ", Author: agentAuthor}); !errors.Is(err, erp.InvalidArgument) {
		t.Fatalf("empty title err = %v", err)
	}
	if _, err := f.service.Get(ctx, 999, 0); !errors.Is(err, erp.NotFound) {
		t.Fatalf("missing document err = %v", err)
	}
}
