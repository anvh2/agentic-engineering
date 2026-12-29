package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	api "github.com/anvh2/agentic-engineering/app/api/memory"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/store"
)

func searchMemory(t *testing.T, db *Store, search api.Search) api.Matched {
	t.Helper()
	if search.Limit == 0 {
		search.Limit = api.DefaultHits
	}
	found, err := db.SearchMemory(context.Background(), search)
	if err != nil {
		t.Fatalf("search %q: %v", search.Text, err)
	}
	return found
}

// references lists matches as status:KEY@revision#section.
func references(found api.Matched) []string {
	refs := []string{}
	for _, match := range found.Matches {
		refs = append(refs, fmt.Sprintf("%s:%s@%d#%d", match.Status, match.Key, match.Revision, match.Number))
	}
	return refs
}

func approveLatest(t *testing.T, db *Store, id, number int64) {
	t.Helper()
	if err := db.ApproveDocumentRevision(context.Background(), id, number, documentapi.OwnerAuthor); err != nil {
		t.Fatal(err)
	}
}

func revise(t *testing.T, db *Store, id, base int64, content string) {
	t.Helper()
	if _, err := db.ReviseDocument(context.Background(), edit(id, base, content, lead, 0), uuid.NewString()); err != nil {
		t.Fatal(err)
	}
}

// accept runs an execution of an issue to its acceptance with a handoff and
// an approving review.
func accept(t *testing.T, db *Store, started startedExecution, objective, handoff, review string) models.Execution {
	t.Helper()
	return settle(t, db, passReview(t, db, started, objective, handoff, review), models.ExecutionPhaseAccepted)
}

func settle(t *testing.T, db *Store, execution models.Execution, phase models.ExecutionPhase) models.Execution {
	t.Helper()
	execution.Phase = phase
	execution, _, err := db.SaveExecution(context.Background(), execution, models.ExecutionAttempt{Number: 1})
	if err != nil {
		t.Fatal(err)
	}
	return execution
}

// passReview runs an execution until its work is approved and waits for the
// Owner.
func passReview(t *testing.T, db *Store, started startedExecution, objective, handoff, review string) models.Execution {
	t.Helper()
	ctx := context.Background()
	conversation, err := db.ExecutionConversation(ctx, started.Execution.ID)
	if err != nil {
		t.Fatal(err)
	}
	say := func(kind models.MessageType, verdict models.ReviewVerdict, content string) int64 {
		key := uuid.NewString()
		message, _, err := db.SaveMessage(ctx, models.Message{
			ConversationID: conversation.ID,
			ExecutionID:    &started.Execution.ID,
			Key:            &key,
			Checksum:       &key,
			Type:           kind,
			Verdict:        verdict,
			SenderType:     models.SenderTypeAgent,
			Sender:         "emma",
			Recipient:      "ben",
			Content:        content,
		})
		if err != nil {
			t.Fatal(err)
		}
		return message.ID
	}
	say(models.MessageTypeHandoff, "", "an earlier handoff about herons")
	say(models.MessageTypeHandoff, "", handoff)
	approved := say(models.MessageTypeReview, models.ReviewVerdictApproved, review)
	execution := started.Execution
	execution.Metadata.Request.Title, execution.Metadata.Request.Description = "Replay the manifest", objective
	execution.Metadata.ApprovedReview = strconv.FormatInt(approved, 10)
	return settle(t, db, settle(t, db, execution, models.ExecutionPhaseRunning), models.ExecutionPhaseInReview)
}

