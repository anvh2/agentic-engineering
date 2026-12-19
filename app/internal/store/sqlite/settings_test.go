package sqlite

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestSettingsStartWithDefaultsAndPersistTypedMetadataAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "settings.sqlite")
	db, err := OpenStore(ctx, path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	initial, err := db.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(initial.Metadata.Desktop, models.DefaultDesktopSettings()) || initial.ProjectID != nil {
		t.Fatalf("initial settings = %+v", initial)
	}
	project, err := db.SaveProject(ctx, api.Project{Project: models.Project{Name: "P", Key: "P", DeliveryPolicy: models.DeliveryPolicyKeepIsolated}})
	if err != nil {
		t.Fatal(err)
	}
	want := models.SettingsMetadata{
		Desktop: models.DesktopSettings{
			BudgetCents:       1234,
			Currency:          models.CurrencyUSD,
			BudgetEnforcement: models.BudgetEnforcementHard,
			NativeProfile:     models.NativeProfileLean,
			KnowledgeLoading:  models.KnowledgeLoadingFullBootstrap,
		},
		HarnessPaths:    map[models.Harness]string{models.HarnessClaude: "/opt/claude"},
		KnowledgeSource: &models.KnowledgeSource{Root: "/knowledge", Ref: "main"},
	}
	if _, err := db.UpdateSettings(ctx, func(settings *models.Settings) error {
		settings.ProjectID, settings.Metadata = &project, want
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenStore(ctx, path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	got, err := reopened.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Metadata, want) || got.ProjectID == nil || *got.ProjectID != project {
		t.Fatalf("reopened settings = %+v, want %+v", got, want)
	}
}

func TestUpdateSettingsKeepsASingleRowAndRollsBackARefusedChange(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	for _, budget := range []int64{100, 200} {
		if _, err := db.UpdateSettings(ctx, func(settings *models.Settings) error {
			settings.Metadata.Desktop.BudgetCents = budget
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	var rows int
	if err := db.db.QueryRowContext(ctx, `SELECT count(*) FROM settings`).Scan(&rows); err != nil || rows != 1 {
		t.Fatalf("settings rows = %d, %v", rows, err)
	}
	refusal := context.Canceled
	if _, err := db.UpdateSettings(ctx, func(settings *models.Settings) error {
		settings.Metadata.Desktop.BudgetCents = 999
		return refusal
	}); err != refusal {
		t.Fatalf("refused change = %v", err)
	}
	got, err := db.Settings(ctx)
	if err != nil || got.Metadata.Desktop.BudgetCents != 200 {
		t.Fatalf("settings after a refused change = %+v, %v", got, err)
	}
}

func TestSelectedProjectBecomesNullWhenItsProjectIsRemoved(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	project := seedProject(t, db, "ONE")
	if _, err := db.UpdateSettings(ctx, func(settings *models.Settings) error {
		settings.ProjectID = &project
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, project); err != nil {
		t.Fatal(err)
	}
	got, err := db.Settings(ctx)
	if err != nil || got.ProjectID != nil {
		t.Fatalf("settings = %+v, %v", got, err)
	}
}
