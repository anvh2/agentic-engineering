package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/go-logr/logr"

	model "github.com/anvh2/agentic-engineering/app/internal/models/team"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/service/team"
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
	registry := team.NewRegistry(storage.NewCoordination(db), logr.Discard())

	saved, err := registry.DesktopSettings(ctx, model.DesktopSettings{BudgetCents: 250}, false, true)
	if err != nil || saved != (model.DesktopSettings{BudgetCents: 250, Currency: model.CurrencyUSD, BudgetEnforcement: model.BudgetEnforcementWarn, NativeProfile: model.NativeProfileNative, KnowledgeLoading: model.KnowledgeManifestFirst, PersistentSessions: model.PersistentSessionsOff}) {
		t.Fatalf("saved = %+v, %v", saved, err)
	}
	for name, invalid := range map[string]model.DesktopSettings{
		"negative":            {BudgetCents: -1},
		"too large":           {BudgetCents: model.MaxBudgetCents + 1},
		"other currency":      {BudgetCents: 1, Currency: "EUR"},
		"unknown enforcement": {BudgetCents: 1, BudgetEnforcement: "STRICT"},
		"unknown profile":     {BudgetCents: 1, NativeProfile: "MINIMAL"},
		"unknown loading":     {BudgetCents: 1, KnowledgeLoading: "EVERYTHING"},
		"unknown sessions":    {BudgetCents: 1, PersistentSessions: "MAYBE"},
	} {
		if _, err := registry.DesktopSettings(ctx, invalid, false, true); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	if _, err := registry.GlobalKnowledge(ctx, "DOCUMENT", map[string]string{"Keep": "a", "Drop": "b"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.GlobalKnowledge(ctx, "DRAFT", map[string]string{"Drop": "draft"}, false); err != nil {
		t.Fatal(err)
	}
	// A repeated removal succeeds and returns the same records.
	for range 2 {
		left, err := registry.DeleteGlobalKnowledge(ctx, "DOCUMENT", "Drop")
		if err != nil || len(left) != 1 || left["Keep"] != "a" {
			t.Fatalf("after removal = %v, %v", left, err)
		}
	}
	drafts, err := registry.GlobalKnowledge(ctx, "DRAFT", nil, false)
	if err != nil || drafts["Drop"] != "draft" {
		t.Fatalf("removal crossed kinds: %v, %v", drafts, err)
	}
	if _, err := registry.DeleteGlobalKnowledge(ctx, "OTHER", "Keep"); !errors.Is(err, erp.IssueInvalid) {
		t.Fatalf("unknown kind: %v", err)
	}
}
