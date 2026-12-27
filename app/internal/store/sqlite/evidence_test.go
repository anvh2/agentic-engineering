package sqlite

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	projectapi "github.com/anvh2/agentic-engineering/app/api/project"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

var pngBytes = []byte("\x89PNG\r\n\x1a\nrest")

// evidenceFixture is a project with two repositories and a plan.
type evidenceFixture struct {
	db           *Store
	project      int64
	plan         int64
	repositories map[string]int64
}

func newEvidenceFixture(t *testing.T) evidenceFixture {
	t.Helper()
	ctx := context.Background()
	db := openProjectStore(t)
	project, err := db.SaveProject(ctx, projectapi.Project{
		Project:      models.Project{Name: "Antra", Key: "AEP", DeliveryPolicy: models.DeliveryPolicyKeepIsolated},
		Repositories: []models.Repository{{Name: "api", LocalPath: "/work/api"}, {Name: "web", LocalPath: "/work/web"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := db.Project(ctx, project)
	if err != nil {
		t.Fatal(err)
	}
	fixture := evidenceFixture{db: db, project: project, repositories: map[string]int64{}}
	for _, repository := range saved.Repositories {
		fixture.repositories[repository.Name] = repository.ID
	}
	fixture.plan = createDocument(t, db, project, models.DocumentTypePlan, "Retry", "# Retry", 0)
	return fixture
}

func (f evidenceFixture) record(kind models.EvidenceKind, repository string, sha string, summary string) api.EvidenceRecord {
	record := api.EvidenceRecord{
		AddEvidence: api.AddEvidence{
			PlanID:     f.plan,
			Kind:       kind,
			Provenance: models.ProvenanceAgent,
			RecordedBy: "emma",
			Role:       "Developer",
			Repository: repository,
			CommitSHA:  sha,
			Summary:    summary,
		},
		ProjectID: f.project, RepositoryID: f.repositories[repository],
	}
	if kind == models.EvidenceScreenshot {
		record.Image, record.ImageMime, record.ImageSHA256 = pngBytes, "image/png", "digest"
	}
	return record
}

func (f evidenceFixture) add(t *testing.T, record api.EvidenceRecord) api.Evidence {
	t.Helper()
	item, err := f.db.AddEvidence(context.Background(), record, uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func TestAddEvidenceNumbersEachPlanFromOneAndReadsBackWhatWasWritten(t *testing.T) {
	f := newEvidenceFixture(t)
	other := createDocument(t, f.db, f.project, models.DocumentTypePlan, "Second", "# Second", 0)
	sha := strings.Repeat("a", 40)
	exit := 0
	record := f.record(models.EvidenceCheck, "api", sha, "go test ./...")
	record.Detail, record.Output, record.Dirty = models.EvidenceDetail{ExitCode: &exit, DurationMS: 4200}, "ok", true
	first := f.add(t, record)
	if first.Key != "EV-1" || first.Plan != "AEP-PLAN-1" || first.Repository != "api" || !first.Dirty || first.Detail.DurationMS != 4200 ||
		first.Detail.ExitCode == nil || *first.Detail.ExitCode != 0 || first.Output != "ok" || first.HasImage || first.RecordedBy != "emma" || first.Role != "Developer" {
		t.Fatalf("first = %+v", first)
	}
	if second := f.add(t, f.record(models.EvidenceNote, "", "", "looks fine")); second.Key != "EV-2" || second.RepositoryID != nil || second.Repository != "" {
		t.Fatalf("second = %+v", second)
	}
	record = f.record(models.EvidenceNote, "", "", "other plan")
	record.PlanID = other
	if item := f.add(t, record); item.Key != "EV-1" || item.Plan != "AEP-PLAN-2" {
		t.Fatalf("a second plan numbers on its own: %+v", item)
	}
}

func TestEvidenceNumbersStayUniqueUnderConcurrentWriters(t *testing.T) {
	f := newEvidenceFixture(t)
	const writers = 12
	var wg sync.WaitGroup
	numbers := make(chan int64, writers)
	errs := make(chan error, writers)
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			item, err := f.db.AddEvidence(context.Background(), f.record(models.EvidenceNote, "", "", "note "+string(rune('a'+i))), uuid.NewString())
			if err != nil {
				errs <- err
				return
			}
			numbers <- item.Number
		}()
	}
	wg.Wait()
	close(numbers)
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	var got []int64
	for number := range numbers {
		got = append(got, number)
	}
	slices.Sort(got)
	for i, number := range got {
		if number != int64(i+1) {
			t.Fatalf("numbers = %v, want 1..%d without gaps or repeats", got, writers)
		}
	}
}

func TestEvidenceIsAppendOnly(t *testing.T) {
	f := newEvidenceFixture(t)
	f.add(t, f.record(models.EvidenceNote, "", "", "first"))
	for _, statement := range []string{
		`UPDATE evidence SET summary = 'changed'`,
		`UPDATE evidence SET commit_sha = ''`,
		`DELETE FROM evidence`,
	} {
		if _, err := f.db.db.ExecContext(context.Background(), statement); err == nil || !strings.Contains(err.Error(), "evidence") {
			t.Errorf("%s: error = %v, want the append-only refusal", statement, err)
		}
	}
	items, err := f.db.Evidence(context.Background(), f.plan, api.EvidenceFilter{})
	if err != nil || len(items) != 1 || items[0].Summary != "first" {
		t.Fatalf("evidence = %+v, %v", items, err)
	}
}

func TestEvidenceListFiltersAndLeavesTheImageOut(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	apiSHA, webSHA := strings.Repeat("a", 40), strings.Repeat("b", 40)
	exit := 1
	check := f.record(models.EvidenceCheck, "api", apiSHA, "go test")
	check.Detail.ExitCode = &exit
	f.add(t, check)
	f.add(t, f.record(models.EvidenceScreenshot, "web", webSHA, "the board"))
	f.add(t, f.record(models.EvidenceNote, "", "", "a note"))
	for name, tc := range map[string]struct {
		filter api.EvidenceFilter
		want   []string
	}{
		"everything, oldest first": {api.EvidenceFilter{}, []string{"EV-1", "EV-2", "EV-3"}},
		"a commit":                 {api.EvidenceFilter{Commit: apiSHA}, []string{"EV-1"}},
		"a commit prefix":          {api.EvidenceFilter{Commit: "BBBB"}, []string{"EV-2"}},
		"a repository":             {api.EvidenceFilter{Repository: "WEB"}, []string{"EV-2"}},
		"a kind":                   {api.EvidenceFilter{Kind: models.EvidenceNote}, []string{"EV-3"}},
		"a commit of no record":    {api.EvidenceFilter{Commit: strings.Repeat("c", 40)}, nil},
	} {
		items, err := f.db.Evidence(ctx, f.plan, tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var keys []string
		for _, item := range items {
			keys = append(keys, item.Key)
			if len(item.Image) != 0 {
				t.Errorf("%s: %s carries image bytes in a list", name, item.Key)
			}
		}
		if !slices.Equal(keys, tc.want) {
			t.Errorf("%s: keys = %v, want %v", name, keys, tc.want)
		}
	}
	items, _ := f.db.Evidence(ctx, f.plan, api.EvidenceFilter{Kind: models.EvidenceScreenshot})
	if len(items) != 1 || !items[0].HasImage || items[0].ImageMime != "image/png" {
		t.Fatalf("screenshot listing = %+v", items)
	}
	item, err := f.db.EvidenceItem(ctx, f.plan, 2)
	if err != nil || string(item.Image) != string(pngBytes) || item.Key != "EV-2" {
		t.Fatalf("EvidenceItem = %+v, %v", item, err)
	}
	if note, err := f.db.EvidenceItem(ctx, f.plan, 3); err != nil || len(note.Image) != 0 {
		t.Fatalf("a note has no image: %+v, %v", note, err)
	}
	if _, err := f.db.EvidenceItem(ctx, f.plan, 99); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("a missing record = %v, want ErrMissing", err)
	}
}

func TestAddEvidenceRefusesAPlanOrRepositoryOfAnotherProject(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	foreign := seedProject(t, f.db, "WEB")
	foreignPlan := createDocument(t, f.db, foreign, models.DocumentTypePlan, "Foreign", "# F", 0)
	decision := createDocument(t, f.db, f.project, models.DocumentTypeDecision, "Decision", "# D", 0)
	sha := strings.Repeat("a", 40)
	exit := 0

	record := f.record(models.EvidenceNote, "", "", "note")
	record.PlanID = foreignPlan
	if _, err := f.db.AddEvidence(ctx, record, uuid.NewString()); !errors.Is(err, store.ErrMissing) {
		t.Errorf("a plan of another project: %v, want ErrMissing", err)
	}
	record.PlanID = decision
	if _, err := f.db.AddEvidence(ctx, record, uuid.NewString()); !errors.Is(err, store.ErrMissing) {
		t.Errorf("a document that is no plan: %v, want ErrMissing", err)
	}
	record = f.record(models.EvidenceCheck, "api", sha, "go test")
	record.Detail.ExitCode = &exit
	record.RepositoryID = f.repositories["api"] + 100
	if _, err := f.db.AddEvidence(ctx, record, uuid.NewString()); err == nil {
		t.Error("a repository the project does not link was accepted")
	}
	if _, err := f.db.AddEvidence(ctx, f.record(models.EvidenceCheck, "api", "", "no commit"), uuid.NewString()); err == nil {
		t.Error("a check without a commit was accepted")
	}
	if items, _ := f.db.Evidence(ctx, f.plan, api.EvidenceFilter{}); len(items) != 0 {
		t.Errorf("a refused record was stored: %+v", items)
	}
}

func TestReportsStoreTheirPlanAndSubjectAndRefuseAForeignPlan(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	foreign := seedProject(t, f.db, "WEB")
	sha := strings.Repeat("a", 40)
	report := &api.Report{PlanID: f.plan, Verdict: models.VerdictReady, Commits: []api.Commit{{Repository: "api", RepositoryID: f.repositories["api"], SHA: sha}}}
	id, err := f.db.CreateDocument(ctx, api.Create{
		ProjectID: f.project,
		Type:      models.DocumentTypeReport,
		Title:     "Report",
		Content:   "# R",
		Author:    lead,
		Report:    report,
	}, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	document, err := f.db.Document(ctx, id, 0)
	if err != nil {
		t.Fatal(err)
	}
	subject := document.Shown.Subject
	if document.Key != "AEP-REPORT-1" || document.PlanID == nil || *document.PlanID != f.plan ||
		subject.Verdict != models.VerdictReady || len(subject.Commits) != 1 || subject.Commits[0] != (models.ReportCommit{RepositoryID: f.repositories["api"], Repository: "api", SHA: sha}) {
		t.Fatalf("report = %+v", document)
	}

	// A new revision with another verdict is stored; the same one is not.
	update := api.Update{
		DocumentID: id,
		Base:       1,
		Title:      "Report",
		Content:    "# R",
		Author:     lead,
		Report:     &api.Report{PlanID: f.plan, Verdict: models.VerdictLimitations, Commits: report.Commits},
	}
	if number, err := f.db.ReviseDocument(ctx, update, uuid.NewString()); err != nil || number != 2 {
		t.Fatalf("a changed verdict = %d, %v, want revision 2", number, err)
	}
	update.Base = 2
	if number, err := f.db.ReviseDocument(ctx, update, uuid.NewString()); err != nil || number != 2 {
		t.Fatalf("the same report again = %d, %v, want revision 2", number, err)
	}
	update.Report = nil
	if number, err := f.db.ReviseDocument(ctx, update, uuid.NewString()); err != nil || number != 2 {
		t.Fatalf("an update without a report keeps the subject = %d, %v", number, err)
	}
	if latest, _ := f.db.Document(ctx, id, 0); latest.Shown.Subject.Verdict != models.VerdictLimitations {
		t.Fatalf("subject = %+v", latest.Shown.Subject)
	}

	foreignPlan := createDocument(t, f.db, foreign, models.DocumentTypePlan, "Foreign", "# F", 0)
	for name, create := range map[string]api.Create{
		"a plan of another project": {
			ProjectID: f.project,
			Type:      models.DocumentTypeReport,
			Title:     "R",
			Content:   "x",
			Author:    lead,
			Report:    &api.Report{PlanID: foreignPlan, Verdict: models.VerdictReady},
		},
		"a report without a plan": {
			ProjectID: f.project,
			Type:      models.DocumentTypeReport,
			Title:     "R",
			Content:   "x",
			Author:    lead,
		},
		"a plan on a plan": {
			ProjectID: f.project,
			Type:      models.DocumentTypePlan,
			Title:     "P",
			Content:   "x",
			Author:    lead,
			Report:    &api.Report{PlanID: f.plan},
		},
		"a report of a non-plan (own)": {
			ProjectID: f.project,
			Type:      models.DocumentTypeReport,
			Title:     "R",
			Content:   "x",
			Author:    lead,
			Report:    &api.Report{PlanID: id},
		},
	} {
		if _, err := f.db.CreateDocument(ctx, create, uuid.NewString(), uuid.NewString(), uuid.NewString()); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := f.db.db.ExecContext(ctx, `UPDATE document_revisions SET subject = '{}' WHERE document_id = ?`, id); err == nil {
		t.Error("the subject of a stored revision was changed")
	}
}
