package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestGetReadsAnIssueByIdOrKeyWithinTheGrant(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	byKey, err := client.GetIssue(ctx, "AEP-1")
	if err != nil || byKey.Issue.ID != 1 || byKey.Issue.Comments == nil {
		t.Fatalf("by key = %+v, %v", byKey, err)
	}
	if byID, err := client.GetIssue(ctx, "1"); err != nil || byID.Issue.Key != "AEP-1" {
		t.Fatalf("by id = %+v, %v", byID, err)
	}
	if _, err := client.GetIssue(ctx, "OTH-2"); code(err) != CodeForbidden {
		t.Fatalf("other project = %v", err)
	}
	if _, err := client.GetIssue(ctx, "AEP-404"); code(err) != CodeNotFound {
		t.Fatalf("missing = %v", err)
	}
}

func TestGetCommandOutput(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "issue", "get", "AEP-1")
	if exit != ExitOK || !strings.Contains(stdout, "AEP-1  Seeded issue") || !strings.Contains(stdout, "status:    TODO") {
		t.Fatalf("human: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "issue", "get", "1", "--json")
	var result IssueResult
	if exit != ExitOK || json.Unmarshal([]byte(stdout), &result) != nil || result.Issue.Title != "Seeded issue" {
		t.Fatalf("json: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "issue", "get", "AEP-404", "--json")
	if exit != ExitNotFound || !strings.Contains(stdout, `"code": "not_found"`) {
		t.Fatalf("missing: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "get", "OTH-2"); exit != ExitUnauthorized {
		t.Fatalf("cross-project exit = %d", exit)
	}
}
