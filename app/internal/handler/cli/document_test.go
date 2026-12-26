package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	documentapi "github.com/anvh2/agentic-engineering/app/api/document"
	"github.com/anvh2/agentic-engineering/app/internal/models"
	"github.com/anvh2/agentic-engineering/app/internal/pkg/erp"
)

// docs is an in-memory document service: revisions append, a stale base is
// a conflict, and only an approved plan takes issues.
type docs struct {
	mu        sync.Mutex
	documents []documentapi.Document
	contents  map[int64][]string
	links     []documentapi.IssueLink
	gate      error
	states    []models.Orchestration
	// pending are the unfinished dependencies, by issue id, a start after
	// review checks.
	pending map[int64]string
	// creates and updates are the requests the service received, for tests
	// of what the CLI sent; added and evidence belong to evidence_test.go.
	creates  []documentapi.Create
	updates  []documentapi.Update
	added    []documentapi.AddEvidence
	evidence []documentapi.Evidence
	// followUps are the homes and follow-ups of plans, by document id.
	followUps map[int64]documentapi.FollowUp
}

func newDocs() *docs { return &docs{contents: map[int64][]string{}} }

func (d *docs) FollowUp(_ context.Context, id int64) (documentapi.FollowUp, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if followUp, ok := d.followUps[id]; ok {
		return followUp, nil
	}
	return documentapi.FollowUp{DocumentID: id, State: models.FollowUpsOff, Cap: 12}, nil
}

func (d *docs) List(_ context.Context, query documentapi.Query) ([]documentapi.Summary, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []documentapi.Summary
	for _, document := range d.documents {
		text := strings.ToLower(document.Title + " " + d.contents[document.ID][len(d.contents[document.ID])-1])
		if document.ProjectID == query.ProjectID && (query.Type == "" || query.Type == document.Type) && strings.Contains(text, strings.ToLower(query.Text)) {
			out = append(out, document.Summary)
		}
	}
	return out, nil
}

func (d *docs) Resolve(_ context.Context, ref string) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, document := range d.documents {
		if strings.EqualFold(document.Key, ref) || fmt.Sprint(document.ID) == ref {
			return document.ID, nil
		}
	}
	return 0, erp.NotFound
}

func (d *docs) Get(_ context.Context, id, revision int64) (documentapi.Document, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, document := range d.documents {
		if document.ID == id {
			if revision == 0 {
				revision = document.Revision
			}
			document.Shown = documentapi.Revision{Number: revision, Content: d.contents[id][revision-1]}
			for _, link := range d.links {
				if link.DocumentID == id {
					document.Issues = append(document.Issues, documentapi.Issue{ID: link.IssueID, Key: fmt.Sprintf("AEP-%d", link.IssueID)})
				}
			}
			return document, nil
		}
	}
	return documentapi.Document{}, erp.NotFound
}

func (d *docs) Create(ctx context.Context, create documentapi.Create) (documentapi.Document, error) {
	d.mu.Lock()
	id := int64(len(d.documents) + 1)
	d.creates = append(d.creates, create)
	document := documentapi.Document{Summary: documentapi.Summary{Document: models.Document{
		ID: id, Key: fmt.Sprintf("AEP-%s-%d", create.Type, id), ProjectID: create.ProjectID, Type: create.Type, Title: create.Title,
		Revision: 1, Author: create.Author.Name, Orchestration: models.OrchestrationIdle,
	}, ProjectKey: map[int64]string{1: "AEP", 2: "OTH"}[create.ProjectID]}}
	if create.Report != nil {
		plan := create.Report.PlanID
		document.PlanID = &plan
	}
	if create.ConversationID > 0 {
		conversation := create.ConversationID
		document.ConversationID = &conversation
	}
	d.documents = append(d.documents, document)
	d.contents[id] = []string{create.Content}
	d.mu.Unlock()
	return d.Get(ctx, id, 0)
}

func (d *docs) Update(ctx context.Context, update documentapi.Update) (documentapi.Document, error) {
	d.mu.Lock()
	d.updates = append(d.updates, update)
	for i := range d.documents {
		if d.documents[i].ID == update.DocumentID {
			if update.Base != d.documents[i].Revision {
				d.mu.Unlock()
				return documentapi.Document{}, erp.Conflictf("revision %d is not the latest", update.Base)
			}
			d.documents[i].Revision++
			d.contents[update.DocumentID] = append(d.contents[update.DocumentID], update.Content)
		}
	}
	d.mu.Unlock()
	return d.Get(ctx, update.DocumentID, 0)
}

func (d *docs) Orchestrate(ctx context.Context, id int64, state models.Orchestration) (documentapi.Document, error) {
	d.mu.Lock()
	d.states = append(d.states, state)
	for i := range d.documents {
		if d.documents[i].ID == id {
			d.documents[i].Orchestration = state
		}
	}
	d.mu.Unlock()
	return d.Get(ctx, id, 0)
}

func (d *docs) LinkIssue(_ context.Context, link documentapi.IssueLink) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.links = append(d.links, link)
	return nil
}

func (d *docs) MayStart(context.Context, int64) error { return d.gate }

