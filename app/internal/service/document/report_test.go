package document

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

func (f *evidenceFixture) report(plan int64, verdict models.ReportVerdict, commits ...api.Commit) api.Create {
	return api.Create{ProjectID: f.project, Type: models.DocumentTypeReport, Title: "Report", Content: "# Report", Author: agentAuthor,
		Report: &api.Report{PlanID: plan, Verdict: verdict, Commits: commits}}
}

func TestCreateReportStoresPlanVerdictAndResolvedCommits(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	created, err := f.service.Create(ctx, f.report(f.plan.ID, models.VerdictLimitations,
		api.Commit{Repository: "API", SHA: apiSHA}, api.Commit{Repository: "web", SHA: webSHA}))
	if err != nil {
		t.Fatal(err)
	}
	subject := created.Shown.Subject
	if created.Type != models.DocumentTypeReport || created.Key != "AEP-REPORT-1" || created.PlanID == nil || *created.PlanID != f.plan.ID ||
		subject.Verdict != models.VerdictLimitations || len(subject.Commits) != 2 {
		t.Fatalf("report = %+v", created)
	}
	if first := subject.Commits[0]; first.Repository != "api" || first.RepositoryID == 0 || first.SHA != apiSHA {
		t.Fatalf("the repository was not resolved to its own name and id: %+v", first)
	}
	if got, err := f.service.Get(ctx, f.plan.ID, 0); err != nil || got.PlanID != nil || len(got.Shown.Subject.Commits) != 0 {
		t.Fatalf("the plan itself carries a subject: %+v, %v", got.Shown.Subject, err)
	}
}

func TestCreateReportRefusesWhatIsNotAVerifiedReport(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	decision := f.document(t, f.project, models.DocumentTypeDecision)
	good := api.Commit{Repository: "api", SHA: apiSHA}
	plain := f.report(f.plan.ID, models.VerdictReady, good)
	plain.Report = nil
	onGeneral := f.report(f.plan.ID, models.VerdictReady, good)
	onGeneral.Type = models.DocumentTypeGeneral
	onPlan := f.report(f.plan.ID, models.VerdictReady, good)
	onPlan.Type = models.DocumentTypePlan
	cases := map[string]api.Create{
		"a report without report fields":                    plain,
		"a general document with report fields":             onGeneral,
		"a plan with report fields":                         onPlan,
		"a report without a plan":                           f.report(0, models.VerdictReady, good),
		"a report of a plan of another project":             f.report(f.foreign.ID, models.VerdictReady, good),
		"a report of a document that is no plan":            f.report(decision.ID, models.VerdictReady, good),
		"a report of a missing plan":                        f.report(9999, models.VerdictReady, good),
		"a report without a verdict":                        f.report(f.plan.ID, "", good),
		"a report with an unknown verdict":                  f.report(f.plan.ID, "MAYBE", good),
		"a report without a commit":                         f.report(f.plan.ID, models.VerdictReady),
		"a report with two commits of one repository":       f.report(f.plan.ID, models.VerdictReady, good, api.Commit{Repository: "api", SHA: strings.Repeat("c", 40)}),
		"a report with the same repository in another case": f.report(f.plan.ID, models.VerdictReady, good, api.Commit{Repository: "API", SHA: apiSHA}),
		"a report with a commit of a foreign repository":    f.report(f.plan.ID, models.VerdictReady, api.Commit{Repository: "solo", SHA: apiSHA}),
		"a report with a commit that does not exist":        f.report(f.plan.ID, models.VerdictReady, api.Commit{Repository: "api", SHA: strings.Repeat("c", 40)}),
		"a report with a commit of another repository":      f.report(f.plan.ID, models.VerdictReady, api.Commit{Repository: "web", SHA: apiSHA}),
		"a report with an abbreviated commit":               f.report(f.plan.ID, models.VerdictReady, api.Commit{Repository: "api", SHA: apiSHA[:10]}),
		"a report naming no repository in a two-repository": f.report(f.plan.ID, models.VerdictReady, api.Commit{SHA: apiSHA}),
	}
	for name, create := range cases {
		_, err := f.service.Create(ctx, create)
		invalid(t, name, err)
	}
	if listed, err := f.service.List(ctx, api.Query{ProjectID: f.project, Type: models.DocumentTypeReport}); err != nil || len(listed) != 0 {
		t.Fatalf("refused reports were stored: %+v, %v", listed, err)
	}
}

