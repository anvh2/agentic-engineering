package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	configsvc "github.com/anvh2/agentic-engineering/app/internal/service/configuration"
	configuration "github.com/anvh2/agentic-engineering/app/internal/service/configuration/model"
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

	saved, err := settings.DesktopSettings(ctx, configuration.DesktopSettings{BudgetCents: 250}, true)
	if err != nil || saved != (configuration.DesktopSettings{
		BudgetCents:       250,
		Currency:          configuration.CurrencyUSD,
		BudgetEnforcement: configuration.BudgetEnforcementWarn,
		NativeProfile:     configuration.NativeProfileNative,
		KnowledgeLoading:  configuration.KnowledgeManifestFirst,
	}) {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	for name, invalid := range map[string]configuration.DesktopSettings{
		"negative":            {BudgetCents: -1},
		"too large":           {BudgetCents: configuration.MaxBudgetCents + 1},
		"other currency":      {BudgetCents: 1, Currency: "EUR"},
		"unknown enforcement": {BudgetCents: 1, BudgetEnforcement: "STRICT"},
		"unknown profile":     {BudgetCents: 1, NativeProfile: "MINIMAL"},
		"unknown loading":     {BudgetCents: 1, KnowledgeLoading: "EVERYTHING"},
	} {
		if _, err := settings.DesktopSettings(ctx, invalid, true); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := library.GlobalKnowledge(ctx, "DOCUMENT", map[string]string{"Keep": "a", "Drop": "b"}); err != nil {
		t.Fatal(err)
	}
	if _, err := library.GlobalKnowledge(ctx, "DRAFT", map[string]string{"Drop": "draft"}); err != nil {
		t.Fatal(err)
	}
	// A repeated removal succeeds and returns the same records.
	for range 2 {
		left, err := library.DeleteGlobalKnowledge(ctx, "DOCUMENT", "Drop")
		if err != nil || len(left) != 1 || left["Keep"] != "a" {
			t.Fatalf("after removal = %v, %v", left, err)
		}
	}
	drafts, err := library.GlobalKnowledge(ctx, "DRAFT", nil)
	if err != nil || drafts["Drop"] != "draft" {
		t.Fatalf("removal crossed kinds: %v, %v", drafts, err)
	}
	if _, err := library.DeleteGlobalKnowledge(ctx, "OTHER", "Keep"); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("unknown kind: %v", err)
	}
}