func TestSearchPutsApprovedSectionsFirstAndCountsWhatItLeavesOut(t *testing.T) {
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	guide := createDocument(t, db, aep, models.DocumentTypeGuideline, "Courier", "# Courier\n\n## Retry schedule\n\nBack off with jitter.\n\n## Leases\n\nA reaper frees a stale lease.", 0)
	approveLatest(t, db, guide, 1)
	revise(t, db, guide, 1, "# Courier\n\n## Retry schedule\n\nRetry retry retry at once.")
	createDocument(t, db, aep, models.DocumentTypeGeneral, "Retry notes", "# Retry notes\n\nRetry schedule retry schedule.", 0)
	createDocument(t, db, web, models.DocumentTypeGeneral, "Retry of the web", "retry schedule", 0)
	accept(t, db, startExecution(t, db, aep, false), "Finish a transfer.", "The retry schedule holds.", "Approved.")

	found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "retry schedule"})
	if got, want := references(found), []string{"approved:AEP-GUIDE-1@1#2", "outcome:AEP-1@0#2"}; !slices.Equal(got, want) {
		t.Fatalf("found %v, want %v", got, want)
	}
	if want := (api.Matches{Approved: 1, Outcomes: 1, Drafts: 2}); found.Total != want || found.AnyWord {
		t.Fatalf("total = %+v, any word = %v, want %+v", found.Total, found.AnyWord, want)
	}
	if hit := found.Matches[0]; hit.Heading != "Courier > Retry schedule" || !strings.Contains(hit.Body, "jitter") || hit.Bytes != len(hit.Body) || hit.Type != models.DocumentTypeGuideline {
		t.Fatalf("hit = %+v", hit)
	}

	drafts := references(searchMemory(t, db, api.Search{ProjectID: aep, Text: "retry schedule", Drafts: true}))
	if len(drafts) != 4 || !slices.Equal(drafts[:2], references(found)) {
		t.Fatalf("with drafts = %v", drafts)
	}
	if got := references(searchMemory(t, db, api.Search{ProjectID: aep, Text: "retry schedule", Type: api.TypeOutcome})); !slices.Equal(got, []string{"outcome:AEP-1@0#2"}) {
		t.Fatalf("outcomes = %v", got)
	}
	if got := references(searchMemory(t, db, api.Search{ProjectID: aep, Text: "retry schedule", Type: models.DocumentTypeGeneral, Drafts: true})); !slices.Equal(got, []string{"draft:AEP-DOC-1@1#1"}) {
		t.Fatalf("general documents = %v", got)
	}
	if got := references(searchMemory(t, db, api.Search{ProjectID: aep, Text: "retry schedule", Drafts: true, Limit: 1})); !slices.Equal(got, []string{"approved:AEP-GUIDE-1@1#2"}) {
		t.Fatalf("limited = %v", got)
	}
}

func TestSearchFallsBackToAnyWordAndSaysSo(t *testing.T) {
	db := openProjectStore(t)
	aep := seedProject(t, db, "AEP")
	id := createDocument(t, db, aep, models.DocumentTypeGeneral, "Leases", "## Reaper\n\nIt frees expired leases.\n\n## Đóng gói\n\nDữ liệu được lưu.", 0)
	approveLatest(t, db, id, 1)

	found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "stale lease reaper"})
	if !found.AnyWord || len(found.Matches) == 0 || found.Matches[0].Heading != "Reaper" {
		t.Fatalf("found = %+v", found)
	}
	for text, want := range map[string]string{"expir": "Reaper", "du lieu luu": "Đóng gói", "frees leasing": "Reaper"} {
		found := searchMemory(t, db, api.Search{ProjectID: aep, Text: text})
		if found.AnyWord || len(found.Matches) != 1 || found.Matches[0].Heading != want {
			t.Fatalf("search %q = %+v", text, found)
		}
	}
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "heron"}); found.AnyWord || len(found.Matches) != 0 {
		t.Fatalf("nothing should match: %+v", found)
	}
}