func TestCreateReportInASingleRepositoryProjectMayOmitTheRepository(t *testing.T) {
	f := newEvidenceFixture(t)
	create := f.report(f.foreign.ID, models.VerdictReady, api.Commit{SHA: apiSHA})
	create.ProjectID = f.single
	created, err := f.service.Create(context.Background(), create)
	if err != nil || created.Shown.Subject.Commits[0].Repository != "solo" {
		t.Fatalf("report = %+v, %v", created.Shown.Subject, err)
	}
}

func TestUpdateReportKeepsWhatItLeavesOutAndNeverMovesThePlan(t *testing.T) {
	ctx := context.Background()
	f := newEvidenceFixture(t)
	created, err := f.service.Create(ctx, f.report(f.plan.ID, models.VerdictReady, api.Commit{Repository: "api", SHA: apiSHA}))
	if err != nil {
		t.Fatal(err)
	}
	update := api.Update{DocumentID: created.ID, Base: 1, Content: "# Report\n\nAfter review.", Author: agentAuthor, Report: &api.Report{Verdict: models.VerdictNotReady}}
	updated, err := f.service.Update(ctx, update)
	if err != nil {
		t.Fatal(err)
	}
	subject := updated.Shown.Subject
	if updated.Revision != 2 || subject.Verdict != models.VerdictNotReady || len(subject.Commits) != 1 || subject.Commits[0].SHA != apiSHA {
		t.Fatalf("updated = rev %d %+v", updated.Revision, subject)
	}
	// The earlier revision keeps its own subject.
	if first, err := f.service.Get(ctx, created.ID, 1); err != nil || first.Shown.Subject.Verdict != models.VerdictReady {
		t.Fatalf("revision 1 = %+v, %v", first.Shown.Subject, err)
	}
	// Only the verdict changed: a revision is stored even with the same Markdown.
	update = api.Update{DocumentID: created.ID, Base: 2, Content: "# Report\n\nAfter review.", Author: agentAuthor, Report: &api.Report{Verdict: models.VerdictLimitations}}
	if again, err := f.service.Update(ctx, update); err != nil || again.Revision != 3 {
		t.Fatalf("a changed verdict alone = rev %d, %v, want revision 3", again.Revision, err)
	}
	update = api.Update{DocumentID: created.ID, Base: 3, Content: "# Report\n\nAfter review.", Author: agentAuthor, Report: &api.Report{PlanID: f.plan.ID, Verdict: models.VerdictLimitations}}
	if same, err := f.service.Update(ctx, update); err != nil || same.Revision != 3 {
		t.Fatalf("the same report again = rev %d, %v, want revision 3", same.Revision, err)
	}
	other := f.document(t, f.project, models.DocumentTypePlan)
	for name, bad := range map[string]*api.Report{
		"another plan":            {PlanID: other.ID},
		"an unknown verdict":      {Verdict: "MAYBE"},
		"a duplicate repository":  {Commits: []api.Commit{{Repository: "api", SHA: apiSHA}, {Repository: "api", SHA: apiSHA}}},
		"a commit that is absent": {Commits: []api.Commit{{Repository: "web", SHA: apiSHA}}},
	} {
		_, err := f.service.Update(ctx, api.Update{DocumentID: created.ID, Base: 3, Content: "# Report\n\nAfter review.", Author: agentAuthor, Report: bad})
		invalid(t, name, err)
	}
	_, err = f.service.Update(ctx, api.Update{DocumentID: f.plan.ID, Base: 1, Content: "# Plan 2", Author: agentAuthor,
		Report: &api.Report{Verdict: models.VerdictReady}})
	invalid(t, "report fields on a plan", err)
	if _, err := f.service.Update(ctx, api.Update{DocumentID: 9999, Base: 1, Content: "x", Author: agentAuthor}); !errors.Is(err, erp.NotFound) {
		t.Errorf("an update of a missing document = %v, want not found", err)
	}
}

func TestReportTemplateIsBuiltIn(t *testing.T) {
	f := newEvidenceFixture(t)
	index := slices.IndexFunc(f.service.Templates(), func(template api.Template) bool { return template.Type == models.DocumentTypeReport })
	if index < 0 || !strings.Contains(f.service.Templates()[index].Content, "## Verdict") {
		t.Fatal("the Report type has no built-in template")
	}
}
