package document

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/go-logr/logr"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
	"github.com/anvh2/agentic-engineering/app/internal/store/sqlite"
)

var (
	apiSHA = strings.Repeat("a", 40)
	webSHA = strings.Repeat("b", 40)
	pngImg = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	jpgImg = append([]byte("\xff\xd8\xff\xe0"), make([]byte, 64)...)
)

// gitFake stands in for git: a directory holds the commits it was given.
type gitFake struct {
	mu      sync.Mutex
	commits map[string][]string
	asked   []string
	fail    error
}

func (g *gitFake) exists(_ context.Context, dir, sha string) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.asked = append(g.asked, dir+"@"+sha)
	if g.fail != nil {
		return false, g.fail
	}
	for _, known := range g.commits[dir] {
		if known == sha {
			return true, nil
		}
	}
	return false, nil
}

// evidenceFixture is a project with the repositories api and web, a plan, and
// another project with a plan, on a real store and a fake git.
type evidenceFixture struct {
	service Service
	git     *gitFake
	project int64
	plan    api.Document
	foreign api.Document
	single  int64
}

func newEvidenceFixture(t *testing.T) *evidenceFixture {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.OpenStore(ctx, filepath.Join(t.TempDir(), "evidence.sqlite"), sqlite.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	git := &gitFake{commits: map[string][]string{"/work/api": {apiSHA}, "/work/web": {webSHA}, "/work/solo": {apiSHA}}}
	service := New(Config{Store: db, CommitExists: git.exists, Log: logr.Discard()})
	f := &evidenceFixture{service: service, git: git}
	if f.project, err = db.SaveProject(ctx, projectapi.Project{
		Project:      models.Project{Name: "Antra", Key: "AEP", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "api", LocalPath: "/work/api"}, {Name: "web", LocalPath: "/work/web"}},
	}); err != nil {
		t.Fatal(err)
	}
	if f.single, err = db.SaveProject(ctx, projectapi.Project{
		Project:      models.Project{Name: "Solo", Key: "SOL", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "solo", LocalPath: "/work/solo"}},
	}); err != nil {
		t.Fatal(err)
	}
	f.plan = f.document(t, f.project, models.DocumentTypePlan)
	f.foreign = f.document(t, f.single, models.DocumentTypePlan)
	return f
}

