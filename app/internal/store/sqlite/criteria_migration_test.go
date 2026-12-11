package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/anvh2/agentic-engineering/app/internal/models/working"
	"path/filepath"
	"testing"
)

func TestCriteriaMigrationMergeAndSecondStart(t *testing.T) {
	cases := []struct{ name, description, criteria, want string }{
		{"no description", "", "requirement", "## Acceptance criteria\n\nrequirement"},
		{"unicode whitespace", "Details", "\u00a0\u3000", "Details"},
		{"plain", "Details", "- check one", "Details\n\n## Acceptance criteria\n\n- check one"},
		{"already present", "Details\n- check one", "- check one", "Details\n- check one"},
		{"empty", "Details", "", "Details"},
		{"whitespace", "Details", " \t\n", "Details"},
		{"unicode multiline", "説明", "- 界 🌍\n  detail\n- café\n", "説明\n\n## Acceptance criteria\n\n- 界 🌍\n  detail\n- café\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "migration.sqlite")
			db := buildAt(t, path, 37, map[int]string{34: ""})
			raw, err := json.Marshal(map[string]string{"description": c.description, "criteria": c.criteria})
			if err != nil {
				t.Fatal(err)
			}
			exec(t, db, `INSERT INTO issues(uid,title,description,acceptance_criteria,created_at,updated_at,record) VALUES ('i','Issue',?,?,'now','now',?)`, c.description, c.criteria, string(raw))
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			for start := range 2 {
				upgraded, err := Open(context.Background(), path)
				if err != nil {
					t.Fatal(err)
				}
				var desc, record string
				if err := upgraded.QueryRow(`SELECT description,record FROM issues WHERE uid='i'`).Scan(&desc, &record); err != nil {
					t.Fatal(err)
				}
				var payload map[string]any
				if err := json.Unmarshal([]byte(record), &payload); err != nil {
					t.Fatal(err)
				}
				if desc != c.want || payload["description"] != c.want || payload["criteria"] != nil {
					t.Fatalf("start %d: %q %s", start, desc, record)
				}
				if count(t, upgraded, `SELECT count(*) FROM pragma_table_info('issues') WHERE name='acceptance_criteria'`) != 0 {
					t.Fatal("criteria column remains")
				}
				if err := upgraded.Close(); err != nil {
					t.Fatal(err)
				}
			}
			// Both old import APIs merge the same payload, including exact whitespace.
			var imported working.Issue
			if err := json.Unmarshal(raw, &imported); err != nil || imported.Description != c.want {
				t.Fatalf("legacy decode: %+v %v", imported, err)
			}
		})
	}
}

func TestCriteriaMigrationFailureRollsBackAllWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.sqlite")
	db := buildAt(t, path, 37, map[int]string{34: ""})
	exec(t, db, `INSERT INTO issues(uid,description,acceptance_criteria,created_at,updated_at,record) VALUES ('i','before','requirements','now','now','{"description":"before","criteria":"requirements"}')`)
	exec(t, db, `INSERT INTO projects(id,name,created_at) VALUES ('p','Project','now')`)
	exec(t, db, `INSERT INTO objectives(id,project_id,title,description,acceptance_criteria,status,wake_budget,created_at,updated_at) VALUES ('o','p','Title','frozen','requirements','ACTIVE',0,'now','now')`)
	exec(t, db, `CREATE TRIGGER fail_criteria_migration BEFORE UPDATE ON objectives BEGIN SELECT RAISE(ABORT,'injected migration failure'); END`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if upgraded, err := Open(context.Background(), path); err == nil {
		upgraded.Close()
		t.Fatal("fault did not fail migration")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var desc, criteria, record string
	if err := db.QueryRow(`SELECT description,acceptance_criteria,record FROM issues`).Scan(&desc, &criteria, &record); err != nil {
		t.Fatal(err)
	}
	if desc != "before" || criteria != "requirements" || record != `{"description":"before","criteria":"requirements"}` || count(t, db, `SELECT count(*) FROM schema_migrations WHERE version=38`) != 0 {
		t.Fatalf("partial migration: %q %q %s", desc, criteria, record)
	}
	exec(t, db, `DROP TRIGGER fail_criteria_migration`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if err := upgraded.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestCriteriaMigrationLegacyImportsUseTheSameMerge(t *testing.T) {
	for _, desktop := range []bool{false, true} {
		t.Run(fmt.Sprint(desktop), func(t *testing.T) {
			db, err := Open(context.Background(), filepath.Join(t.TempDir(), "import.sqlite"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			raw := []byte(`{"id":"00000000-0000-4000-8000-000000000001","title":"Imported","description":"Details","criteria":"- 界\n  detail\n","status":"TODO","priority":"HIGH","workspacePolicy":"ISOLATED","commitPolicy":"NO_COMMITS"}`)
			if desktop {
				store := NewDesktopStore(db)
				if err := store.SaveIssue(context.Background(), "00000000-0000-4000-8000-000000000001", raw); err != nil {
					t.Fatal(err)
				}
				if err := store.SaveIssue(context.Background(), "00000000-0000-4000-8000-000000000001", raw); err != nil {
					t.Fatal(err)
				}
			} else {
				var issue working.Issue
				if err := json.Unmarshal(raw, &issue); err != nil {
					t.Fatal(err)
				}
				store := NewCoordination(db)
				for range 2 {
					if err := store.ImportWorkingIssues(context.Background(), []working.Issue{issue}); err != nil {
						t.Fatal(err)
					}
				}
			}
			var description, record string
			if err := db.QueryRow(`SELECT description,record FROM issues`).Scan(&description, &record); err != nil {
				t.Fatal(err)
			}
			var payload map[string]any
			if err := json.Unmarshal([]byte(record), &payload); err != nil {
				t.Fatal(err)
			}
			if description != "Details\n\n## Acceptance criteria\n\n- 界\n  detail\n" || payload["description"] != description || payload["criteria"] != nil {
				t.Fatalf("import: %q %s", description, record)
			}
		})
	}
}
