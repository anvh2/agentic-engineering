package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configsvc "github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	"github.com/anvh2/agentic-engineering/app/internal/service/knowledge"
	storage "github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

func TestBudgetValidationAndGlobalDocumentRemoval(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	library := knowledge.NewLibrary(storage.NewStore(db), logr.Discard())
	settings := configsvc.New(storage.NewStore(db), logr.Discard())

	saved, err := settings.SaveDesktop(ctx, models.DesktopSettings{BudgetCents: 250})
	if err != nil || saved.Metadata.Desktop != (models.DesktopSettings{
		BudgetCents:       250,
		Currency:          models.CurrencyUSD,
		BudgetEnforcement: models.BudgetEnforcementWarn,
		NativeProfile:     models.NativeProfileNative,
		KnowledgeLoading:  models.KnowledgeLoadingManifestFirst,
	}) {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	for name, invalid := range map[string]models.DesktopSettings{
		"negative":            {BudgetCents: -1},
		"too large":           {BudgetCents: models.MaxBudgetCents + 1},
		"other currency":      {BudgetCents: 1, Currency: "EUR"},
		"unknown enforcement": {BudgetCents: 1, BudgetEnforcement: "STRICT"},
		"unknown profile":     {BudgetCents: 1, NativeProfile: "MINIMAL"},
		"unknown loading":     {BudgetCents: 1, KnowledgeLoading: "EVERYTHING"},
	} {
		if _, err := settings.SaveDesktop(ctx, invalid); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := library.Save(ctx, models.KnowledgeStatusPublished, map[string]string{"Keep": "a", "Drop": "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := library.Save(ctx, models.KnowledgeStatusDraft, map[string]string{"Drop": "draft"}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		left, err := library.Delete(ctx, models.KnowledgeStatusPublished, "Drop")
		if err != nil || len(left) != 1 || left[0].Name != "Keep" || left[0].Content != "a" {
			t.Fatalf("after removal = %v, %v", left, err)
		}
	}
	drafts, err := library.Save(ctx, models.KnowledgeStatusDraft, nil)
	if err != nil || len(drafts) != 1 || drafts[0].Name != "Drop" || drafts[0].Content != "draft" {
		t.Fatalf("removal crossed kinds: %v, %v", drafts, err)
	}
	if _, err := library.Delete(ctx, models.KnowledgeStatus("OTHER"), "Keep"); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("unknown kind: %v", err)
	}
}
