package cli

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestListShowsOnlyTheGrantsProjectAndFilters(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	scoped := h.client(t, projectAgent)
	result, err := scoped.ListIssues(ctx, ListRequest{})
	if err != nil || len(result.Issues) != 1 || result.Issues[0].Key != "AEP-1" {
		t.Fatalf("project grant list = %+v, %v", result, err)
	}
	if _, err := scoped.ListIssues(ctx, ListRequest{ProjectID: 2}); code(err) != CodeForbidden {
		t.Fatalf("another project = %v", err)
	}
	all := h.client(t, directorChat)
	if result, err := all.ListIssues(ctx, ListRequest{}); err != nil || len(result.Issues) != 2 {
		t.Fatalf("all-projects list = %+v, %v", result, err)
	}
	if result, err := all.ListIssues(ctx, ListRequest{ProjectID: 2, Statuses: []string{"backlog"}}); err != nil || len(result.Issues) != 1 || result.Issues[0].Key != "OTH-2" {
		t.Fatalf("filtered list = %+v, %v", result, err)
	}
	if result, err := all.ListIssues(ctx, ListRequest{Statuses: []string{"done"}}); err != nil || len(result.Issues) != 0 {
		t.Fatalf("empty list = %+v, %v", result, err)
	}
	if _, err := all.ListIssues(ctx, ListRequest{Statuses: []string{"someday"}}); code(err) != CodeInvalid {
		t.Fatalf("unknown status = %v", err)
	}
}

func TestListCommandPrintsATableOrJSON(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, directorChat, "issue", "list", "--status", "todo,backlog")
	if exit != ExitOK || !strings.Contains(stdout, "KEY") || !strings.Contains(stdout, "AEP-1") || !strings.Contains(stdout, "OTH-2") {
		t.Fatalf("table: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "issue", "list", "--json")
	var result struct {
		Issues []map[string]any `json:"issues"`
	}
	if exit != ExitOK || json.Unmarshal([]byte(stdout), &result) != nil || len(result.Issues) != 1 {
		t.Fatalf("json: %d %q", exit, stdout)
	}
	for _, field := range []string{"id", "key", "project_id", "title", "status", "priority", "assignee", "version"} {
		if _, ok := result.Issues[0][field]; !ok {
			t.Errorf("JSON issue lacks %s", field)
		}
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "list", "--project", "2"); exit != ExitUnauthorized {
		t.Fatalf("cross-project exit = %d", exit)
	}
	if exit, _, _ := h.run(t, projectAgent, "issue", "list", "--status", "nope"); exit != ExitUsage {
		t.Fatalf("bad status exit = %d", exit)
	}
}
