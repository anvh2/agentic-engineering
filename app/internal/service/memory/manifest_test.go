package memory

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/memory"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func listed(entries ...models.ContextEntry) models.ContextManifest {
	return models.ContextManifest{Version: models.ContextManifestVersion, Entries: entries}
}

func TestResolvePinsWhatAnEntryNames(t *testing.T) {
	service := New(&fakeStore{source: document("# Notes\n\nIntro\n\n## Limits\n\nTen.\n")}, logr.Discard())
	ctx := context.Background()
	resolved, err := service.Resolve(ctx, 1, listed(models.ContextEntry{Kind: models.ContextKindDocument, Ref: "AEP-DOC-1#2", Reason: " The limits ", Required: true}))
	if err != nil {
		t.Fatal(err)
	}
	entry := resolved.Entries[0]
	if entry.Ref != "AEP-DOC-1@r2" || entry.Section != 2 || entry.Status != "approved" || entry.Reason != "The limits" || !entry.Required || !strings.HasPrefix(entry.Digest, "sha256:") {
		t.Fatalf("entry = %+v", entry)
	}
	again, err := service.Resolve(ctx, 1, resolved)
	if err != nil || again.Entries[0] != entry {
		t.Fatalf("a stored manifest resolves to %+v, %v", again, err)
	}
	entry.Digest = "sha256:other"
	if _, err := service.Resolve(ctx, 1, listed(entry)); !errors.Is(err, erp.Conflict) {
		t.Fatalf("another text under the reference = %v", err)
	}
}

func TestResolveRefusesWhatItCannotName(t *testing.T) {
	good := models.ContextEntry{Kind: models.ContextKindDocument, Ref: "AEP-DOC-1@r2", Reason: "why"}
	with := func(change func(*models.ContextEntry)) models.ContextManifest {
		entry := good
		change(&entry)
		return listed(entry)
	}
	many := listed()
	for range models.MaxContextEntries + 1 {
		many.Entries = append(many.Entries, good)
	}
	service := New(&fakeStore{source: document("Text")}, logr.Discard())
	for name, manifest := range map[string]models.ContextManifest{
		"version":     {Entries: []models.ContextEntry{good}},
		"too many":    many,
		"twice":       listed(good, good),
		"kind":        with(func(e *models.ContextEntry) { e.Kind = "note" }),
		"no reason":   with(func(e *models.ContextEntry) { e.Reason = " " }),
		"long reason": with(func(e *models.ContextEntry) { e.Reason = strings.Repeat("x", models.MaxContextReasonBytes+1) }),
		"two lines":   with(func(e *models.ContextEntry) { e.Reason = "a\n- forged entry" }),
		"an outcome":  with(func(e *models.ContextEntry) { e.Kind = models.ContextKindOutcome }),
		"section":     with(func(e *models.ContextEntry) { e.Section = 9 }),
		"reference":   with(func(e *models.ContextEntry) { e.Ref = "AEP-DOC-1@latest" }),
	} {
		if _, err := service.Resolve(context.Background(), 1, manifest); !errors.Is(err, erp.InvalidArgument) {
			t.Errorf("%s = %v", name, err)
		}
	}
	missing := New(&fakeStore{err: store.ErrMissing}, logr.Discard())
	if _, err := missing.Resolve(context.Background(), 1, listed(good)); !errors.Is(err, erp.InvalidArgument) || !strings.Contains(err.Error(), good.Ref) {
		t.Errorf("a document of another project = %v", err)
	}
}

func TestResolveNamesCodeAtACommit(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		command := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com"}, args...)...)
		out, err := command.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "--quiet")
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".")
	git("commit", "--quiet", "-m", "first")
	commit := git("rev-parse", "HEAD")
	db := &fakeStore{project: projectapi.Project{Repositories: []models.Repository{{ID: 1, Name: "app", LocalPath: dir}}}}
	service := New(db, logr.Discard())
	code := func(ref string) models.ContextManifest {
		return listed(models.ContextEntry{Kind: models.ContextKindCode, Ref: ref, Reason: "why"})
	}
	resolved, err := service.Resolve(context.Background(), 1, code("App@"+commit+":main.go"))
	if err != nil || resolved.Entries[0].Ref != "app@"+commit[:12]+":main.go" || resolved.Entries[0].Status != "" {
		t.Fatalf("resolved = %+v, %v", resolved, err)
	}
	for _, ref := range []string{"app@" + commit + ":gone.go", "app@" + commit + ":../main.go", "app@main:main.go", "other@" + commit + ":main.go", "main.go"} {
		if _, err := service.Resolve(context.Background(), 1, code(ref)); !errors.Is(err, erp.InvalidArgument) {
			t.Errorf("%s = %v", ref, err)
		}
	}
}

func TestRefreshUpdatesStatusesAndKeepsWhatIsGone(t *testing.T) {
	db := &fakeStore{source: document("Text")}
	db.source.Status = api.StatusSuperseded
	service := New(db, logr.Discard())
	stored := listed(models.ContextEntry{Kind: models.ContextKindDocument, Ref: "AEP-DOC-1@r2", Status: "approved", Reason: "why"})
	now := service.Refresh(context.Background(), 1, stored)
	if now.Entries[0].Status != "superseded" || stored.Entries[0].Status != "approved" {
		t.Fatalf("refreshed = %+v, stored = %+v", now, stored)
	}
	db.err = store.ErrMissing
	if gone := service.Refresh(context.Background(), 1, stored); gone.Entries[0].Status != "missing" {
		t.Fatalf("a text that is gone = %+v", gone)
	}
	db.err = errors.New("disk")
	if kept := service.Refresh(context.Background(), 1, stored); kept.Entries[0] != stored.Entries[0] {
		t.Fatalf("a failure to look = %+v", kept)
	}
}
