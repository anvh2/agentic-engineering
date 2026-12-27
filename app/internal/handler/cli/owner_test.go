package cli

import (
	"context"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	collaborationapi "github.com/anvh2/agentic-engineering/app/api/collaboration"
	objectiveapi "github.com/anvh2/agentic-engineering/app/api/objective"
	"github.com/anvh2/agentic-engineering/app/internal/models"
)

// owner answers every card with action and keeps what it was shown.
type owner struct {
	action, outcome string
	cards           []string
	scopes          []Scope
	// before runs while the card is open.
	before func()
}

func (o *owner) confirm(_ context.Context, scope Scope, title, message string) (collaborationapi.Confirmation, error) {
	o.cards, o.scopes = append(o.cards, title+"\n"+message), append(o.scopes, scope)
	if o.before != nil {
		o.before()
	}
	outcome := o.outcome
	if outcome == "" {
		outcome = collaborationapi.ConfirmationAnswered
	}
	return collaborationapi.Confirmation{ID: "c0ffee", Outcome: outcome, Action: o.action, Confirm: true}, nil
}

// delivered seeds AEP-3 (never run), AEP-4 (reviewed) and an objective that
// only AEP-3 keeps from being accepted.
func delivered(h *harness) {
	withLeads(h)
	h.backend.seed(1, "Section\nindex\u202e", models.IssueStatusTodo)
	h.backend.seed(1, "Repair CI", models.IssueStatusInReview)
	id := h.goals.add(1, "Context")
	h.goals.approve(id)
	h.goals.change(id, func(o *objectiveapi.Objective) {
		o.Stage = objectiveapi.StageInProgress
		o.Documents = []objectiveapi.Document{{ID: 9, Key: "AEP-REPORT-1", Type: models.DocumentTypeReport, Revision: 2, Verdict: models.VerdictLimitations}}
		o.Blockers = []string{objectiveapi.UnfinishedBlocker("AEP-3")}
		o.Issues = []objectiveapi.Issue{
			{ID: 3, Key: "AEP-3", Planned: true, Status: models.IssueStatusTodo},
			{ID: 4, Key: "AEP-4", Planned: true, Status: models.IssueStatusInReview, Reviewed: true, ExecutionID: 40, Review: "7"},
		}
	})
}

func TestOneApprovalClosesIssuesAndAcceptsTheirObjective(t *testing.T) {
	h := newHarness(t)
	delivered(h)
	o := &owner{action: "accept"}
	h.confirm = o.confirm
	args := []string{"owner", "request", "--close", "AEP-3,AEP-1", "--accept", "aep-obj-1", "--reason", "delivered\nwith limits"}
	code, stdout, stderr := h.run(t, leadChat, args...)
	if code != 0 || !strings.Contains(stdout, "accept AEP-OBJ-1: done") || strings.Contains(stdout, "FAILED") {
		t.Fatalf("request = %d %q %q", code, stdout, stderr)
	}
	if len(o.cards) != 1 || o.scopes[0].ConversationID != 42 || o.scopes[0].AgentID != leadChat.AgentID {
		t.Fatalf("asked %d times in %+v, want one card in the caller's conversation", len(o.cards), o.scopes)
	}
	for _, want := range []string{
		"Close 2 issues and accept 1 objective\n",
		"Requested by alex. Reason given: delivered with limits\n",
		"\n\nMove to Done:\n• AEP-3 Section index (todo; never run in Antra, no review)\n",
		"• AEP-OBJ-1 Context, on AEP-REPORT-1 revision 2 (verdict: limitations); with it the reviewed AEP-4 (not found in the target branch)",
		"No waiting issue starts",
		"covers only this list",
	} {
		if !strings.Contains(o.cards[0], want) {
			t.Errorf("the card lacks %q:\n%s", want, o.cards[0])
		}
	}
	note := "Approved by the Owner in conversation 42 (approval c0ffee), requested by alex: delivered with limits"
	if want := []string{"AEP-3 HUMAN " + note, "AEP-1 HUMAN " + note}; !slices.Equal(h.backend.closed, want) {
		t.Fatalf("closed = %q, want %q", h.backend.closed, want)
	}
	if notified, _ := h.backend.snapshot(); !slices.Equal(notified, []int64{3, 1}) {
		t.Fatalf("notified = %v", notified)
	}
	accept, by := h.goals.accepted[0], h.goals.acceptedBy[0]
	shown := []objectiveapi.ShownIssue{{IssueID: 4, ExecutionID: 40, Review: "7"}}
	if accept.Note != note || accept.Report != (objectiveapi.DocumentRevision{DocumentID: 9, Revision: 2}) || !slices.Equal(accept.Issues, shown) {
		t.Fatalf("accepted = %+v", accept)
	}
	if by.Actor != models.ActorHuman || by.ConversationID != 42 {
		t.Fatalf("accepted by %+v", by)
	}

	// The approval is spent: the same request asks nobody and changes nothing.
	if code, _, stderr := h.run(t, leadChat, args...); code != ExitConflict || !strings.Contains(stderr, "already done") || len(o.cards) != 1 {
		t.Fatalf("a repeated request = %d %q after %d cards", code, stderr, len(o.cards))
	}
}

