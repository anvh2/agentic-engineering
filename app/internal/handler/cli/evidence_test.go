package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	teamapi "github.com/anvh2/agentic-engineering/app/api/team"
	"github.com/anvh2/agentic-engineering/app/internal/external/remote"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func (d *docs) AddEvidence(_ context.Context, add documentapi.AddEvidence) (documentapi.Evidence, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.added = append(d.added, add)
	number := int64(1)
	for _, item := range d.evidence {
		if item.DocumentID == add.PlanID {
			number++
		}
	}
	item := documentapi.Evidence{
		Evidence: models.Evidence{
			DocumentID: add.PlanID, Number: number, Kind: add.Kind, Provenance: add.Provenance, RecordedBy: add.RecordedBy, Role: add.Role,
			CommitSHA: add.CommitSHA, Dirty: add.Dirty, Summary: add.Summary, Detail: add.Detail, Output: add.Output, Image: add.Image,
		},
		Key: fmt.Sprintf("EV-%d", number), Plan: fmt.Sprintf("AEP-PLAN-%d", add.PlanID), Repository: add.Repository, HasImage: len(add.Image) > 0,
	}
	if item.HasImage {
		item.ImageMime = documentapi.ImageMime(add.Image)
	}
	d.evidence = append(d.evidence, item)
	item.Image = nil
	return item, nil
}

func (d *docs) Evidence(_ context.Context, plan int64, filter documentapi.EvidenceFilter) ([]documentapi.Evidence, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []documentapi.Evidence
	for _, item := range d.evidence {
		if item.DocumentID == plan && (filter.Kind == "" || filter.Kind == item.Kind) && (filter.Repository == "" || strings.EqualFold(filter.Repository, item.Repository)) &&
			strings.HasPrefix(item.CommitSHA, filter.Commit) {
			item.Image = nil
			out = append(out, item)
		}
	}
	return out, nil
}

func (d *docs) EvidenceItem(_ context.Context, plan int64, key string) (documentapi.Evidence, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, item := range d.evidence {
		if item.DocumentID == plan && strings.EqualFold(item.Key, key) {
			return item, nil
		}
	}
	return documentapi.Evidence{}, erp.NotFound
}

// fakeCI reads pull requests from a scripted gh and names each repository's
// GitHub remote from a table.
type fakeCI struct {
	github  *remote.GitHub
	remotes map[string]remote.Repository
}

func (f fakeCI) Remote(_ context.Context, dir string) (remote.Repository, error) {
	if github, ok := f.remotes[dir]; ok {
		return github, nil
	}
	return remote.Repository{}, errors.New("not a GitHub remote")
}

func (f fakeCI) Checks(ctx context.Context, repository remote.Repository, number int) (remote.PullRequestChecks, error) {
	return f.github.Checks(ctx, repository, number)
}

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@localhost", "-c", "commit.gpgsign=false"}, args...)...)
	out, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// newRepository is a git repository with one commit; the path has no
// symbolic links in it.
func newRepository(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "init", "--quiet", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "--all")
	gitRun(t, dir, "commit", "--quiet", "-m", "base")
	return dir
}

var (
	emma      = Scope{AgentID: 21, AgentName: "emma", ProjectID: 1, Label: "test"}
	ghost     = Scope{AgentID: 22, AgentName: "ghost", ProjectID: 1, Label: "test"}
	emmaOther = Scope{AgentID: 21, AgentName: "emma", ProjectID: 2, Label: "test"}
)

// evidenceHarness is a project AEP linking the repositories api and web, with
// the plan AEP-PLAN-1, and the plan AEP-PLAN-2 of project OTH.
type evidenceHarness struct {
	*harness
	api, web string
}

