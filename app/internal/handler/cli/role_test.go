package cli

import (
	"context"
	"strings"
	"testing"
)

func TestRolesAreReadOnlyAndOrdered(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	active, err := client.ListRoles(ctx, false)
	if err != nil || len(active.Roles) != 2 || active.Roles[0].Name != "Developer" || active.Roles[0].Instructions != "" {
		t.Fatalf("active roles = %+v, %v", active, err)
	}
	all, err := client.ListRoles(ctx, true)
	if err != nil || len(all.Roles) != 3 {
		t.Fatalf("all roles = %+v, %v", all, err)
	}
	if got, err := client.GetRole(ctx, "reviewer"); err != nil || got.Role.ID != 2 || got.Role.Instructions != "Review changes." {
		t.Fatalf("by name = %+v, %v", got, err)
	}
	if got, err := client.GetRole(ctx, "3"); err != nil || got.Role.Status != "INACTIVE" {
		t.Fatalf("inactive by id = %+v, %v", got, err)
	}
	if _, err := client.GetRole(ctx, "ghost"); code(err) != CodeNotFound {
		t.Fatalf("missing = %v", err)
	}
}

func TestRoleCommands(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "role", "list")
	if exit != ExitOK || !strings.Contains(stdout, "Developer") || strings.Contains(stdout, "Retired") {
		t.Fatalf("list: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "role", "get", "Developer")
	if exit != ExitOK || !strings.Contains(stdout, "Write code.") {
		t.Fatalf("get: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "role", "get", "nobody", "--json"); exit != ExitNotFound {
		t.Fatalf("missing exit = %d", exit)
	}
}