func (d *docs) MayStartAfterReview(ctx context.Context, _ int64, reviewed documentapi.Reviewed) ([]string, error) {
	if d.gate != nil {
		return nil, d.gate
	}
	var relied []string
	for id, key := range d.pending {
		ok, err := reviewed(ctx, id)
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, erp.Conflictf("the issue waits for %s", key)
		}
		relied = append(relied, key)
	}
	return relied, nil
}

func (d *docs) Templates() []documentapi.Template {
	return []documentapi.Template{{Type: models.DocumentTypePlan, Name: "Plan", Content: "# Title\n\n## Objective\n"}}
}

func (d *docs) approve(id int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i := range d.documents {
		if d.documents[i].ID == id {
			d.documents[i].ApprovedRevision = d.documents[i].Revision
		}
	}
}

var leadChat = Scope{AgentID: 11, ProjectID: 1, Label: "chat", ConversationID: 42}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "plan.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAChatAgentWritesAndReadsProjectDocuments(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	plan := writeFile(t, "# Session continuity\n\nResume the native session.\n")
	code, stdout, stderr := h.run(t, leadChat, "documents", "create", "--type", "plan", "--title", "Session continuity", "--file", plan)
	if code != 0 || !strings.Contains(stdout, "Created AEP-PLAN-1 revision 1 (not approved): Session continuity") {
		t.Fatalf("create = %d %q %q", code, stdout, stderr)
	}
	h.docs.mu.Lock()
	created := h.docs.documents[0]
	h.docs.mu.Unlock()
	if created.Author != "alex" || created.ProjectID != 1 || created.ConversationID == nil || *created.ConversationID != 42 {
		t.Fatalf("created = %+v; want the grant's agent, project and conversation", created)
	}
	code, stdout, _ = h.run(t, projectAgent, "documents", "search", "native session")
	if code != 0 || !strings.Contains(stdout, "AEP-PLAN-1") {
		t.Fatalf("another agent of the project searching = %d %q", code, stdout)
	}
	code, stdout, _ = h.run(t, projectAgent, "documents", "get", "aep-plan-1")
	if code != 0 || !strings.Contains(stdout, "Resume the native session.") || !strings.Contains(stdout, "revision 1 of 1") {
		t.Fatalf("get = %d %q", code, stdout)
	}
	code, _, stderr = h.run(t, leadChat, "documents", "update", "AEP-PLAN-1", "--file", writeFile(t, "# v2\n"), "--base", "1")
	if code != 0 {
		t.Fatalf("update = %d %q", code, stderr)
	}
	code, stdout, stderr = h.run(t, leadChat, "documents", "update", "AEP-PLAN-1", "--file", writeFile(t, "# from an old copy\n"), "--base", "1", "--json")
	if code != ExitConflict || !strings.Contains(stdout, "not the latest") {
		t.Fatalf("stale update = %d %q %q", code, stdout, stderr)
	}
	code, stdout, _ = h.run(t, projectAgent, "documents", "get", "AEP-PLAN-1", "--revision", "1", "--json")
	var result DocumentResult
	if code != 0 || json.Unmarshal([]byte(stdout), &result) != nil || result.Document.Content != "# Session continuity\n\nResume the native session.\n" || result.Document.Revision != 2 {
		t.Fatalf("revision 1 = %d %q", code, stdout)
	}
}

func TestCreateWithoutAFileStartsFromTheTemplateAndStdinIsRead(t *testing.T) {
	h := newHarness(t)
	code, _, stderr := h.run(t, projectAgent, "documents", "create", "--type", "plan", "--title", "Retry")
	if code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	stdin = strings.NewReader("# From stdin\n")
	t.Cleanup(func() { stdin = os.Stdin })
	if code, _, stderr := h.run(t, projectAgent, "documents", "create", "--title", "Notes", "--file", "-"); code != 0 {
		t.Fatalf("create from stdin = %d %q", code, stderr)
	}
	h.docs.mu.Lock()
	defer h.docs.mu.Unlock()
	if got := h.docs.contents[1][0]; got != "# Retry\n\n## Objective\n" {
		t.Fatalf("template content = %q", got)
	}
	if got := h.docs.contents[2][0]; got != "# From stdin\n" || h.docs.documents[1].Type != models.DocumentTypeGeneral {
		t.Fatalf("stdin document = %q %s", got, h.docs.documents[1].Type)
	}
}

func TestDocumentsStayInsideTheGrantsProject(t *testing.T) {
	h := newHarness(t)
	other := Scope{AgentID: 7, ProjectID: 2, Label: "test"}
	if code, _, stderr := h.run(t, projectAgent, "documents", "create", "--title", "AEP only"); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	code, stdout, _ := h.run(t, other, "documents", "list")
	if code != 0 || !strings.Contains(stdout, "No documents.") {
		t.Fatalf("another project's list = %d %q", code, stdout)
	}
	if code, _, _ := h.run(t, other, "documents", "get", "AEP-GENERAL-1"); code != ExitNotFound {
		t.Fatalf("another project's get = %d, want not found", code)
	}
	if code, _, _ := h.run(t, other, "documents", "list", "--project", "AEP"); code != ExitUnauthorized {
		t.Fatalf("listing another project = %d, want forbidden", code)
	}
	if code, _, _ := h.run(t, directorChat, "documents", "list"); code != ExitUsage {
		t.Fatalf("an all-projects grant without --project = %d", code)
	}
	if code, stdout, _ := h.run(t, directorChat, "documents", "list", "--project", "AEP"); code != 0 || !strings.Contains(stdout, "AEP-GENERAL-1") {
		t.Fatalf("an all-projects grant naming the project = %d %q", code, stdout)
	}
}