func (f *evidenceFixture) document(t *testing.T, project int64, kind models.DocumentType) api.Document {
	t.Helper()
	created, err := f.service.Create(context.Background(), api.Create{
		ProjectID: project,
		Type:      kind,
		Title:     "Plan",
		Content:   "# Plan",
		Author:    agentAuthor,
	})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func (f *evidenceFixture) check(command string) api.AddEvidence {
	exit := 0
	return api.AddEvidence{
		PlanID:     f.plan.ID,
		Kind:       models.EvidenceCheck,
		Provenance: models.ProvenanceAgent,
		RecordedBy: "emma",
		Role:       "Developer",
		Repository: "api",
		CommitSHA:  apiSHA,
		Summary:    command,
		Detail:     models.EvidenceDetail{ExitCode: &exit},
	}
}

func invalid(t *testing.T, name string, err error) {
	t.Helper()
	if !errors.Is(err, erp.InvalidArgument) {
		t.Errorf("%s: error = %v, want an invalid argument", name, err)
	}
}

func TestAddEvidenceRecordsACheckBoundToTheCommitOfItsRepository(t *testing.T) {
	f := newEvidenceFixture(t)
	add := f.check("go test -race ./...")
	add.Output = strings.Repeat("x", api.MaxOutputBytes) + "TAIL"
	add.Dirty = true
	item, err := f.service.AddEvidence(context.Background(), add)
	if err != nil {
		t.Fatal(err)
	}
	if item.Key != "EV-1" || item.Plan != f.plan.Key || item.Repository != "api" || item.CommitSHA != apiSHA || !item.Dirty || item.Provenance != models.ProvenanceAgent ||
		item.RecordedBy != "emma" || item.Role != "Developer" {
		t.Fatalf("item = %+v", item)
	}
	if len(item.Output) != api.MaxOutputBytes || !strings.HasSuffix(item.Output, "TAIL") {
		t.Fatalf("output keeps %d bytes ending %q, want the last %d", len(item.Output), item.Output[len(item.Output)-4:], api.MaxOutputBytes)
	}
	if want := "/work/api@" + apiSHA; len(f.git.asked) != 1 || f.git.asked[0] != want {
		t.Fatalf("git was asked %v, want %q", f.git.asked, want)
	}
	listed, err := f.service.Evidence(context.Background(), f.plan.ID, api.EvidenceFilter{Repository: "api", Kind: models.EvidenceCheck})
	if err != nil || len(listed) != 1 || listed[0].Key != "EV-1" {
		t.Fatalf("Evidence = %+v, %v", listed, err)
	}
	if got, err := f.service.EvidenceItem(context.Background(), f.plan.ID, "ev-1"); err != nil || got.Summary != "go test -race ./..." {
		t.Fatalf("EvidenceItem = %+v, %v", got, err)
	}
}

func TestAddEvidenceKeepsTheTailOfOutputAtACharacterBoundary(t *testing.T) {
	text := strings.Repeat("é", api.MaxOutputBytes) // two bytes each
	got := tail(text, api.MaxOutputBytes)
	if len(got) > api.MaxOutputBytes || len(got)%2 != 0 || strings.ContainsRune(got, '�') {
		t.Fatalf("tail has %d bytes and a broken character", len(got))
	}
	if got := tail("a\xffb", 100); got != "a�b" {
		t.Fatalf("invalid UTF-8 became %q", got)
	}
}

func TestAddEvidenceRefusesWhatBreaksItsBounds(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	shot := func() api.AddEvidence {
		add := f.check("The board")
		add.Kind, add.Detail, add.Image = models.EvidenceScreenshot, models.EvidenceDetail{}, pngImg
		return add
	}
	note := func(body string) api.AddEvidence {
		return api.AddEvidence{
			PlanID:     f.plan.ID,
			Kind:       models.EvidenceNote,
			Provenance: models.ProvenanceAgent,
			RecordedBy: "emma",
			Role:       "Developer",
			Summary:    body,
		}
	}
	cases := map[string]api.AddEvidence{}
	add := f.check(strings.Repeat("c", api.MaxCommandBytes+1))
	cases["a command above 2 KB"] = add
	add = f.check("go test")
	add.Detail.ExitCode = nil
	cases["a check without an exit code"] = add
	add = shot()
	add.Summary = strings.Repeat("c", api.MaxCaptionBytes+1)
	cases["a caption above 500 bytes"] = add
	add = shot()
	add.Image = append(pngImg, make([]byte, api.MaxImageBytes)...)
	cases["an image above 2 MB"] = add
	add = shot()
	add.Image = []byte("GIF89a....")
	cases["an image that is neither PNG nor JPEG"] = add
	add = shot()
	add.Image = []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")
	cases["an SVG named like an image"] = add
	add = shot()
	add.Image = nil
	cases["a screenshot without an image"] = add
	add = shot()
	add.Detail.Scenario = strings.Repeat("s", api.MaxScenarioBytes+1)
	cases["a scenario above 500 bytes"] = add
	add = f.check("go test")
	add.Image = pngImg
	cases["an image on a check"] = add
	cases["a note above 4 KB"] = note(strings.Repeat("n", api.MaxNoteBodyBytes+1))
	cases["an empty note"] = note("  ")
	add = note("a note")
	add.Repository = "api"
	cases["a note with a repository but no commit"] = add
	add = f.check("go test")
	add.CommitSHA = ""
	cases["a check without a commit"] = add
	add = f.check("go test")
	add.CommitSHA = "HEAD"
	cases["a commit that is a revision expression"] = add
	add = f.check("go test")
	add.CommitSHA = apiSHA[:12]
	cases["an abbreviated commit"] = add
	add = f.check("go test")
	add.RecordedBy = ""
	cases["a record without a recorder"] = add
	add = f.check("go test")
	add.Provenance = models.ProvenanceAntra
	cases["a check claiming Antra provenance"] = add
	add = f.check("go test")
	add.Kind, add.Provenance = models.EvidenceCI, models.ProvenanceAgent
	cases["CI claiming agent provenance"] = add
	add = f.check("go test")
	add.Kind = "VIDEO"
	cases["an unknown kind"] = add
	add = f.check("go test")
	add.Summary = "bad \xff text"
	cases["a command that is not UTF-8"] = add
	for name, add := range cases {
		_, err := f.service.AddEvidence(ctx, add)
		invalid(t, name, err)
	}
	if listed, _ := f.service.Evidence(ctx, f.plan.ID, api.EvidenceFilter{}); len(listed) != 0 {
		t.Fatalf("refused records were stored: %+v", listed)
	}
}

func TestAddEvidenceChecksImagesByTheirFirstBytes(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	for name, image := range map[string][]byte{"image/png": pngImg, "image/jpeg": jpgImg} {
		add := f.check("A screen")
		add.Kind, add.Detail, add.Image = models.EvidenceScreenshot, models.EvidenceDetail{Scenario: "login"}, image
		item, err := f.service.AddEvidence(ctx, add)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if item.ImageMime != name || item.ImageSHA256 == "" || !item.HasImage || item.Detail.Scenario != "login" || len(item.Image) != len(image) {
			t.Fatalf("%s: item = %+v", name, item)
		}
	}
}

func TestAddEvidenceRefusesAForeignRepositoryAndACommitOfAnotherRepository(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	add := f.check("go test")
	add.Repository = "solo"
	_, err := f.service.AddEvidence(ctx, add)
	invalid(t, "a repository of another project", err)
	add = f.check("go test")
	add.Repository = "web" // webSHA is web's commit; apiSHA is not
	_, err = f.service.AddEvidence(ctx, add)
	invalid(t, "a commit of another repository", err)
	add = f.check("go test")
	add.CommitSHA = strings.Repeat("c", 40)
	_, err = f.service.AddEvidence(ctx, add)
	invalid(t, "a commit nobody has", err)
	add = f.check("go test")
	add.Repository = ""
	_, err = f.service.AddEvidence(ctx, add)
	invalid(t, "no repository in a two-repository project", err)
	if err != nil && !strings.Contains(err.Error(), "api, web") {
		t.Errorf("the refusal does not name the repositories: %v", err)
	}
	f.git.fail = errors.New("git is broken")
	_, err = f.service.AddEvidence(ctx, f.check("go test"))
	invalid(t, "git failing", err)
	f.git.fail = context.Canceled
	if _, err = f.service.AddEvidence(ctx, f.check("go test")); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled check = %v, want context.Canceled", err)
	}
}

