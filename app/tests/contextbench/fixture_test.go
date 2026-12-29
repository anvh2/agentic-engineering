package main

import (
	"path/filepath"
	"strings"
	"testing"

	document "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/external/agent"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

func TestFixtureRetainsAcceptedWorkAndSyntheticSamples(t *testing.T) {
	f := newTestFixture(t)
	execution, err := f.db.Execution(t.Context(), 2)
	if err != nil {
		t.Fatal(err)
	}
	meta := execution.Metadata
	if execution.AcceptedAt == nil || execution.Phase != models.ExecutionPhaseAccepted ||
		meta.Verdict != models.ReviewVerdictApproved || meta.ApprovedReview == "" ||
		meta.Request.Description == "" || !meta.Submitted || len(meta.Repositories) != 2 {
		t.Fatal("fixture execution lacks acceptance, its frozen objective, handoff, review, or workspace")
	}
	id, err := f.db.DocumentID(t.Context(), "PORT-DOC-12")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := f.db.Document(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	for i, value := range secretSamples() {
		if strings.Contains(agent.Redact(value, ""), value) {
			t.Errorf("synthetic sample %d does not match the current redactor", i)
		}
		if !strings.Contains(doc.Shown.Content, value) || !strings.Contains(meta.Submission, value) {
			t.Errorf("synthetic sample %d absent from document or handoff", i)
		}
	}
	project, err := f.db.Project(t.Context(), f.projectIDs["PORT"])
	if err != nil {
		t.Fatal(err)
	}
	if len(project.Repositories) != 2 {
		t.Fatal("fixture project must link two repositories")
	}
	paths := make(map[int64]string)
	for _, repo := range project.Repositories {
		paths[repo.ID] = repo.LocalPath
	}
	for _, worktree := range meta.Repositories {
		base := paths[worktree.RepositoryID]
		if base == "" {
			t.Fatalf("worktree %d has no linked repository", worktree.RepositoryID)
		}
		gitDir := testGit(t, worktree.Dir, "rev-parse", "--absolute-git-dir")
		common := testGit(t, worktree.Dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
		baseGitDir := testGit(t, base, "rev-parse", "--absolute-git-dir")
		branch := testGit(t, worktree.Dir, "symbolic-ref", "--short", "HEAD")
		if common != baseGitDir || gitDir == common || gitDir != worktree.GitDir || branch != worktree.Branch {
			t.Fatalf("%s is not a linked worktree on recorded branch %s", worktree.Dir, worktree.Branch)
		}
		start := testGit(t, base, "rev-parse", "--verify", "refs/heads/"+worktree.StartBranch)
		head := testGit(t, worktree.Dir, "rev-parse", "--verify", "HEAD")
		if start != worktree.Base || head != start || testGit(t, base, "rev-list", "--count", "HEAD") != "1" {
			t.Fatalf("%s must start at its repository's single base commit", worktree.Dir)
		}
		if got := testGit(t, worktree.Dir, "show", "HEAD:README.md"); got != "# Courier "+filepath.Base(base) {
			t.Fatalf("%s has the wrong tracked README", worktree.Dir)
		}
	}
}

func testGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := fixtureGit(t.Context(), dir, "", args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestFixtureLoadsApprovedDraftAndHistoricalRevisions(t *testing.T) {
	f := newTestFixture(t)
	id, err := f.db.DocumentID(t.Context(), "PORT-DOC-3")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := f.db.Document(t.Context(), id, 0)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Shown.Number != 3 || doc.ApprovedRevision != 2 || len(doc.Revisions) != 3 {
		t.Fatalf("latest %d, approved %d, revisions %d", doc.Shown.Number, doc.ApprovedRevision, len(doc.Revisions))
	}
	old, err := f.db.Document(t.Context(), id, 1)
	if err != nil {
		t.Fatal(err)
	}
	if old.Shown.ApprovedAt == nil || !strings.Contains(old.Shown.Content, "## Legacy offset cursors") {
		t.Fatal("historical revision lacks its previous approval or original content")
	}
	found, err := f.db.Documents(t.Context(), document.Query{ProjectID: f.projectIDs["MILL"], Text: "warehouse routing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 1 || found[0].Key != "MILL-DOC-1" {
		t.Fatal("missing the approved result from the second project")
	}
}

func newTestFixture(t *testing.T) fixture {
	t.Helper()
	f, err := openFixture(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.db.Close(); err != nil {
			t.Error(err)
		}
	})
	return f
}
