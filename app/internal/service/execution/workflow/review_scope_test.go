package workflow

import (
	"strings"
	"testing"

	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestReviewScopeEscalatesAfterSeeingTheDiff(t *testing.T) {
	meta := models.ExecutionMetadata{Repositories: []models.ExecutionRepository{{
		SnapshotCommit: "head",
		PatchChecksum:  "digest",
		Files:          []models.ExecutionFile{{Path: "docs/guide.md"}},
	}}}
	want := func(prefix string) {
		t.Helper()
		if got := reviewScope(meta); !strings.HasPrefix(got, prefix) {
			t.Fatalf("want %s, got %s", prefix, got)
		}
	}
	want("Documentation")
	meta.Request.Title = "One line SQL change"
	want("Critical")
	meta.Request.Title = "Small update"
	meta.Repositories[0].Files[0].Path = "db/migrations/001.sql"
	want("Critical")
	meta.Repositories[0].Files[0].Path = "web/package-lock.json"
	want("Dependencies")
	meta.Repositories[0].PatchTruncated = true
	want("Scope uncertain")
	meta.Repositories[0].PatchTruncated = false
	meta.Repositories[0].Files[0].Path = "main.go"
	want("Standard")
}