func TestWithoutAnApprovalNothingChanges(t *testing.T) {
	cases := map[string]struct {
		owner owner
		code  int
		says  string
	}{
		"rejected":     {owner{action: "decline"}, ExitUnauthorized, "rejected"},
		"unanswered":   {owner{outcome: collaborationapi.ConfirmationTimedOut}, ExitFailure, "did not answer in time"},
		"turn stopped": {owner{outcome: "stopped"}, ExitFailure, "without an answer"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			delivered(h)
			h.confirm = tc.owner.confirm
			code, _, stderr := h.run(t, leadChat, "owner", "request", "--close", "AEP-3", "--accept", "AEP-OBJ-1", "--reason", "done")
			if code != tc.code || !strings.Contains(stderr, tc.says) || !strings.Contains(stderr, "nothing was changed") {
				t.Fatalf("request = %d %q", code, stderr)
			}
			if h.backend.closed != nil || h.goals.accepted != nil {
				t.Fatalf("closed %v, accepted %v", h.backend.closed, h.goals.accepted)
			}
		})
	}
	h := newHarness(t)
	delivered(h)
	if code, _, stderr := h.run(t, leadChat, "owner", "request", "--close", "AEP-3", "--reason", "done"); code != ExitConflict || h.backend.closed != nil {
		t.Fatalf("without a turn to ask in = %d %q", code, stderr)
	}
}

func TestARequestTheServicesWouldRefuseNeverReachesTheOwner(t *testing.T) {
	h := newHarness(t)
	delivered(h)
	o := &owner{action: "accept"}
	h.confirm = o.confirm
	if _, err := h.client(t, leadChat).StartIssue(context.Background(), "AEP-1", StartRequest{Key: uuid.NewString()}); err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		scope Scope
		args  []string
		code  int
		says  string
	}{
		"a Developer":            {projectAgent, []string{"--close", "AEP-3"}, ExitUnauthorized, "only an active Lead"},
		"a retired Lead":         {retiredLead, []string{"--close", "AEP-3"}, ExitUnauthorized, "only an active Lead"},
		"another project":        {leadChat, []string{"--close", "OTH-2"}, ExitUnauthorized, "does not cover"},
		"a running issue":        {leadChat, []string{"--close", "AEP-1"}, ExitConflict, "is running"},
		"an unfinished issue":    {leadChat, []string{"--accept", "AEP-OBJ-1"}, ExitConflict, "AEP-3 is not finished"},
		"an issue named twice":   {leadChat, []string{"--close", "AEP-3,3"}, ExitUsage, "named twice"},
		"an unknown objective":   {leadChat, []string{"--accept", "AEP-OBJ-9"}, ExitNotFound, "not found"},
		"nothing to do":          {leadChat, nil, ExitUsage, "--close"},
		"more than one can read": {leadChat, []string{"--close", strings.Repeat("AEP-3,", maxOwnerActions+1)}, ExitUsage, "1 to 50"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			code, _, stderr := h.run(t, tc.scope, append([]string{"owner", "request", "--reason", "done"}, tc.args...)...)
			if code != tc.code || !strings.Contains(stderr, tc.says) {
				t.Fatalf("request = %d %q, want %d %q", code, stderr, tc.code, tc.says)
			}
		})
	}
	if len(o.cards) != 0 || h.backend.closed != nil {
		t.Fatalf("cards %q, closed %v", o.cards, h.backend.closed)
	}
}

