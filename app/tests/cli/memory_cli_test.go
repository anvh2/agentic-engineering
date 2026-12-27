package cli_test

import (
	"context"
	"strings"
	"testing"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/handler/cli"
	"github.com/anvh2/agentic-engineering/app/tests/helpers/execfixture"
)

// An agent's draft never retires or hides a decision; the Owner's approval
// does. The same database, services and socket as the application's.
func TestAnAgentFindsWhatTheOwnerApproved(t *testing.T) {
	ctx := context.Background()
	f := execfixture.New(t, execfixture.Options{})
	rig := &objectiveRig{f: f}
	rig.open(t)
	t.Cleanup(func() { rig.close(t) })
	lead := rig.lead(t)

	write := func(write cli.DocumentWrite) cli.DocumentView {
		t.Helper()
		result, err := lead.CreateDocument(ctx, write)
		if err != nil {
			t.Fatal(err)
		}
		return result.Document
	}
	approve := func(id, revision int64) {
		t.Helper()
		if err := f.DB.ApproveDocumentRevision(ctx, id, revision, documentapi.OwnerAuthor); err != nil {
			t.Fatal(err)
		}
	}
	search := func(approvedOnly bool) cli.DocumentListResult {
		t.Helper()
		result, err := lead.SearchDocuments(ctx, "", "", "page deliveries", 0, approvedOnly, false)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}

	offset := write(cli.DocumentWrite{Type: "decision", Title: "Offset cursors", Content: "# Offset cursors\n\n## Paging\n\nPage deliveries by offset.\n\n## Risks\n\nShifts."})
	approve(offset.ID, 1)
	seek := write(cli.DocumentWrite{Type: "decision", Title: "Seek cursors", Content: "## Paging\n\nPage deliveries by seek.", Supersedes: offset.Key})
	if found := search(false).Sections; len(found.Approved) != 1 || found.Approved[0].Ref != offset.Key+"@r1#2" || len(found.Drafts) != 1 || found.Drafts[0].Ref != seek.Key+"@r1#1" {
		t.Fatalf("before the approval = %+v", found)
	}
	if found := search(true).Sections; len(found.Drafts) != 0 || found.Matches.Drafts != 1 {
		t.Fatalf("approved only = %+v", found)
	}
	approve(seek.ID, 1)
	result := search(false)
	if found := result.Sections; len(found.Approved) != 1 || found.Approved[0].Ref != seek.Key+"@r1#1" || found.Matches.Superseded != 1 {
		t.Fatalf("after the approval = %+v", found)
	}
	if len(result.Documents) != 1 || result.Documents[0].Supersedes != offset.Key {
		t.Fatalf("documents = %+v", result.Documents)
	}
	section, err := lead.ReadMemory(ctx, offset.Key+"@r1#2", 0, false, false)
	if err != nil || !strings.Contains(section.Text.Content, "by offset") || strings.Contains(section.Text.Content, "Shifts") || section.Text.SupersededBy != seek.Key {
		t.Fatalf("section = %+v, %v", section, err)
	}
	if _, err := lead.CreateDocument(ctx, cli.DocumentWrite{Title: "Nothing", Supersedes: "AEP-DECISION-9"}); err == nil {
		t.Fatal("a document replaced one that does not exist")
	}
}
