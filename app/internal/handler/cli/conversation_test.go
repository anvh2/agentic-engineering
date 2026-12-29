package cli

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// pages is an in-memory collaboration service that records each query.
type pages struct {
	mu      sync.Mutex
	queries []collaborationapi.ConversationQuery
	project []int64
}

func (p *pages) Conversation(_ context.Context, projectID int64, query collaborationapi.ConversationQuery) (collaborationapi.ConversationPage, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.queries = append(p.queries, query)
	p.project = append(p.project, projectID)
	at := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	message := func(id int64, kind models.MessageType, verdict models.ReviewVerdict, sender, name, duty, body string) collaborationapi.Message {
		return collaborationapi.Message{
			Message:       models.Message{ID: id, Type: kind, Verdict: verdict, Sender: sender, Content: body, CreatedAt: at},
			AttemptNumber: 2, SenderName: name, SenderDuty: duty,
		}
	}
	return collaborationapi.ConversationPage{
		IssueID: query.IssueID, AttemptNumber: 2, HasMore: true,
		Attempts: []collaborationapi.Attempt{{Number: 1}, {Number: 2}},
		Messages: []collaborationapi.Message{
			message(41, models.MessageTypeHandoff, "", "dev", "Dev Agent", "ASSIGNEE", "Changed files: a.go. Tests: go test ./... passed."),
			message(42, models.MessageTypeReview, models.ReviewVerdict("CHANGES_REQUESTED"), "rev", "Rev Agent", "REVIEWER", "Finding R1: missing error path test.\n"+strings.Repeat("x", plainBodyLimit+10)),
		},
	}, nil
}

func (p *pages) calls() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.queries)
}

func TestLeadReadsHandoffsAndReviewFindings(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	code, stdout, stderr := h.run(t, leadAgent, "issue", "conversation", "AEP-1", "--attempt", "2", "--limit", "5", "--before", "90")
	if code != 0 {
		t.Fatalf("conversation = %d, %q", code, stderr)
	}
	for _, want := range []string{"AEP-1  attempt 2 of [1 2], 2 messages (older: --before 41)", "#41 2026-12-25T01:00:00Z HANDOFF from Dev Agent (dev) [assignee]",
		"#42 2026-12-25T01:00:00Z REVIEW CHANGES_REQUESTED from Rev Agent (rev) [reviewer]", "Finding R1: missing error path test.", "[truncated; use --json for the whole message]"} {
		if !strings.Contains(stdout, want) {
			t.Fatalf("stdout lacks %q:\n%s", want, stdout)
		}
	}
	h.pages.mu.Lock()
	query, project := h.pages.queries[0], h.pages.project[0]
	h.pages.mu.Unlock()
	if query.IssueID != 1 || query.AttemptNumber != 2 || query.Limit != 5 || query.BeforeID != 90 || project != 1 {
		t.Fatalf("query = %+v in project %d", query, project)
	}
	code, stdout, _ = h.run(t, leadAgent, "issue", "conversation", "AEP-1", "--json")
	var view ConversationView
	if code != 0 || json.Unmarshal([]byte(stdout), &view) != nil || len(view.Messages[1].Body) <= plainBodyLimit || view.Messages[1].Verdict != "CHANGES_REQUESTED" {
		t.Fatalf("json view = %d, %+v", code, view)
	}
}

func TestOnlyALeadReadsAConversationOfItsProject(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	for _, scope := range []Scope{projectAgent, directorChat, retiredLead} {
		if code, _, _ := h.run(t, scope, "issue", "conversation", "AEP-1"); code != ExitUnauthorized {
			t.Fatalf("conversation by agent %d = %d", scope.AgentID, code)
		}
	}
	if code, _, _ := h.run(t, leadAgent, "issue", "conversation", "OTH-2"); code != ExitUnauthorized {
		t.Fatalf("conversation in another project = %d", code)
	}
	for _, args := range [][]string{{"--limit", "0"}, {"--limit", "201"}, {"--attempt", "-1"}, {"--before", "-5"}} {
		if code, _, _ := h.run(t, leadAgent, append([]string{"issue", "conversation", "AEP-1"}, args...)...); code != ExitUsage {
			t.Fatalf("%v = %d, want usage", args, code)
		}
	}
	if h.pages.calls() != 0 {
		t.Fatalf("refused reads reached the collaboration service %d times", h.pages.calls())
	}
}