func TestAnIssueThatChangedWhileTheCardWasOpenStaysAsItIs(t *testing.T) {
	h := newHarness(t)
	delivered(h)
	o := &owner{action: "accept", before: func() {
		h.backend.mu.Lock()
		h.backend.issues[2].Version++
		h.backend.mu.Unlock()
	}}
	h.confirm = o.confirm
	code, _, stderr := h.run(t, leadChat, "owner", "request", "--close", "AEP-3,AEP-1", "--reason", "done")
	if code != ExitConflict || !strings.Contains(stderr, "close AEP-3: FAILED") || !strings.Contains(stderr, "close AEP-1: done") {
		t.Fatalf("request = %d %q", code, stderr)
	}
	if len(h.backend.closed) != 1 {
		t.Fatalf("closed = %q", h.backend.closed)
	}
}

func TestTheCardNamesTheWorkAnApprovalStarts(t *testing.T) {
	h := newHarness(t)
	delivered(h)
	id := h.goals.add(1, "Next")
	h.goals.approve(id)
	h.goals.change(id, func(o *objectiveapi.Objective) {
		o.Issues = []objectiveapi.Issue{
			{ID: 30, Key: "AEP-30", Planned: true, Status: models.IssueStatusTodo, Waiting: []string{"AEP-3"}},
			{ID: 31, Key: "AEP-31", Planned: true, Status: models.IssueStatusTodo, Waiting: []string{"AEP-3", "AEP-30"}},
		}
	})
	o := &owner{action: "decline"}
	h.confirm = o.confirm
	h.run(t, leadChat, "owner", "request", "--close", "AEP-3", "--reason", "done")
	if len(o.cards) != 1 || !strings.Contains(o.cards[0], "which costs tokens: AEP-30.") {
		t.Fatalf("card = %q", o.cards)
	}
}

// The connection's own deadlines are for short requests; past the read
// deadline net/http takes the caller for gone and cancels the request.
func TestAWaitingCardOutlivesTheConnectionDeadlines(t *testing.T) {
	h := newHarness(t)
	delivered(h)
	h.confirm = func(ctx context.Context, _ Scope, _, _ string) (collaborationapi.Confirmation, error) {
		select {
		case <-ctx.Done():
			return collaborationapi.Confirmation{Outcome: "disconnected"}, nil
		case <-time.After(400 * time.Millisecond):
			return collaborationapi.Confirmation{ID: "c1", Outcome: collaborationapi.ConfirmationAnswered, Action: "accept"}, nil
		}
	}
	socket := filepath.Join(shortDir(t), "short.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	short := &http.Server{Handler: h.server.routes(), ReadTimeout: 100 * time.Millisecond, WriteTimeout: 100 * time.Millisecond}
	go func() { _ = short.Serve(listener) }()
	t.Cleanup(func() { _ = short.Close() })
	creds, revoke := h.grants.Issue(leadChat, time.Hour)
	t.Cleanup(revoke)
	result, err := NewClient(socket, creds.Token).RequestOwner(context.Background(), OwnerRequest{Close: []string{"AEP-3"}, Reason: "done"})
	if err != nil || len(result.Actions) != 1 || result.Actions[0].Error != "" {
		t.Fatalf("request = %+v, %v", result, err)
	}
}

// The Owner may take minutes; other requests keep their short limit.
func TestARequestOutlastsTheLimitOfOtherCommandsButNotTheServer(t *testing.T) {
	h := newHarness(t)
	delivered(h)
	h.server.timeout.Store(int64(20 * time.Millisecond))
	o := &owner{action: "accept", before: func() { time.Sleep(100 * time.Millisecond) }}
	h.confirm = o.confirm
	if code, _, stderr := h.run(t, leadChat, "owner", "request", "--close", "AEP-3", "--reason", "done"); code != 0 {
		t.Fatalf("a slow answer = %d %q", code, stderr)
	}
	asked := make(chan struct{})
	h.confirm = func(ctx context.Context, _ Scope, _, _ string) (collaborationapi.Confirmation, error) {
		close(asked)
		<-ctx.Done()
		return collaborationapi.Confirmation{Outcome: "disconnected"}, nil
	}
	done := make(chan int, 1)
	go func() {
		code, _, _ := h.run(t, leadChat, "owner", "request", "--close", "AEP-1", "--reason", "done")
		done <- code
	}()
	<-asked
	if err := h.server.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code == 0 || len(h.backend.closed) != 1 {
		t.Fatalf("a request open at shutdown = %d, closed %q", code, h.backend.closed)
	}
}