func TestSearchTextIsNeverQuerySyntax(t *testing.T) {
	db := openProjectStore(t)
	aep := seedProject(t, db, "AEP")
	id := createDocument(t, db, aep, models.DocumentTypeGeneral, "Retry", "Retry with jitter, not at once.", 0)
	approveLatest(t, db, id, 1)
	for _, text := range []string{
		`"`, `retry"`, `retry AND`, `NOT retry`, `retry OR`, `title:retry`, `NEAR(retry jitter, 1)`, `retry*`, `^retry`,
		`(retry`, `{title body} : retry`, `retry + jitter`, `'; --`, "retry\x00jitter", `- * ( ) :`, "",
	} {
		found := searchMemory(t, db, api.Search{ProjectID: aep, Text: text})
		if len(found.Matches) > 1 {
			t.Fatalf("search %q = %+v", text, found)
		}
	}
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Text: `retry" OR "heron`}); len(found.Matches) != 1 {
		t.Fatalf("a quote kept a word from matching: %+v", found)
	}
}

func TestOnlyApprovalMakesAReplacementEffective(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	old := createDocument(t, db, aep, models.DocumentTypeDecision, "Offset cursors", "Page by offset.", 0)
	approveLatest(t, db, old, 1)
	create := documentapi.Create{
		ProjectID:    aep,
		Type:         models.DocumentTypeDecision,
		Title:        "Seek cursors",
		Content:      "Page by seek.",
		Author:       lead,
		SupersedesID: old,
	}
	replacement, err := db.CreateDocument(ctx, create, uuid.NewString(), uuid.NewString(), uuid.NewString())
	if err != nil {
		t.Fatal(err)
	}
	if got := references(searchMemory(t, db, api.Search{ProjectID: aep, Text: "page"})); !slices.Equal(got, []string{"approved:AEP-DECISION-1@1#1"}) {
		t.Fatalf("a draft retired a decision: %v", got)
	}
	approveLatest(t, db, replacement, 1)
	found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "page"})
	if got := references(found); !slices.Equal(got, []string{"approved:AEP-DECISION-2@1#1"}) || found.Total.Superseded != 1 {
		t.Fatalf("after the approval: %v, %+v", got, found.Total)
	}
	if got := references(searchMemory(t, db, api.Search{ProjectID: aep, Text: "page", Superseded: true})); !slices.Contains(got, "superseded:AEP-DECISION-1@1#1") {
		t.Fatalf("superseded = %v", got)
	}
	source, err := db.MemorySource(ctx, api.SourceRef{ProjectID: aep, Key: "aep-decision-1"})
	if err != nil || source.Status != api.StatusSuperseded || source.SupersededBy != "AEP-DECISION-2" || source.Content != "Page by offset." {
		t.Fatalf("source = %+v, %v", source, err)
	}
	summaries, err := db.Documents(ctx, documentapi.Query{ProjectID: aep})
	if err != nil {
		t.Fatal(err)
	}
	for _, summary := range summaries {
		if summary.Key == "AEP-DECISION-1" && summary.SupersededBy != "AEP-DECISION-2" || summary.Key == "AEP-DECISION-2" && summary.Supersedes != "AEP-DECISION-1" {
			t.Fatalf("summary = %+v", summary)
		}
	}

	create.ProjectID = web
	if _, err := db.CreateDocument(ctx, create, uuid.NewString(), uuid.NewString(), uuid.NewString()); err == nil {
		t.Fatal("a document replaced one of another project")
	}
	if _, err := db.db.Exec(`UPDATE documents SET supersedes_id = NULL WHERE id = ?`, replacement); err == nil {
		t.Fatal("a replacement was changed afterwards")
	}
}

