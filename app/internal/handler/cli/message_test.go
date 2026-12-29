package cli

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestLeadMessageReachesTheWorkflowAsTheLeadAndIsIdempotent(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	ctx := context.Background()
	client := h.client(t, leadAgent)
	key := uuid.NewString()
	result, err := client.MessageIssue(ctx, "AEP-1", MessageRequest{Body: "  unblock: use the v2 API  ", To: "rev", Key: key})
	if err != nil {
		t.Fatal(err)
	}
	if result.Issue != "AEP-1" || result.Disposition != "queued" || len(result.Recipients) != 1 || result.Recipients[0] != "rev" {
		t.Fatalf("result = %+v", result)
	}
	if _, err := client.MessageIssue(ctx, "AEP-1", MessageRequest{Body: "unblock: use the v2 API", To: "rev", Key: key}); err != nil {
		t.Fatal(err)
	}
	if len(h.runs.messages) != 1 {
		t.Fatalf("a retried key stored %d messages", len(h.runs.messages))
	}
	if got := h.runs.messages[0]; got.lead != "alex" || got.to != "rev" || got.body != "unblock: use the v2 API" || got.key != key {
		t.Fatalf("workflow call = %+v", got)
	}
	if got := commentBodies(h, 1); len(got) != 0 {
		t.Fatalf("a message recorded issue comments: %q", got)
	}
	result, err = client.MessageIssue(ctx, "AEP-1", MessageRequest{Body: "default target"})
	if err != nil || result.Recipients[0] != "dev" {
		t.Fatalf("default target = %+v, %v", result, err)
	}
	if _, err := client.MessageIssue(ctx, "AEP-1", MessageRequest{Body: "x", To: "nobody"}); code(err) != CodeInvalid {
		t.Fatalf("unknown recipient = %v", err)
	}
	for name, req := range map[string]MessageRequest{
		"blank":    {Body: " "},
		"too long": {Body: strings.Repeat("x", 16<<10+1)},
		"bad key":  {Body: "x", Key: "not-a-uuid"},
	} {
		if _, err := client.MessageIssue(ctx, "AEP-1", req); code(err) != CodeInvalid {
			t.Errorf("%s = %v", name, err)
		}
	}
}

func TestOnlyAnActiveLeadMayMessageAnExecution(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	for _, scope := range []Scope{projectAgent, directorChat, retiredLead} {
		exit, _, stderr := h.run(t, scope, "issue", "message", "AEP-1", "--body", "hello", "--json")
		if exit != ExitUnauthorized {
			t.Fatalf("message by agent %d = %d, %q", scope.AgentID, exit, stderr)
		}
	}
	if len(h.runs.messages) != 0 {
		t.Fatalf("refused callers reached the workflow: %+v", h.runs.messages)
	}
}

func TestMessageCommand(t *testing.T) {
	h := newHarness(t)
	withLeads(h)
	exit, stdout, stderr := h.run(t, leadAgent, "issue", "message", "AEP-1", "--body", "try again", "--to", "dev")
	if exit != ExitOK || !strings.HasPrefix(stdout, "Message to dev on AEP-1: queued") {
		t.Fatalf("message: %d %q %q", exit, stdout, stderr)
	}
	if exit, _, _ := h.run(t, leadAgent, "issue", "message", "AEP-1"); exit != ExitUsage {
		t.Fatalf("missing body = %d", exit)
	}
}
