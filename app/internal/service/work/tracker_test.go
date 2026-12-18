package work

import (
	"context"
	"errors"
	"testing"

	api "github.com/anvh2/agentic-engineering/app/api/work"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

type sampleTracker struct {
	remote api.RemoteIssue
	writes int
}

func (p *sampleTracker) Read(context.Context, string, string) (api.RemoteIssue, error) {
	return p.remote, nil
}

func (p *sampleTracker) Transitions(context.Context, string) ([]api.Transition, error) {
	return nil, nil
}

func (p *sampleTracker) Publish(_ context.Context, _ api.SyncRequest, _ api.RemoteIssue, issue models.Issue) error {
	p.writes++
	p.remote.Title = issue.Title
	return nil
}

func TestTrackerImportAndConflicts(t *testing.T) {
	ctx := context.Background()
	board, db, guards, project := newService(t)
	s := board.(*service)
	tr := &sampleTracker{remote: api.RemoteIssue{
		Reference: "org/repo#7",
		Identity:  "github:15",
		Title:     "Imported",
		Revision:  "r1",
		Priority:  "MEDIUM",
		Category:  "DONE",
	}}
	req := api.SyncRequest{
		Action:    "import",
		ProjectID: project,
		Provider:  "GitHub",
		Reference: tr.remote.Reference,
		Revision:  "r1",
	}
	created, err := s.syncIssue(ctx, tr, req)
	if err != nil || created.IssueID == 0 {
		t.Fatal(created, err)
	}
	next, err := s.syncIssue(ctx, tr, req)
	if err != nil || next.IssueID != created.IssueID {
		t.Fatal("duplicate import", next, err)
	}
	got, err := db.Issue(ctx, created.IssueID)
	if err != nil || got.Status != models.IssueStatusBacklog || got.AssigneeID != nil || got.Activities[0].Metadata.SourceID != tr.remote.Identity {
		t.Fatal(got, err)
	}
	req.IssueID, req.Version = got.ID, got.Version
	tr.remote.Title, tr.remote.Revision = "Changed", "r2"
	req.Action = "push"
	if _, err := s.syncIssue(ctx, tr, req); err == nil || tr.writes != 0 {
		t.Fatal("stale remote write")
	}
	req.Revision, req.Action = "r2", "pull"
	guards.refuse = errors.New("running")
	if _, err := s.syncIssue(ctx, tr, req); err == nil {
		t.Fatal("edited an active issue")
	}
	guards.refuse = nil
	if _, err := s.syncIssue(ctx, tr, req); err != nil {
		t.Fatal(err)
	}
	req.Action = "push"
	if _, err := s.syncIssue(ctx, tr, req); err == nil || tr.writes != 0 {
		t.Fatal("stale local write")
	}
	req.Version++
	req.ProjectID++
	if _, err := s.syncIssue(ctx, tr, req); err == nil || tr.writes != 0 {
		t.Fatal("cross-project write")
	}
	req.ProjectID--
	if _, err := s.syncIssue(ctx, tr, req); err != nil || tr.writes != 1 {
		t.Fatal("publish", err)
	}
}
