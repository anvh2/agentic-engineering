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
			"ArchiveChatConversation", "AskAgentSide", "BrowseRepository", "ChatCapacity", "ChatConversations", "ChatHistory", "ChatUsage", "CommitInitialFiles", "Confirm", "CurrentRepository", "DeleteChatConversation", "DetectProjectTools", "InitializeRepository", "NewChatConversation", "Notify", "OpenTerminal", "RecordChatNote",
			"RenameChatConversation", "RespondDecision", "RespondPermission", "RestoreChatConversation", "RunAgentContextChat", "RunPrompt", "SaveChatRepository", "ScanProjectFolder", "SteerAgentChat", "StopChat", "StopPrompt",
		},
		"*cmd.DeliveryRuntime": {
			"IssueDelivery", "IssueDeliveryHistory", "ProjectDeliveries", "PullRequestStatus", "RetryDelivery",
		},
		"*cmd.ExecutionTracer":  {"GetChatTrace", "GetExecutionTrace", "ListAttemptSummaries", "ListChatTraces"},
		"*cmd.ProjectDocuments": {"ApproveDocument", "ConversationDocuments", "CreateDocument", "DocumentTemplates", "GetDocument", "ListDocuments", "PlanEvidence", "UpdateDocument"},
		"*cmd.ProjectObjectives": {
			"AcceptObjective", "ApproveObjective", "CreateObjective", "DueFollowUps", "GetObjective", "ListObjectives", "ObjectiveConversationOptions", "ObjectiveFollowUp", "OrchestrateObjective",
			"SetDocumentObjective", "SetIssueObjective", "SetObjectiveConversation", "SetObjectiveFollowUps", "UpdateObjective",
		},
		"*cmd.IssueRuntime": {
			"AcceptIssue", "AcceptIssueWithDelivery", "CheckoutGitStatus", "CommentOnIssue", "CompleteIssueManually", "DeleteKnowledge", "DeleteTeamAgent", "DiscoverSelectedWorkspaceMCP", "DiscoverSelectedWorkspaceSkills", "GetIssueExecution", "IndexCheckoutFiles", "IndexWorkspaceFiles", "IssueConversation", "ListCheckoutFiles", "ListInactiveTeamAgents", "ListIssueExecutions", "ListKnowledge", "ListProjects", "ListRoles", "ListTeamAgents", "ListWorkingIssues", "ListWorkspaceFiles", "NativeHarnessSettings", "PreviewDelivery", "PreviewExecutionContext", "PreviewRoleLaunch", "ReadCheckoutFile", "ReadCheckoutFileAtHead", "ReadWorkspaceFile", "ReadWorkspaceTerminal", "ResizeWorkspaceTerminal", "SaveClaudeIsolation", "SaveDesktopSettings", "SaveHarnessPaths", "SaveKnowledge", "SaveLaunchPolicy", "SaveProject", "SaveRole", "SaveRoleSkillExclusions", "SaveTeamAgent", "SaveWorkingIssue", "SelectProject", "SendConversationMessage", "SetTeamAgentActive", "Settings", "StartIssue", "StartWorkspaceTerminal", "StopIssue", "StopWorkspaceTerminal", "SyncKnowledgeSource", "TeamAgentActivity", "WriteWorkspaceTerminal",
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