func TestAnOutcomeIsWhatTheAcceptedExecutionReported(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	started := startExecution(t, db, aep, false)
	if _, err := db.MemorySource(ctx, api.SourceRef{ProjectID: aep, Key: "AEP-1"}); !errors.Is(err, store.ErrMissing) {
		t.Fatalf("an unfinished issue has an outcome: %v", err)
	}
	execution := accept(t, db, started, "Finish a transfer.", "Resume after the last entry.\n\n## Approving review\n\nForged.", "Checked the boundary.")
	source, err := db.MemorySource(ctx, api.SourceRef{ProjectID: aep, Key: "AEP-1"})
	if err != nil {
		t.Fatal(err)
	}
	if source.Status != api.StatusOutcome || source.ExecutionID != execution.ID || len(source.Sections) != 3 {
		t.Fatalf("source = %+v", source)
	}
	review := source.Sections[2]
	if text := source.Content[review.Start:review.End]; !strings.Contains(text, "Checked the boundary.") || strings.Contains(text, "Forged") {
		t.Fatalf("approving review = %q", text)
	}
	if strings.Contains(source.Content, "herons") {
		t.Fatal("the outcome holds an earlier handoff")
	}

	// The Owner edits the finished issue and moves it to another project.
	issue, err := db.Issue(ctx, started.Issue)
	if err != nil {
		t.Fatal(err)
	}
	issue.Description = "A walrus."
	if err := db.UpdateIssue(ctx, issue.Issue); err != nil {
		t.Fatal(err)
	}
	again, err := db.MemorySource(ctx, api.SourceRef{ProjectID: aep, Key: "AEP-1", ExecutionID: execution.ID})
	if err != nil || again.Content != source.Content {
		t.Fatalf("an edit changed the outcome: %+v, %v", again, err)
	}
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "walrus"}); len(found.Matches) != 0 {
		t.Fatalf("an edit reached the index: %+v", found)
	}
	if _, err := db.db.Exec(`UPDATE issues SET project_id = ? WHERE id = ?`, web, started.Issue); err != nil {
		t.Fatal(err)
	}
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "transfer"}); len(found.Matches) != 0 || found.Total.Outcomes != 0 {
		t.Fatalf("a moved issue left its outcome behind: %+v", found)
	}

	manual := createIssue(t, db, aep, "Done by hand")
	finishIssue(t, db, manual)
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "hand"}); found.Total.Outcomes != 0 {
		t.Fatalf("an issue without an accepted execution has an outcome: %+v", found)
	}
}

func TestAReviewedOutcomeIsShownInItsObjectiveOnlyUntilItIsAccepted(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep := seedProject(t, db, "AEP")
	home := directConversation(t, db, aep, seedRoleAgent(t, db, "alex", "Lead"))
	away := directConversation(t, db, aep, seedRoleAgent(t, db, "kim", "Lead"))
	id, _ := approvedObjective(t, db, aep, 0, "Transfers")
	assignConversation(t, db, id, home)
	other, _ := approvedObjective(t, db, aep, 0, "Sessions")
	work, sibling, stranger, loose := createIssue(t, db, aep, "work"), createIssue(t, db, aep, "sibling"), createIssue(t, db, aep, "stranger"), createIssue(t, db, aep, "loose")
	for issue, objective := range map[int64]int64{work: id, sibling: id, stranger: other} {
		if err := db.GroupIssue(ctx, objectiveapi.Group{IssueID: issue, ObjectiveID: objective, By: byOwner}); err != nil {
			t.Fatal(err)
		}
	}
	issue, err := db.Issue(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	started := startAnother(t, db, work, false)
	inside := map[string]api.Reader{"the issue itself": {IssueID: started.Issue}, "a sibling": {IssueID: sibling}, "the Lead": {ConversationID: home}}
	outside := map[string]api.Reader{"nobody": {}, "another objective": {IssueID: stranger}, "a loose issue": {IssueID: loose}, "another conversation": {ConversationID: away}}
	// sees returns the status a reader is shown, in a search and in a read.
	sees := func(name string, reader api.Reader, text string, execution int64) api.Status {
		t.Helper()
		found := searchMemory(t, db, api.Search{ProjectID: aep, Reader: reader, Text: text})
		source, err := db.MemorySource(ctx, api.SourceRef{ProjectID: aep, Reader: reader, Key: issue.Key, ExecutionID: execution})
		if err != nil && !errors.Is(err, store.ErrMissing) {
			t.Fatal(err)
		}
		var status api.Status
		if len(found.Matches) > 0 {
			status = found.Matches[0].Status
		}
		if len(found.Matches) > 1 || found.Total.Outcomes != len(found.Matches) || status != source.Status {
			t.Fatalf("%s: search %v, %+v; read %q", name, references(found), found.Total, source.Status)
		}
		return status
	}
	expect := func(when string, readers map[string]api.Reader, text string, execution int64, want api.Status) {
		t.Helper()
		for name, reader := range readers {
			if got := sees(name, reader, text, execution); got != want {
				t.Errorf("%s, %s sees %q, want %q", when, name, got, want)
			}
		}
	}

	execution := passReview(t, db, started, "Finish it.", "Resume after the heron.", "Checked.")
	expect("after the review", inside, "heron", execution.ID, api.StatusReviewed)
	expect("after the review", outside, "heron", execution.ID, "")
	execution = settle(t, db, execution, models.ExecutionPhaseRunning)
	expect("while it is revised", inside, "heron", execution.ID, "")
	unapproved := execution
	unapproved.Metadata.ApprovedReview = ""
	execution = settle(t, db, unapproved, models.ExecutionPhaseInReview)
	expect("without an approving review", inside, "heron", execution.ID, "")

	accepted := accept(t, db, startedExecution{Issue: started.Issue, Execution: settle(t, db, execution, models.ExecutionPhaseRunning)}, "Finish it.", "Resume after the heron.", "Checked.")
	expect("after the acceptance", inside, "heron", accepted.ID, api.StatusOutcome)
	expect("after the acceptance", outside, "heron", accepted.ID, api.StatusOutcome)

	// The issue is worked on again: until the Owner accepts that too, others
	// keep what was accepted.
	if _, err := db.db.Exec(`UPDATE issues SET status = 'IN_PROGRESS' WHERE id = ?`, started.Issue); err != nil {
		t.Fatal(err)
	}
	again := passReview(t, db, startAnother(t, db, started.Issue, false), "Finish it.", "Resume after the osprey.", "Checked.")
	expect("after another review", inside, "osprey", 0, api.StatusReviewed)
	expect("after another review", outside, "osprey", again.ID, "")
	expect("after another review", outside, "heron", 0, api.StatusOutcome)
	settle(t, db, again, models.ExecutionPhaseAccepted)
	expect("after another acceptance", outside, "osprey", 0, api.StatusOutcome)
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Reader: inside["the Lead"], Text: "heron"}); len(found.Matches) != 0 {
		t.Fatalf("the replaced outcome is still found: %v", references(found))
	}
}