func TestOnlyALeadCreatesIssuesFromAnApprovedPlan(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, stderr := h.run(t, leadChat, "documents", "create", "--type", "plan", "--title", "Retry"); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	code, _, stderr := h.run(t, projectAgent, "issue", "create", "--title", "Schema", "--plan", "AEP-PLAN-1")
	if code != ExitUnauthorized {
		t.Fatalf("a Developer creating plan issues = %d %q", code, stderr)
	}
	code, _, stderr = h.run(t, leadChat, "issue", "create", "--title", "Schema", "--plan", "AEP-PLAN-1")
	if code != ExitConflict || !strings.Contains(stderr, "no approved revision") {
		t.Fatalf("creating issues before approval = %d %q", code, stderr)
	}
	h.docs.approve(1)
	code, stdout, stderr := h.run(t, leadChat, "issue", "create", "--title", "Schema", "--plan", "AEP-PLAN-1", "--depends-on", "AEP-1", "--json")
	if code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	var result IssueResult
	if err := json.Unmarshal([]byte(stdout), &result); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(result.Issue.Description, "Plan: AEP-PLAN-1, approved revision 1.") {
		t.Fatalf("description = %q", result.Issue.Description)
	}
	h.docs.mu.Lock()
	links := slices.Clone(h.docs.links)
	h.docs.mu.Unlock()
	if len(links) != 1 || links[0].IssueID != result.Issue.ID || !slices.Equal(links[0].DependsOn, []int64{1}) {
		t.Fatalf("links = %+v", links)
	}
	if code, _, _ := h.run(t, leadChat, "issue", "create", "--title", "x", "--depends-on", "AEP-1"); code != ExitUsage {
		t.Fatalf("--depends-on without --plan = %d", code)
	}
	if code, _, stderr := h.run(t, leadChat, "documents", "update", "AEP-PLAN-1", "--file", writeFile(t, "# Retry\n\nNew scope")); code != 0 {
		t.Fatalf("update = %d %q", code, stderr)
	}
	code, _, stderr = h.run(t, leadChat, "issue", "create", "--title", "New scope", "--plan", "AEP-PLAN-1")
	if code != ExitConflict || !strings.Contains(stderr, "revision 2 of AEP-PLAN-1 awaits the Owner's approval") {
		t.Fatalf("creating issues while a material change awaits approval = %d %q", code, stderr)
	}
}

func TestALeadStartOfAPlanIssueWaitsForThePlan(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	h.docs.gate = erp.Conflictf("the issue waits for AEP-3 to be done")
	code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1")
	if code != ExitConflict || !strings.Contains(stderr, "waits for AEP-3") {
		t.Fatalf("start = %d %q", code, stderr)
	}
	if starts, _ := h.runs.counts(); starts != 0 {
		t.Fatalf("starts = %d", starts)
	}
	h.docs.gate = nil
	if code, _, stderr := h.run(t, leadAgent, "issue", "start", "AEP-1"); code != 0 {
		t.Fatalf("start after the gate opens = %d %q", code, stderr)
	}
}

func TestLinkAndPauseAreForTheLead(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	if code, _, stderr := h.run(t, leadChat, "documents", "create", "--type", "plan", "--title", "Retry"); code != 0 {
		t.Fatalf("create = %d %q", code, stderr)
	}
	if code, _, _ := h.run(t, projectAgent, "documents", "link", "AEP-PLAN-1", "AEP-1"); code != ExitUnauthorized {
		t.Fatalf("a Developer linking = %d", code)
	}
	if code, _, _ := h.run(t, projectAgent, "documents", "pause", "AEP-PLAN-1"); code != ExitUnauthorized {
		t.Fatalf("a Developer pausing = %d", code)
	}
	if code, _, stderr := h.run(t, leadChat, "documents", "link", "AEP-PLAN-1", "AEP-1"); code != 0 {
		t.Fatalf("link = %d %q", code, stderr)
	}
	if code, stdout, stderr := h.run(t, leadChat, "documents", "pause", "AEP-PLAN-1"); code != 0 || !strings.Contains(stdout, "Paused AEP-PLAN-1") {
		t.Fatalf("pause = %d %q %q", code, stdout, stderr)
	}
	h.docs.mu.Lock()
	defer h.docs.mu.Unlock()
	if !slices.Equal(h.docs.states, []models.Orchestration{models.OrchestrationPaused}) {
		t.Fatalf("states = %v; a Lead only pauses", h.docs.states)
	}
}
