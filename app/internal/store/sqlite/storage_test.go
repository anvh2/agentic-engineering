package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	projectmodel "github.com/anvh2/agentic-engineering/app/internal/service/project/model"
)

func TestOpenMigratesOnceAndSetsPragmas(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "nested", "v2.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var mode string
	var fk, v, durability, walLimit int
	if err := db.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA synchronous`).Scan(&durability); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`PRAGMA journal_size_limit`).Scan(&walLimit); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT MAX(version) FROM schema_migrations`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" || fk != 1 || v != LatestVersion() || v < 1 || durability != 2 || walLimit != 4<<20 {
		t.Fatalf("mode=%s fk=%d version=%d latest=%d synchronous=%d journal_size_limit=%d", mode, fk, v, LatestVersion(), durability, walLimit)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("database mode = %v, want 0600", info.Mode())
	}
	db, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if rows != LatestVersion() {
		t.Fatalf("migrations reapplied: %d rows", rows)
	}
	baks, err := filepath.Glob(path + ".v*.bak")
	if err != nil {
		t.Fatal(err)
	}
	if len(baks) != 0 {
		t.Fatalf("no snapshot expected when nothing migrates: %v", baks)
	}
}

func TestOpenWithConfigAppliesPoolAndBusyTimeout(t *testing.T) {
	config := Config{MaxOpenConns: 3, MaxIdleConns: 1, BusyTimeout: 2 * time.Second}
	db, err := OpenWithConfig(context.Background(), filepath.Join(t.TempDir(), "configured.db"), config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Errorf("close configured database: %v", err)
		}
	}()
	if got := db.Stats().MaxOpenConnections; got != config.MaxOpenConns {
		t.Fatalf("max open connections = %d, want %d", got, config.MaxOpenConns)
	}
	var busyTimeout int
	if err := db.QueryRow("PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatal(err)
	}
	if busyTimeout != int(config.BusyTimeout.Milliseconds()) {
		t.Fatalf("busy timeout = %dms, want %dms", busyTimeout, config.BusyTimeout.Milliseconds())
	}
}

func TestOpenWithInvalidConfigFailsBeforeCreatingDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.db")
	if _, err := OpenWithConfig(context.Background(), path, Config{MaxOpenConns: 1, MaxIdleConns: 2}); err == nil {
		t.Fatal("expected invalid config error")
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database unexpectedly exists: %v", err)
	}
	if err := (Config{MaxOpenConns: maxOpenConns + 1, MaxIdleConns: 0, BusyTimeout: time.Second}).validate(); err == nil {
		t.Fatal("expected excessive pool size to be rejected")
	}
}

func TestNewerSchemaIsRefused(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations(version, name, applied_at) VALUES (999, 'future', 'x')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(ctx, path); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
}

