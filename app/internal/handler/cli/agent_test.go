package cli

import (
	"context"
	"strings"
	"testing"
)

func TestAgentsAreReadOnly(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	client := h.client(t, projectAgent)
	active, err := client.ListAgents(ctx, false)
	if err != nil || len(active.Agents) != 3 {
		t.Fatalf("active agents = %+v, %v", active, err)
	}
	all, err := client.ListAgents(ctx, true)
	if err != nil || len(all.Agents) != 4 {
		t.Fatalf("all agents = %+v, %v", all, err)
	}
	if got, err := client.GetAgent(ctx, "@REV"); err != nil || got.Agent.ID != 8 || got.Agent.Status != "ACTIVE" {
		t.Fatalf("by username = %+v, %v", got, err)
	}
	if got, err := client.GetAgent(ctx, "10"); err != nil || got.Agent.Username != "old" {
		t.Fatalf("inactive by id = %+v, %v", got, err)
	}
	if _, err := client.GetAgent(ctx, "ghost"); code(err) != CodeNotFound {
		t.Fatalf("missing = %v", err)
	}
}

func TestAgentCommands(t *testing.T) {
	h := newHarness(t)
	exit, stdout, _ := h.run(t, projectAgent, "agent", "list", "--all")
	if exit != ExitOK || !strings.Contains(stdout, "USERNAME") || !strings.Contains(stdout, "old") {
		t.Fatalf("list: %d %q", exit, stdout)
	}
	exit, stdout, _ = h.run(t, projectAgent, "agent", "get", "dev", "--json")
	if exit != ExitOK || !strings.Contains(stdout, `"username": "dev"`) {
		t.Fatalf("get: %d %q", exit, stdout)
	}
	if exit, _, _ := h.run(t, projectAgent, "agent", "get", "nobody"); exit != ExitNotFound {
		t.Fatalf("missing exit = %d", exit)
	}
}