func TestAddEvidenceNamesTheOnlyRepositoryOfASingleRepositoryProject(t *testing.T) {
	f := newEvidenceFixture(t)
	add := f.check("go test")
	add.PlanID, add.Repository = f.foreign.ID, ""
	item, err := f.service.AddEvidence(context.Background(), add)
	if err != nil || item.Repository != "solo" {
		t.Fatalf("item = %+v, %v", item, err)
	}
}

func TestAddEvidenceNeedsAPlan(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	decision := f.document(t, f.project, models.DocumentTypeDecision)
	add := f.check("go test")
	add.PlanID = decision.ID
	_, err := f.service.AddEvidence(ctx, add)
	invalid(t, "evidence on a decision", err)
	add.PlanID = 9999
	if _, err := f.service.AddEvidence(ctx, add); !errors.Is(err, erp.NotFound) {
		t.Errorf("evidence on a missing plan = %v, want not found", err)
	}
	if _, err := f.service.EvidenceItem(ctx, f.plan.ID, "EV-7"); !errors.Is(err, erp.NotFound) {
		t.Errorf("a missing record = %v, want not found", err)
	}
	for _, key := range []string{"", "EV-", "EV-x", "EV-0", "-3"} {
		_, err := f.service.EvidenceItem(ctx, f.plan.ID, key)
		invalid(t, "key "+key, err)
	}
	_, err = f.service.Evidence(ctx, f.plan.ID, api.EvidenceFilter{Kind: "VIDEO"})
	invalid(t, "a filter on an unknown kind", err)
}