func TestForeignKeysEnforced(t *testing.T) {
	db, err := Open(context.Background(), filepath.Join(t.TempDir(), "v2.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := db.Exec(`INSERT INTO objectives(id, project_id, title, status, wake_budget, created_at, updated_at) VALUES ('o', 'missing', 't', 'active', 1, 'x', 'x')`); err == nil {
		t.Fatal("foreign key not enforced")
	}
}

func TestMigrationFromReleasedSchema(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "existing.sqlite")
	legacy, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, `CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations[:3] {
		if _, err := legacy.ExecContext(ctx, m.sql); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
		if _, err := legacy.ExecContext(ctx, "INSERT INTO schema_migrations(version,name,applied_at) VALUES(?,?,?)", m.version, m.name, utcNow()); err != nil {
			t.Fatal(err)
		}
	}
	legacySchema := `CREATE TABLE desktop_agents (
		id TEXT PRIMARY KEY, profile TEXT NOT NULL CHECK (json_valid(profile))
	);
	CREATE TABLE desktop_issues (
		id TEXT PRIMARY KEY, record TEXT NOT NULL CHECK (json_valid(record))
	);
	CREATE TABLE desktop_agent_snapshots (
		run_id TEXT NOT NULL, agent_id TEXT NOT NULL,
		profile TEXT NOT NULL CHECK (json_valid(profile)), PRIMARY KEY (run_id, agent_id)
	);`
	if _, err := legacy.ExecContext(ctx, legacySchema); err != nil {
		t.Fatalf("create released desktop schema: %v", err)
	}
	profile := `{"id":"00000000-0000-4000-8000-000000000011","handle":"emma","name":"Emma","role":"Developer","harness":"Claude","languages":["go"],"assigned":[]}`
	record := `{"id":"00000000-0000-4000-8000-000000000012","title":"Legacy issue","status":"In Progress","priority":"No priority","assignee":"emma","reviewer":"Unassigned","comments":[{"body":"Legacy comment","at":"2026-11-29T08:00:00Z"}]}`
	if _, err := legacy.ExecContext(ctx, "INSERT INTO desktop_agents(id,profile) VALUES (?,?)", "00000000-0000-4000-8000-000000000011", profile); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, "INSERT INTO desktop_issues(id,record) VALUES (?,?)", "00000000-0000-4000-8000-000000000012", record); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"INSERT INTO projects(id,name,created_at) VALUES ('legacy-project','Legacy','2026-11-29T08:00:00Z')",
		"INSERT INTO objectives(id,project_id,title,status,wake_budget,created_at,updated_at) VALUES ('legacy-objective','legacy-project','Legacy','active',0,'2026-11-29T08:00:00Z','2026-11-29T08:00:00Z')",
		"INSERT INTO participants(id,objective_id,handle,agent,role,workdir,created_at) VALUES ('legacy-participant','legacy-objective','emma','claude','Developer','/tmp','2026-11-29T08:00:00Z')",
		"INSERT INTO sessions(id,participant_id,workdir,state,created_at) VALUES ('legacy-session','legacy-participant','/tmp','active','2026-11-29T08:00:00Z')",
		"INSERT INTO turns(id,session_id,seq,trigger,prompt,state,started_at) VALUES ('legacy-run','legacy-session',1,'start','legacy','succeeded','2026-11-29T08:00:00Z')",
	} {
		if _, err := legacy.ExecContext(ctx, statement); err != nil {
			t.Fatalf("prepare legacy run reference: %v", err)
		}
	}
	if _, err := legacy.ExecContext(ctx, "INSERT INTO desktop_agent_snapshots(run_id,agent_id,profile) VALUES (?,?,?)", "legacy-run", "00000000-0000-4000-8000-000000000011", profile); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.ExecContext(ctx, "INSERT INTO schema_migrations(version,name,applied_at) VALUES(4,?,?)", "004_desktop_records.sql", utcNow()); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	var username, status, priority string
	if err := db.QueryRowContext(ctx, `SELECT username FROM agents`).Scan(&username); err != nil || username != "emma" {
		t.Fatalf("legacy username migration: %q, %v", username, err)
	}
	if err := db.QueryRowContext(ctx, `SELECT status, priority FROM issues`).Scan(&status, &priority); err != nil || status != "IN_PROGRESS" || priority != "NO_PRIORITY" {
		t.Fatalf("legacy enum migration: %s %s, %v", status, priority, err)
	}
	var count int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM desktop_agents").Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy agent recovery evidence missing: count=%d err=%v", count, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM issue_comments").Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy comments not imported: count=%d err=%v", count, err)
	}
	// The legacy run's agent, named only by its snapshot, stays attributed
	// after migration 042 drops the snapshots; the original profile stays.
	var agentID string
	if err := db.QueryRowContext(ctx, "SELECT agent_id FROM participants WHERE id = 'legacy-participant'").Scan(&agentID); err != nil || agentID != "00000000-0000-4000-8000-000000000011" {
		t.Fatalf("legacy run attribution: %q, %v", agentID, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM desktop_agent_snapshots WHERE run_id = 'legacy-run'").Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy agent snapshot evidence missing: count=%d err=%v", count, err)
	}
}

func TestSampleRecordCleanupKeepsEditedAndUsedData(t *testing.T) {
	ctx := context.Background()
	db, err := OpenCoordination(ctx, filepath.Join(t.TempDir(), "sample.sqlite"), DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	}()
	documents := map[string]string{
		"Engineering principles": "# Engineering Principles\n\nSimplicity first. Evidence over assumptions. Preserve native harnesses.",
		"Working methodology":    "# Working Methodology\n\nMy own method.",
		"Feedback & lessons":     "# Feedback & Lessons\n\nHuman-approved calibration only.",
	}
	if err := db.SaveGlobalKnowledge(ctx, "DOCUMENT", documents); err != nil {
		t.Fatal(err)
	}
	sample := func(id, name, description string, paths ...string) projectmodel.Project {
		project := projectmodel.Project{ID: id, Name: name, Description: description}
		for _, path := range paths {
			project.Repositories = append(project.Repositories, projectmodel.Repository{ID: id + path, Name: path, Path: path})
		}
		return project
	}
	projects := []projectmodel.Project{
		sample("p1", "Agentic Engineering", "Personal AI engineering environment", "~/dev/agentic-engineering", "~/dev/shared-go-kit"),
		sample("p2", "Nexora OS", "AI-native operating system", "~/dev/nexora-os", "~/dev/shared-go-kit", "/work/real"),
		sample("p3", "CloudFarm", "My real farm project", "~/dev/cloudfarm"),
	}
	if err := db.SaveWorkingProjects(ctx, projects); err != nil {
		t.Fatal(err)
	}
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	cleanup := slices.IndexFunc(migrations, func(m migration) bool { return m.name == "020_remove_unedited_sample_records.sql" })
	if cleanup < 0 {
		t.Fatal("cleanup migration is missing")
	}
	if _, err := db.db.ExecContext(ctx, migrations[cleanup].sql); err != nil {
		t.Fatal(err)
	}

	kept, err := db.GlobalKnowledge(ctx, "DOCUMENT")
	if err != nil || !maps.Equal(kept, map[string]string{"Working methodology": documents["Working methodology"]}) {
		t.Fatalf("documents = %v, %v", kept, err)
	}
	remaining, err := db.WorkingProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, project := range remaining {
		ids = append(ids, project.ID)
		if project.ID == "p2" && len(project.Repositories) != 3 {
			t.Fatalf("a used project lost repositories: %+v", project.Repositories)
		}
	}
	if !slices.Equal(ids, []string{"p2", "p3"}) {
		t.Fatalf("projects = %v", ids)
	}
}