func newEvidenceHarness(t *testing.T) evidenceHarness {
	t.Helper()
	h := newHarness(t)
	developer := models.Role{ID: 5, Name: "Developer", Status: models.RoleStatusActive}
	h.backend.mu.Lock()
	h.backend.agents = append(h.backend.agents,
		teamapi.Agent{Agent: models.Agent{ID: 21, Username: "emma", Name: "Emma", Status: models.AgentStatusActive}, Role: developer},
		teamapi.Agent{Agent: models.Agent{ID: 22, Username: "ghost", Name: "Ghost", Status: models.AgentStatusInactive}, Role: developer})
	e := evidenceHarness{harness: h, api: newRepository(t), web: newRepository(t)}
	h.backend.projects[0].Repositories = []models.Repository{{ID: 1, Name: "api", LocalPath: e.api}, {ID: 2, Name: "web", LocalPath: e.web}}
	h.backend.mu.Unlock()
	for _, project := range []int64{1, 2} {
		if _, err := h.docs.Create(context.Background(), documentapi.Create{ProjectID: project, Type: models.DocumentTypePlan, Title: "Plan", Content: "# Plan", Author: documentapi.Author{Name: "lead"}}); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func (e evidenceHarness) lastAdded(t *testing.T) documentapi.AddEvidence {
	t.Helper()
	e.docs.mu.Lock()
	defer e.docs.mu.Unlock()
	if len(e.docs.added) == 0 {
		t.Fatal("no evidence reached the service")
	}
	return e.docs.added[len(e.docs.added)-1]
}

func (e evidenceHarness) added() int {
	e.docs.mu.Lock()
	defer e.docs.mu.Unlock()
	return len(e.docs.added)
}

func TestACheckIsBoundToTheRepositoryAndCommitOfTheWorkingDirectory(t *testing.T) {
	e := newEvidenceHarness(t)
	head := gitRun(t, e.api, "rev-parse", "HEAD")
	output := filepath.Join(t.TempDir(), "out.txt")
	if err := os.WriteFile(output, []byte(strings.Repeat("x", documentapi.MaxOutputBytes)+"the tail"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(e.api)
	code, stdout, stderr := e.run(t, emma, "evidence", "add", "--plan", "aep-plan-1", "--kind", "check", "--command", "go test -race ./...", "--exit", "0",
		"--duration", "1m30s", "--output", output)
	if code != 0 || !strings.Contains(stdout, "Recorded EV-1 (check) for AEP-PLAN-1 at api@"+head[:10]) {
		t.Fatalf("add = %d %q %q", code, stdout, stderr)
	}
	got := e.lastAdded(t)
	if got.Repository != "api" || got.CommitSHA != head || got.Dirty || got.Kind != models.EvidenceCheck || got.Provenance != models.ProvenanceAgent ||
		got.RecordedBy != "emma" || got.Role != "Developer" || got.Summary != "go test -race ./..." {
		t.Fatalf("service received %+v", got)
	}
	if got.Detail.ExitCode == nil || *got.Detail.ExitCode != 0 || got.Detail.DurationMS != 90000 {
		t.Fatalf("detail = %+v", got.Detail)
	}
	if len(got.Output) != documentapi.MaxOutputBytes || !strings.HasSuffix(got.Output, "the tail") {
		t.Fatalf("output has %d bytes, want the last %d", len(got.Output), documentapi.MaxOutputBytes)
	}
}

func TestAWorktreeMapsToItsRepositoryAndReportsItsOwnHeadAndDirtyTree(t *testing.T) {
	e := newEvidenceHarness(t)
	worktree := filepath.Join(e.api, ".worktrees", "issue")
	gitRun(t, e.api, "worktree", "add", "--quiet", "-b", "issue", worktree)
	worktree, err := filepath.EvalSymlinks(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "b.txt"), []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitRun(t, worktree, "add", "--all")
	gitRun(t, worktree, "commit", "--quiet", "-m", "work")
	head := gitRun(t, worktree, "rev-parse", "HEAD")
	if err := os.WriteFile(filepath.Join(worktree, "a.txt"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(worktree)
	code, stdout, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "make test", "--exit", "1")
	if code != 0 || !strings.Contains(stdout, "(uncommitted changes)") {
		t.Fatalf("add = %d %q %q", code, stdout, stderr)
	}
	got := e.lastAdded(t)
	if got.Repository != "api" || got.CommitSHA != head || !got.Dirty || *got.Detail.ExitCode != 1 {
		t.Fatalf("service received %+v; want the worktree's own HEAD, dirty, mapped to api", got)
	}
}

func TestACheckNamesTheRepositoryItIsRunIn(t *testing.T) {
	e := newEvidenceHarness(t)
	t.Chdir(e.web)
	if code, _, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "go test", "--exit", "0"); code != 0 {
		t.Fatalf("add = %d %q", code, stderr)
	}
	if got := e.lastAdded(t); got.Repository != "web" {
		t.Fatalf("repository = %q, want web", got.Repository)
	}
	// An explicit --repository is sent as given; the service decides whether
	// the commit belongs to it.
	if code, _, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "go test", "--exit", "0", "--repository", "api"); code != 0 {
		t.Fatalf("add = %d %q", code, stderr)
	}
	if got := e.lastAdded(t); got.Repository != "api" || got.CommitSHA != gitRun(t, e.web, "rev-parse", "HEAD") {
		t.Fatalf("service received %+v", got)
	}
}

func TestEvidenceOutsideTheProjectsRepositoriesIsRefusedBeforeItIsSent(t *testing.T) {
	e := newEvidenceHarness(t)
	t.Chdir(newRepository(t))
	code, _, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "go test", "--exit", "0")
	if code != ExitUsage || !strings.Contains(stderr, "not a repository of the project (api, web)") {
		t.Fatalf("add = %d %q", code, stderr)
	}
	t.Chdir(t.TempDir())
	code, _, stderr = e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "go test", "--exit", "0")
	if code != ExitUsage || !strings.Contains(stderr, "not in a git checkout") {
		t.Fatalf("add outside a checkout = %d %q", code, stderr)
	}
	if e.added() != 0 {
		t.Fatal("a record reached the service")
	}
}

func TestANoteNeedsNoCheckout(t *testing.T) {
	e := newEvidenceHarness(t)
	t.Chdir(t.TempDir())
	code, stdout, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", "Verified by hand on staging.")
	if code != 0 || !strings.Contains(stdout, "Recorded EV-1 (note) for AEP-PLAN-1: Verified by hand on staging.") {
		t.Fatalf("note = %d %q %q", code, stdout, stderr)
	}
	if got := e.lastAdded(t); got.Repository != "" || got.CommitSHA != "" || got.Kind != models.EvidenceNote {
		t.Fatalf("service received %+v", got)
	}
}

func TestAScreenshotIsCheckedByItsFirstBytesAndSentOnItsOwnRoute(t *testing.T) {
	e := newEvidenceHarness(t)
	dir := t.TempDir()
	png := append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{1}, documentapi.MaxImageBytes-64)...)
	write := func(name string, data []byte) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	good := write("board.png", png)
	t.Chdir(e.api)
	code, stdout, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "screenshot", "--file", good, "--caption", "The board", "--scenario", "after retry")
	if code != 0 || !strings.Contains(stdout, "Recorded EV-1 (screenshot)") {
		t.Fatalf("screenshot of nearly 2 MB = %d %q %q", code, stdout, stderr)
	}
	if got := e.lastAdded(t); len(got.Image) != len(png) || got.Detail.Scenario != "after retry" || got.Summary != "The board" || got.Repository != "api" {
		t.Fatalf("service received %d image bytes, %+v", len(got.Image), got)
	}
	before := e.added()
	for name, tc := range map[string]struct {
		file    string
		caption string
		want    string
	}{
		"text named like a PNG":   {write("fake.png", []byte("not an image at all")), "x", "not a PNG or a JPEG"},
		"a GIF named like a JPEG": {write("anim.jpg", []byte("GIF89a....")), "x", "not a PNG or a JPEG"},
		"an image above 2 MB":     {write("big.png", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, documentapi.MaxImageBytes)...)), "x", "larger than 2 MB"},
		"a caption above 500":     {good, strings.Repeat("c", documentapi.MaxCaptionBytes+1), "longer than 500 bytes"},
		"a missing file":          {filepath.Join(dir, "missing.png"), "x", "read the image"},
		"a directory":             {dir, "x", "not a regular file"},
	} {
		code, _, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "screenshot", "--file", tc.file, "--caption", tc.caption)
		if code != ExitUsage || !strings.Contains(stderr, tc.want) {
			t.Errorf("%s: exit %d, %q; want a usage error naming %q", name, code, stderr, tc.want)
		}
	}
	if e.added() != before {
		t.Fatal("a refused image reached the service")
	}
	jpeg := write("shot.jpeg", append([]byte("\xff\xd8\xff\xe0"), make([]byte, 100)...))
	if code, _, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "screenshot", "--file", jpeg, "--caption", "JPEG"); code != 0 {
		t.Fatalf("a JPEG = %d %q", code, stderr)
	}
}