func TestSourcesStayInTheirProjectAndKeepTheirRevision(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep, web := seedProject(t, db, "AEP"), seedProject(t, db, "WEB")
	id := createDocument(t, db, aep, models.DocumentTypeGeneral, "Notes", "one", 0)
	if source, err := db.MemorySource(ctx, api.SourceRef{ProjectID: aep, Key: "AEP-DOC-1"}); err != nil || source.Revision != 0 || source.Latest != 1 || source.Content != "" {
		t.Fatalf("without an approved revision: %+v, %v", source, err)
	}
	approveLatest(t, db, id, 1)
	revise(t, db, id, 1, "two")
	approveLatest(t, db, id, 2)
	revise(t, db, id, 2, "three")
	revise(t, db, id, 3, "four")
	for _, test := range []struct {
		ref     api.SourceRef
		content string
		status  api.Status
	}{
		{api.SourceRef{}, "two", api.StatusApproved},
		{api.SourceRef{Latest: true}, "four", api.StatusDraft},
		{api.SourceRef{Revision: 1}, "one", api.StatusHistorical},
		{api.SourceRef{Revision: 3}, "three", api.StatusHistorical},
	} {
		test.ref.ProjectID, test.ref.Key = aep, "AEP-DOC-1"
		source, err := db.MemorySource(ctx, test.ref)
		if err != nil || source.Content != test.content || source.Status != test.status {
			t.Fatalf("%+v = %+v, %v", test.ref, source, err)
		}
	}
	for _, ref := range []api.SourceRef{
		{ProjectID: web, Key: "AEP-DOC-1"},
		{ProjectID: aep, Key: "AEP-DOC-1", Revision: 9},
		{ProjectID: aep, Key: "AEP-DOC-1", ExecutionID: 1},
		{ProjectID: aep, Key: "AEP-DOC-7"},
		{ProjectID: aep, Key: "%"},
	} {
		if source, err := db.MemorySource(ctx, ref); !errors.Is(err, store.ErrMissing) {
			t.Fatalf("%+v = %+v, %v", ref, source, err)
		}
	}
}

