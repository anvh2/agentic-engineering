package main

import (
	"reflect"
	"slices"
	"testing"
)

func TestWailsBindingsExposeOnlyDesktopOperations(t *testing.T) {
	expected := map[string][]string{
		"*main.AgentConnection": {"ScanAgent"},
		"*main.KnowledgeSource": {"ImportJSON", "ListGitRefs", "LoadLocal", "ReadEntry", "SyncGitHub", "SyncRepository"},
		"*main.HarnessConsole": {
			"BrowseRepository", "CurrentRepository", "OpenTerminal", "RunAgentContextChat",
			"RunAgentContextTest", "RunIssuePrompt", "RunPrompt", "StopPrompt",
		},
		"*main.IssueRuntime": {
			"AcceptIssue", "CommentOnIssue", "ConfigureHarnessPaths", "GetIssueExecution", "ImportTeam", "ImportWorkingIssues",
			"ListIssueExecutions", "ListTeamAgents", "ListWorkingIssues", "SaveTeamAgents", "SaveWorkingIssue", "StartIssue", "StopIssue", "WorkingProjects",
		},
	}
	bindings := wailsBindings(desktopHandlers{})
	if len(bindings) != len(expected) {
		t.Fatalf("got %d bound objects, want %d", len(bindings), len(expected))
	}
	for _, binding := range bindings {
		typ := reflect.TypeOf(binding)
		want, ok := expected[typ.String()]
		if !ok {
			t.Errorf("unexpected bound object %s", typ)
			continue
		}
		delete(expected, typ.String())
		got := make([]string, 0, typ.NumMethod())
		for i := range typ.NumMethod() {
			got = append(got, typ.Method(i).Name)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s methods = %v, want %v", typ, got, want)
		}
	}
}