func TestEvidenceFlagMistakesAreUsageErrorsBeforeAnyConnection(t *testing.T) {
	for name, args := range map[string][]string{
		"no plan":                {"add", "--kind", "note", "--body", "x"},
		"no kind":                {"add", "--plan", "AEP-PLAN-1", "--body", "x"},
		"unknown kind":           {"add", "--plan", "AEP-PLAN-1", "--kind", "video"},
		"CI through add":         {"add", "--plan", "AEP-PLAN-1", "--kind", "ci"},
		"check without command":  {"add", "--plan", "AEP-PLAN-1", "--kind", "check", "--exit", "0"},
		"check without an exit":  {"add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "go test"},
		"command above 2 KB":     {"add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", strings.Repeat("c", documentapi.MaxCommandBytes+1), "--exit", "0"},
		"output file is missing": {"add", "--plan", "AEP-PLAN-1", "--kind", "check", "--command", "x", "--exit", "0", "--output", "/nonexistent/out.txt"},
		"note without a body":    {"add", "--plan", "AEP-PLAN-1", "--kind", "note"},
		"note above 4 KB":        {"add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", strings.Repeat("n", documentapi.MaxNoteBodyBytes+1)},
		"a flag of another kind": {"add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", "x", "--command", "go test"},
		"who recorded it":        {"add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", "x", "--recorded-by", "lead"},
		"role from a flag":       {"add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", "x", "--role", "Lead"},
		"screenshot flags":       {"add", "--plan", "AEP-PLAN-1", "--kind", "screenshot", "--caption", "x"},
		"ci without a plan":      {"ci", "--pr", "7"},
		"ci without a number":    {"ci", "--plan", "AEP-PLAN-1"},
		"ci with a bad number":   {"ci", "--plan", "AEP-PLAN-1", "--pr", "-3"},
		"list without a plan":    {"list"},
		"list with a bad kind":   {"list", "--plan", "AEP-PLAN-1", "--kind", "video"},
		"show without a plan":    {"show", "EV-1"},
		"show without a key":     {"show", "--plan", "AEP-PLAN-1"},
		"unknown command":        {"remove", "--plan", "AEP-PLAN-1"},
	} {
		exit, _, stderr := runWith(nil, append([]string{"evidence"}, args...)...)
		if exit != ExitUsage || strings.Contains(stderr, envSocket) {
			t.Errorf("%s: exit %d, %q; want a usage error before the connection", name, exit, stderr)
		}
	}
}

func TestEvidenceIsRecordedInTheNameOfTheAuthenticatedActiveAgentOnly(t *testing.T) {
	e := newEvidenceHarness(t)
	t.Chdir(t.TempDir())
	note := []string{"evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", "fine"}
	if code, _, stderr := e.run(t, ghost, note...); code != ExitUnauthorized || !strings.Contains(stderr, "only an active agent") {
		t.Fatalf("an inactive agent = %d %q, want forbidden", code, stderr)
	}
	if code, _, stderr := e.run(t, Scope{AgentID: 999, ProjectID: 1}, note...); code != ExitUnauthorized {
		t.Fatalf("an unknown agent = %d %q, want forbidden", code, stderr)
	}
	if code, _, stderr := e.run(t, emmaOther, note...); code != ExitNotFound {
		t.Fatalf("a plan of another project = %d %q, want not found", code, stderr)
	}
	if e.added() != 0 {
		t.Fatal("a refused write reached the service")
	}
	if code, _, stderr := e.run(t, emma, note...); code != 0 {
		t.Fatalf("the active agent = %d %q", code, stderr)
	}
	if got := e.lastAdded(t); got.RecordedBy != "emma" || got.Role != "Developer" {
		t.Fatalf("recorded by %q as %q", got.RecordedBy, got.Role)
	}
	// The wire has no field for who recorded it.
	client := e.client(t, emma)
	err := client.do(context.Background(), "POST", "/v1/documents/AEP-PLAN-1/evidence", nil,
		map[string]any{"kind": "note", "summary": "x", "recorded_by": "lead", "role": "Lead"}, &EvidenceResult{})
	if code(err) != CodeInvalid {
		t.Fatalf("a request naming its recorder = %v, want invalid", err)
	}
}

func TestEvidenceReadsFollowTheGrantsProject(t *testing.T) {
	e := newEvidenceHarness(t)
	t.Chdir(t.TempDir())
	if code, _, stderr := e.run(t, emma, "evidence", "add", "--plan", "AEP-PLAN-1", "--kind", "note", "--body", "first"); code != 0 {
		t.Fatalf("add = %d %q", code, stderr)
	}
	for _, reader := range []Scope{projectAgent, ghost, directorChat} {
		code, stdout, stderr := e.run(t, reader, "evidence", "list", "--plan", "AEP-PLAN-1")
		if code != 0 || !strings.Contains(stdout, "EV-1") {
			t.Errorf("%+v list = %d %q %q", reader, code, stdout, stderr)
		}
	}
	for _, args := range [][]string{{"list", "--plan", "AEP-PLAN-1"}, {"show", "--plan", "AEP-PLAN-1", "EV-1"}} {
		if code, _, _ := e.run(t, emmaOther, append([]string{"evidence"}, args...)...); code != ExitNotFound {
			t.Errorf("%v from another project = exit %d, want not found", args, code)
		}
	}
	e.docs.mu.Lock()
	e.docs.documents[0].Type = models.DocumentTypeDecision
	e.docs.mu.Unlock()
	if code, _, stderr := e.run(t, emma, "evidence", "list", "--plan", "AEP-PLAN-1"); code != ExitUsage || !strings.Contains(stderr, "is not a plan") {
		t.Errorf("evidence of a decision = %d %q", code, stderr)
	}
}

func TestListFiltersAndShowSavesTheScreenshotToANewFile(t *testing.T) {
	e := newEvidenceHarness(t)
	head := gitRun(t, e.api, "rev-parse", "HEAD")
	png := append([]byte("\x89PNG\r\n\x1a\n"), 1, 2, 3)
	shot := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(shot, png, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(e.api)
	for _, args := range [][]string{
		{"--kind", "check", "--command", "go test", "--exit", "2"},
		{"--kind", "screenshot", "--file", shot, "--caption", "The board"},
		{"--kind", "note", "--body", "A note"},
	} {
		if code, _, stderr := e.run(t, emma, append([]string{"evidence", "add", "--plan", "AEP-PLAN-1"}, args...)...); code != 0 {
			t.Fatalf("add %v = %d %q", args, code, stderr)
		}
	}
	code, stdout, _ := e.run(t, projectAgent, "evidence", "list", "--plan", "AEP-PLAN-1", "--commit", head[:8])
	if code != 0 || !strings.Contains(stdout, "EV-1") || !strings.Contains(stdout, "EV-2") || strings.Contains(stdout, "EV-3") {
		t.Fatalf("list by commit = %d\n%s", code, stdout)
	}
	code, stdout, _ = e.run(t, projectAgent, "evidence", "list", "--plan", "AEP-PLAN-1", "--kind", "NOTE", "--json")
	var listed EvidenceListResult
	if err := json.Unmarshal([]byte(stdout), &listed); err != nil || code != 0 || len(listed.Evidence) != 1 || listed.Evidence[0].Key != "EV-3" || len(listed.Evidence[0].Image) != 0 {
		t.Fatalf("list --kind note --json = %d %q %v", code, stdout, err)
	}
	save := filepath.Join(t.TempDir(), "saved.png")
	code, stdout, stderr := e.run(t, projectAgent, "evidence", "show", "--plan", "AEP-PLAN-1", "EV-2", "--save", save)
	if code != 0 || !strings.Contains(stdout, "image/png") || !strings.Contains(stdout, "Saved the screenshot to "+save) {
		t.Fatalf("show --save = %d %q %q", code, stdout, stderr)
	}
	if saved, err := os.ReadFile(save); err != nil || !bytes.Equal(saved, png) {
		t.Fatalf("saved file = %v, %v", saved, err)
	}
	if code, _, stderr := e.run(t, projectAgent, "evidence", "show", "--plan", "AEP-PLAN-1", "EV-2", "--save", save); code != ExitUsage || !strings.Contains(stderr, "file exists") {
		t.Fatalf("saving over a file = %d %q, want a refusal", code, stderr)
	}
	if code, _, stderr := e.run(t, projectAgent, "evidence", "show", "--plan", "AEP-PLAN-1", "EV-1", "--save", filepath.Join(t.TempDir(), "x.png")); code != ExitUsage || !strings.Contains(stderr, "no image to save") {
		t.Fatalf("saving a check = %d %q", code, stderr)
	}
	if code, _, _ := e.run(t, projectAgent, "evidence", "show", "--plan", "AEP-PLAN-1", "EV-9"); code != ExitNotFound {
		t.Fatalf("a missing record = exit %d, want not found", code)
	}
	code, stdout, _ = e.run(t, projectAgent, "evidence", "show", "--plan", "AEP-PLAN-1", "EV-1")
	for _, want := range []string{"exit code 2", "repository api at " + head, "recorded by emma (Developer, agent)"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("show = %q, missing %q", stdout, want)
		}
	}
}

func TestRequestBodiesStayWithinTheirBound(t *testing.T) {
	e := newEvidenceHarness(t)
	client := e.client(t, emma)
	ctx := context.Background()
	big := EvidenceWrite{Kind: "note", Summary: "x", Output: strings.Repeat("o", MaxRequestBytes)}
	if _, err := client.AddEvidence(ctx, "AEP-PLAN-1", big); code(err) != CodeInvalid {
		t.Fatalf("a note above the request bound = %v, want invalid", err)
	}
	over := EvidenceWrite{Kind: "screenshot", Summary: "x", Image: bytes.Repeat([]byte{1}, MaxScreenshotRequestBytes)}
	if _, err := client.AddEvidence(ctx, "AEP-PLAN-1", over); code(err) != CodeInvalid {
		t.Fatalf("a screenshot request above its own bound = %v, want invalid", err)
	}
	if e.added() != 0 {
		t.Fatal("an oversized request reached the service")
	}
	wrongRoute := EvidenceWrite{Kind: "screenshot", Summary: "x", Image: []byte("\x89PNG\r\n\x1a\n")}
	err := client.do(ctx, "POST", "/v1/documents/AEP-PLAN-1/evidence", nil, wrongRoute, &EvidenceResult{})
	if code(err) != CodeInvalid {
		t.Fatalf("a screenshot on the ordinary route = %v, want invalid", err)
	}
}

const (
	ciHead  = "0123456789abcdef0123456789abcdef01234567"
	ciReply = `{"number":7,"url":"https://github.com/acme/api/pull/7","headRefOid":"` + ciHead + `","headRefName":"x","baseRefName":"main","state":"OPEN","isDraft":false,
		"statusCheckRollup":[
		{"name":"build","workflowName":"CI","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"https://ci/1"},
		{"name":"unit","workflowName":"CI","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"https://ci/2"},
		{"name":"e2e","workflowName":"CI","status":"COMPLETED","conclusion":"FAILURE","detailsUrl":"https://ci/3"},
		{"name":"lint","workflowName":"CI","status":"COMPLETED","conclusion":"CANCELLED","detailsUrl":"https://ci/4"},
		{"name":"old","workflowName":"CI","status":"COMPLETED","conclusion":"CANCELLED","detailsUrl":"https://ci/5"},
		{"name":"docs","workflowName":"CI","status":"COMPLETED","conclusion":"SKIPPED","detailsUrl":"https://ci/6"},
		{"name":"deploy","workflowName":"CD","status":"IN_PROGRESS","conclusion":"","detailsUrl":"https://ci/7"},
		{"context":"legacy","state":"PENDING","targetUrl":"https://ci/8"}]}`
)

func gh(reply string, failure error, calls *[][]string) remote.Runner {
	return func(_ context.Context, args ...string) ([]byte, error) {
		*calls = append(*calls, args)
		if failure != nil {
			return nil, failure
		}
		return []byte(reply), nil
	}
}

func TestCIIsReadOnTheServerAndCancelledJobsAreNeverFailures(t *testing.T) {
	e := newEvidenceHarness(t)
	var calls [][]string
	e.ci = fakeCI{github: remote.NewGitHubWithRunner(gh(ciReply, nil, &calls)), remotes: map[string]remote.Repository{e.api: {Owner: "acme", Name: "api"}}}
	t.Chdir(t.TempDir()) // the server reads CI; no checkout is involved
	code, stdout, stderr := e.run(t, emma, "evidence", "ci", "--plan", "AEP-PLAN-1", "--pr", "7")
	if code != 0 || !strings.Contains(stdout, "Recorded EV-1 (ci) for AEP-PLAN-1 at api@0123456789: PR #7: 2 success, 1 failure, 2 cancelled, 1 skipped, 2 pending") {
		t.Fatalf("ci = %d %q %q", code, stdout, stderr)
	}
	got := e.lastAdded(t)
	if got.Kind != models.EvidenceCI || got.Provenance != models.ProvenanceAntra || got.RecordedBy != "antra" || got.Role != "Developer" || got.Repository != "api" || got.CommitSHA != ciHead || got.Dirty {
		t.Fatalf("service received %+v", got)
	}
	if got.Detail.PRNumber != 7 || got.Detail.PRURL != "https://github.com/acme/api/pull/7" || len(got.Detail.Checks) != 8 || got.Detail.Checks[3].Conclusion != "CANCELLED" || got.Detail.Checks[7].Name != "legacy" {
		t.Fatalf("detail = %+v", got.Detail)
	}
	if len(calls) != 1 || strings.Join(calls[0][:5], " ") != "pr view 7 --repo acme/api" {
		t.Fatalf("gh calls = %v", calls)
	}
	// The same read named by repository, in any case.
	if code, _, stderr := e.run(t, emma, "evidence", "ci", "--plan", "AEP-PLAN-1", "--pr", "7", "--repository", "API"); code != 0 {
		t.Fatalf("ci --repository = %d %q", code, stderr)
	}
}

func TestCIRefusesWhatItCannotMatchToARepositoryOrReach(t *testing.T) {
	e := newEvidenceHarness(t)
	var calls [][]string
	both := map[string]remote.Repository{e.api: {Owner: "acme", Name: "api"}, e.web: {Owner: "acme", Name: "web"}}
	e.ci = fakeCI{github: remote.NewGitHubWithRunner(gh(ciReply, nil, &calls)), remotes: both}
	type refusal struct {
		scope Scope
		plan  string
		args  []string
		exit  int
		want  string
	}
	for name, tc := range map[string]refusal{
		"two GitHub repositories":    {emma, "AEP-PLAN-1", []string{}, ExitUsage, "name the repository with --repository: api, web"},
		"an unknown repository":      {emma, "AEP-PLAN-1", []string{"--repository", "mobile"}, ExitUsage, `repository "mobile" is not linked`},
		"another project's plan":     {emmaOther, "AEP-PLAN-1", nil, ExitNotFound, "not found"},
		"an inactive agent":          {ghost, "AEP-PLAN-1", nil, ExitUnauthorized, "only an active agent"},
		"a plan that does not exist": {emma, "AEP-PLAN-9", nil, ExitNotFound, "not found"},
	} {
		args := append([]string{"evidence", "ci", "--plan", tc.plan, "--pr", "7"}, tc.args...)
		code, _, stderr := e.run(t, tc.scope, args...)
		if code != tc.exit || !strings.Contains(stderr, tc.want) {
			t.Errorf("%s: exit %d, %q; want exit %d naming %q", name, code, stderr, tc.exit, tc.want)
		}
	}
	e.ci = fakeCI{github: remote.NewGitHubWithRunner(gh(ciReply, nil, &calls)), remotes: map[string]remote.Repository{e.api: {Owner: "acme", Name: "api"}}}
	if code, _, stderr := e.run(t, emma, "evidence", "ci", "--plan", "AEP-PLAN-1", "--pr", "7", "--repository", "web"); code != ExitUsage || !strings.Contains(stderr, "repository web has no GitHub remote") {
		t.Errorf("a repository without a GitHub remote = %d %q", code, stderr)
	}
	e.ci = fakeCI{github: remote.NewGitHubWithRunner(gh("", errors.New("gh: token ghp_SECRET rejected"), &calls)), remotes: map[string]remote.Repository{e.api: {Owner: "acme", Name: "api"}}}
	code, _, stderr := e.run(t, emma, "evidence", "ci", "--plan", "AEP-PLAN-1", "--pr", "7")
	if code != ExitFailure || strings.Contains(stderr, "ghp_SECRET") || !strings.Contains(stderr, "pull request #7 of acme/api") {
		t.Fatalf("a provider failure = %d %q; want a safe message", code, stderr)
	}
	e.ci = nil
	if code, _, _ := e.run(t, emma, "evidence", "ci", "--plan", "AEP-PLAN-1", "--pr", "7"); code != ExitUnavailable {
		t.Fatalf("without a CI reader = exit %d, want unavailable", code)
	}
	if e.added() != 0 {
		t.Fatal("a refused CI read was recorded")
	}
}

func TestRepositoriesAreFoundThroughTheirRealPath(t *testing.T) {
	root := newRepository(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Fatal(err)
	}
	name, failed := repositoryOf(root, []RepositoryView{{Name: "linked", LocalPath: link}})
	if failed != nil || name != "linked" {
		t.Fatalf("repositoryOf = %q, %v", name, failed)
	}
	if _, failed := repositoryOf(root, nil); failed == nil || failed.Code != CodeInvalid {
		t.Fatalf("a project without repositories = %v", failed)
	}
}

func TestCommitFlagsParseARepositoryAndAHash(t *testing.T) {
	var commits commitFlags
	for _, value := range []string{"api=ABCDEF0123456789abcdef0123456789abcdef01", "0123456789abcdef0123456789abcdef01234567", " web = 0123456789abcdef0123456789abcdef01234568 "} {
		if err := commits.Set(value); err != nil {
			t.Fatalf("Set(%q) = %v", value, err)
		}
	}
	want := []documentapi.Commit{
		{Repository: "api", SHA: "abcdef0123456789abcdef0123456789abcdef01"},
		{SHA: "0123456789abcdef0123456789abcdef01234567"},
		{Repository: "web", SHA: "0123456789abcdef0123456789abcdef01234568"},
	}
	if fmt.Sprint(commits) != fmt.Sprint(want) {
		t.Fatalf("commits = %+v, want %+v", commits, want)
	}
	for _, bad := range []string{"", "api=", "=abc"} {
		if err := (&commitFlags{}).Set(bad); err == nil {
			t.Errorf("Set(%q) was accepted", bad)
		}
	}
}

func TestReportsCarryTheirPlanVerdictAndCommitsThroughDocumentsCreateAndUpdate(t *testing.T) {
	e := newEvidenceHarness(t)
	file := writeFile(t, "# Report\n")
	const apiSHA, webSHA = "0123456789abcdef0123456789abcdef01234567", "89abcdef0123456789abcdef0123456789abcdef"
	code, stdout, stderr := e.run(t, emma, "documents", "create", "--type", "report", "--title", "Verification", "--file", file,
		"--plan", "AEP-PLAN-1", "--verdict", "limitations", "--commit", "api="+apiSHA, "--commit", "web="+webSHA)
	if code != 0 || !strings.Contains(stdout, "Created AEP-REPORT-3") {
		t.Fatalf("create = %d %q %q", code, stdout, stderr)
	}
	e.docs.mu.Lock()
	created := e.docs.creates[len(e.docs.creates)-1]
	e.docs.mu.Unlock()
	if created.Type != models.DocumentTypeReport || created.Report == nil || created.Report.PlanID != 1 || created.Report.Verdict != models.VerdictLimitations ||
		fmt.Sprint(created.Report.Commits) != fmt.Sprint([]documentapi.Commit{{Repository: "api", SHA: apiSHA}, {Repository: "web", SHA: webSHA}}) {
		t.Fatalf("service received %+v", created.Report)
	}
	// A single-repository project leaves the repository name out.
	if code, _, stderr := e.run(t, emma, "documents", "create", "--type", "report", "--title", "Solo", "--file", file, "--plan", "AEP-PLAN-1", "--verdict", "READY", "--commit", apiSHA); code != 0 {
		t.Fatalf("create without a repository name = %d %q", code, stderr)
	}
	if got := e.docs.creates[len(e.docs.creates)-1].Report.Commits; len(got) != 1 || got[0].Repository != "" || got[0].SHA != apiSHA {
		t.Fatalf("commits = %+v", got)
	}
	code, stdout, stderr = e.run(t, emma, "documents", "update", "AEP-REPORT-3", "--file", file, "--base", "1", "--verdict", "not_ready")
	if code != 0 {
		t.Fatalf("update = %d %q %q", code, stdout, stderr)
	}
	if update := e.docs.updates[len(e.docs.updates)-1]; update.Report == nil || update.Report.Verdict != models.VerdictNotReady || update.Report.PlanID != 0 || len(update.Report.Commits) != 0 {
		t.Fatalf("service received %+v", update.Report)
	}
	if code, _, _ := e.run(t, emma, "documents", "update", "AEP-REPORT-3", "--file", file); code != 0 {
		t.Fatal("an update without report fields was refused")
	}
	if update := e.docs.updates[len(e.docs.updates)-1]; update.Report != nil {
		t.Fatalf("an update without report fields sent %+v", update.Report)
	}
	for name, args := range map[string][]string{
		"an unknown verdict":                {"--verdict", "maybe"},
		"a commit without a hash":           {"--commit", "api="},
		"a plan of another project":         {"--plan", "AEP-PLAN-2", "--verdict", "ready", "--commit", apiSHA},
		"a plan that does not exist":        {"--plan", "AEP-PLAN-9", "--verdict", "ready", "--commit", apiSHA},
		"report fields on a plain document": {"--type", "general", "--plan", "AEP-PLAN-1"},
	} {
		code, _, stderr := e.run(t, emma, append([]string{"documents", "create", "--title", "R", "--file", file}, args...)...)
		if code == 0 && name != "report fields on a plain document" {
			t.Errorf("%s was accepted: %q", name, stderr)
		}
	}
	// The service, not the CLI, refuses report fields on another type; the
	// request reaches it with the report so that it can.
	if got := e.docs.creates[len(e.docs.creates)-1]; got.Type != models.DocumentTypeGeneral || got.Report == nil {
		t.Fatalf("the plain document request = %+v", got)
	}
}

func TestPrintDocumentShowsWhatAReportVerifies(t *testing.T) {
	var out bytes.Buffer
	printDocument(&out, DocumentView{Key: "AEP-REPORT-1", Title: "Report", Type: "report", Plan: "AEP-PLAN-1", Verdict: "READY", Content: "# Report",
		Commits: []models.ReportCommit{{Repository: "api", SHA: "abc"}}, Shown: 1, Revision: 1})
	if !strings.Contains(out.String(), "Verifies AEP-PLAN-1: READY") || !strings.Contains(out.String(), "api at abc") {
		t.Fatalf("print = %q", out.String())
	}
}

func TestEvidenceIsDocumentedInTheHelp(t *testing.T) {
	_, root, _ := runWith(nil, "--help")
	exit, group, _ := runWith(nil, "evidence", "--help")
	if !strings.Contains(root, "evidence") || exit != ExitOK {
		t.Fatalf("root help = %q", root)
	}
	for _, name := range []string{"add", "ci", "list", "show"} {
		if !strings.Contains(group, name) {
			t.Errorf("evidence help omits %s", name)
		}
	}
	_, add, _ := runWith(nil, "evidence", "add", "--help")
	for _, want := range []string{"--kind check", "--exit", "--kind screenshot", "--caption", "--kind note", "--body", "-repository"} {
		if !strings.Contains(add, want) {
			t.Errorf("evidence add help omits %s", want)
		}
	}
	_, create, _ := runWith(nil, "documents", "create", "--help")
	for _, want := range []string{"-plan", "-verdict", "-commit"} {
		if !strings.Contains(create, want) {
			t.Errorf("documents create help omits %s", want)
		}
	}
}
