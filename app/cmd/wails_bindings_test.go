package cmd

import (
	"reflect"
	"slices"
	"testing"
)

func TestWailsBindingsExposeOnlyDesktopOperations(t *testing.T) {
	expected := map[string][]string{
		"*cmd.AgentConnection": {"CheckEnvironment", "DiscoverUserMCP", "DiscoverUserPlugins", "DiscoverUserSkills", "InstallAdapter", "ListAgentModels", "ScanAgent"},
		"*cmd.KnowledgeSource": {"ImportJSON", "ListGitRefs", "LoadLocal", "ReadEntry", "SyncRepository"},
		"*cmd.HarnessConsole": {
			"BrowseRepository", "ChatHistory", "ChatUsage", "CurrentRepository", "DetectProjectTools", "OpenTerminal", "RecordChatNote",
			"RunAgentContextChat", "RunPrompt", "SaveChatRepository", "ScanProjectFolder", "StopPrompt",
		},
		"*cmd.DeliveryRuntime": {
			"IssueDelivery", "IssueDeliveryHistory", "MergeDelivery", "ProjectDeliveries", "RefreshDelivery", "RetryDelivery",
		},
		"*cmd.ExecutionTracer": {"GetExecutionTrace", "ListAttemptSummaries"},
		"*cmd.IssueRuntime": {
			"AcceptIssue", "AcceptIssueWithDelivery", "AcceptsBrowserImport", "CommentOnIssue", "CompleteIssueManually", "ConfigureHarnessPaths", "DeleteTeamAgent", "DeleteWorkingGlobalKnowledge", "DiscoverSelectedWorkspaceMCP", "DiscoverSelectedWorkspaceSkills", "GetIssueExecution", "ImportTeam", "ImportWorkingIssues", "IssueConversation",
			"ListInactiveTeamAgents", "ListIssueExecutions", "ListTeamAgents", "ListWorkingIssues", "PreviewDelivery", "PreviewExecutionContext", "PreviewRoleLaunch", "SaveTeamAgents", "SaveWorkingIssue", "SaveWorkingRoleSkillPreferences", "SelectedProject", "SendConversationMessage", "SetTeamAgentActive", "StartIssue", "StopIssue", "TeamAgentActivity",
			"WorkingDesktopSettings", "WorkingGlobalKnowledge", "WorkingKnowledgeSource", "WorkingProjects", "WorkingRoleRecords", "WorkingRoleSkillPreferences", "WorkingRoles",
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
