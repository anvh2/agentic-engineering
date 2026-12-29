package team_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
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
	if err != nil || !reflect.DeepEqual(saved.Metadata.Desktop, models.DesktopSettings{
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

func TestNativeHarnessChoiceIsValidatedStoredAndKeptByBudgetSaves(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "isolation.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	settings := configsvc.New(storage.NewStore(db), logr.Discard())

	for name, invalid := range map[string]struct {
		mode   models.ClaudeIsolation
		levers []string
	}{
		"unknown mode":  {"MINIMAL", nil},
		"unknown lever": {models.ClaudeIsolationCustom, []string{"telemetry"}},
	} {
		if _, err := settings.SaveClaudeIsolation(ctx, invalid.mode, invalid.levers); !errors.Is(err, erp.IssueInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}

	saved, err := settings.SaveClaudeIsolation(ctx, models.ClaudeIsolationCustom, []string{"native-subagents", "auto-memory", "auto-memory"})
	if err != nil || saved.Metadata.Desktop.ClaudeIsolation != models.ClaudeIsolationCustom ||
		!reflect.DeepEqual(saved.Metadata.Desktop.ClaudeIsolationLevers, []string{"auto-memory", "native-subagents"}) {
		t.Fatalf("saved = %+v, %v", saved.Metadata.Desktop, err)
	}
	// The budget form does not carry the choice; saving it must not reset it.
	after, err := settings.SaveDesktop(ctx, models.DesktopSettings{BudgetCents: 500})
	if err != nil || after.Metadata.Desktop.BudgetCents != 500 || after.Metadata.Desktop.ClaudeIsolation != models.ClaudeIsolationCustom ||
		len(after.Metadata.Desktop.ClaudeIsolationLevers) != 2 {
		t.Fatalf("a budget save changed the native harness choice: %+v, %v", after.Metadata.Desktop, err)
	}
	// Levers only belong to Custom: choosing another mode drops them.
	reset, err := settings.SaveClaudeIsolation(ctx, models.ClaudeIsolationNativeDefaults, []string{"auto-memory"})
	if err != nil || reset.Metadata.Desktop.ClaudeIsolation != models.ClaudeIsolationNativeDefaults || len(reset.Metadata.Desktop.ClaudeIsolationLevers) != 0 {
		t.Fatalf("reset = %+v, %v", reset.Metadata.Desktop, err)
	}
}

func TestLaunchPolicyIsStoredAndKeptByOtherSaves(t *testing.T) {
	ctx := context.Background()
	db, err := storage.Open(ctx, filepath.Join(t.TempDir(), "policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	settings := configsvc.New(storage.NewStore(db), logr.Discard())
	saved, err := settings.SaveLaunchPolicy(ctx, true, true)
	if err != nil || !saved.Metadata.Desktop.RequireSkillExclusions || !saved.Metadata.Desktop.InlineChatKnowledge {
		t.Fatalf("saved = %+v, %v", saved.Metadata.Desktop, err)
	}
	for name, save := range map[string]func() (models.Settings, error){
		"budget": func() (models.Settings, error) {
			return settings.SaveDesktop(ctx, models.DesktopSettings{BudgetCents: 100})
		},
		"isolation": func() (models.Settings, error) {
			return settings.SaveClaudeIsolation(ctx, models.ClaudeIsolationNativeDefaults, nil)
		},
	} {
		after, err := save()
		if err != nil || !after.Metadata.Desktop.RequireSkillExclusions || !after.Metadata.Desktop.InlineChatKnowledge {
			t.Fatalf("a %s save reset the exclusion policy: %+v, %v", name, after.Metadata.Desktop, err)
		}
	}
	cleared, err := settings.SaveLaunchPolicy(ctx, false, false)
	if err != nil || cleared.Metadata.Desktop.RequireSkillExclusions || cleared.Metadata.Desktop.InlineChatKnowledge {
		t.Fatalf("cleared = %+v, %v", cleared.Metadata.Desktop, err)
	}
}