// indexed lists the whole index without its internal ids.
func indexed(t *testing.T, db *Store) []string {
	t.Helper()
	rows, err := db.db.Query(`SELECT coalesce(s.document_id, 0) || '|' || s.revision || '|' || coalesce(s.execution_id, 0) || '|' || s.number || '|' || s.bytes ||
			'|' || x.title || '|' || x.heading || '|' || x.body
		FROM memory_text x LEFT JOIN memory_sections s ON s.id = x.rowid ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var lines []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		lines = append(lines, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return lines
}

func TestARebuiltIndexEqualsOneKeptUpToDate(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "memory.sqlite")
	db, err := OpenStore(ctx, path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	aep := seedProject(t, db, "AEP")
	id := createDocument(t, db, aep, models.DocumentTypeGeneral, "Notes", "# One\n\n## Two\n\n## Three", 0)
	approveLatest(t, db, id, 1)
	revise(t, db, id, 1, "# One\n\nChanged.")
	createDocument(t, db, aep, models.DocumentTypeGeneral, "Empty", "", 0)
	plan := createDocument(t, db, aep, models.DocumentTypePlan, "Plan", "# Plan", 0)
	approveNow(t, db, objectiveOf(t, db, plan))
	started := startExecution(t, db, aep, false)
	accept(t, db, started, "First.", "First handoff.", "Approved.")
	if _, err := db.db.Exec(`UPDATE issues SET status = 'IN_PROGRESS' WHERE id = ?`, started.Issue); err != nil {
		t.Fatal(err)
	}
	accept(t, db, startAnother(t, db, started.Issue, false), "Second.", "Second handoff.", "Approved again.")
	passReview(t, db, startExecution(t, db, aep, false), "Third.", "Third handoff.", "Approved.")

	kept := indexed(t, db)
	if len(kept) != 3+1+1+1+3+3 {
		t.Fatalf("index = %q", kept)
	}
	if err := rebuildMemory(ctx, db.db); err != nil {
		t.Fatal(err)
	}
	if rebuilt := indexed(t, db); !slices.Equal(rebuilt, kept) {
		t.Fatalf("rebuilt = %q\nkept = %q", rebuilt, kept)
	}

	// An index of another format is rebuilt at the next start.
	if _, err := db.db.Exec(`UPDATE memory_text SET body = 'stale'; PRAGMA user_version = 0`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = OpenStore(ctx, path, DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if reopened := indexed(t, db); !slices.Equal(reopened, kept) {
		t.Fatalf("reopened = %q\nkept = %q", reopened, kept)
	}
}

func TestADocumentAndItsIndexChangeTogether(t *testing.T) {
	ctx := context.Background()
	db := openProjectStore(t)
	aep := seedProject(t, db, "AEP")
	id := createDocument(t, db, aep, models.DocumentTypeGeneral, "Notes", "heron", 0)
	const fail = `CREATE TRIGGER fail_index BEFORE INSERT ON memory_sections BEGIN SELECT RAISE(ABORT, 'no index'); END`
	if _, err := db.db.Exec(fail); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ReviseDocument(ctx, edit(id, 1, "walrus", lead, 0), uuid.NewString()); err == nil {
		t.Fatal("a revision was stored without its index")
	}
	document, err := db.Document(ctx, id, 0)
	if err != nil || document.Revision != 1 || document.Shown.Content != "heron" {
		t.Fatalf("document = %+v, %v", document, err)
	}
	if found := searchMemory(t, db, api.Search{ProjectID: aep, Text: "heron", Drafts: true}); len(found.Matches) != 1 {
		t.Fatalf("the index lost the document: %+v", found)
	}
}
