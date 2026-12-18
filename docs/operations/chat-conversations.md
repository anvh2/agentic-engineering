# Direct chat conversations

Status: **Current** as merged with the feature it describes (on `master` by 2026-12-18); not re-checked line by line by the documentation pass.

A direct chat with an agent holds as many conversations as the Owner starts, per agent and project scope.

## Lifecycle

- **New conversation** starts one. An active conversation that has no message yet is reused instead of a second empty one.
- **Auto-title** names a conversation after its first prompt: whitespace collapsed, cut at a word boundary after 48 characters. No model is called. A slash command never titles a conversation.
- **Rename** sets a title of 1 to 80 characters with no control characters. A manual title is never replaced by an automatic one.
- **Archive** makes a conversation read-only and moves it under *Archived*. Prompts, notes and repository changes are refused. It is refused while a turn is running in it.
- **Restore** makes an archived conversation active again, with its history and native session.
- **Sidebar:** *Direct messages* lists the agents and, under the open agent, its active conversations. *Working conversations* lists issue chats. One *Archived* list holds archived direct conversations (named by agent) and issues that are Done; *Restore* and *Reopen issue* bring them back.

The lifecycle is stored in the conversation's `metadata` JSON (`title`, `title_source`, `archived_at`). Migration `058_direct_conversations.sql` narrows the unique scope index `uq_conversations_scope` to ISSUE and HARNESS conversations, so an agent and project scope can hold several AGENT conversations. The application backs up the database before applying it; an older build cannot open the upgraded database. A conversation created before this change has no title and shows its first prompt.

## Isolation

`ChatKey.conversation_id` names the conversation. The runtime checks that it belongs to the key's agent and project; another agent's or project's conversation is refused for reading, writing, renaming, archiving and approvals.

The conversation ID is part of:

- the native session identity (pool key, working directory and resume scope), so each conversation keeps its own session and resumes only its own `latest_session`;
- the approval scope `chat:<agent>:<harness>:<project>:<conversation>`, so a permission or decision card can only be answered from its own conversation.

A prompt without a conversation ID continues the agent's latest active conversation, or starts one. Conversations that existed before this change resume through the earlier recap once, because their session identity now includes the conversation ID.

## Bindings

`HarnessConsole` gained `ChatConversations`, `NewChatConversation`, `RenameChatConversation`, `ArchiveChatConversation` and `RestoreChatConversation`. `RunAgentContextChat` now takes the conversation ID after the project ID (nine arguments).

## Owner check

1. Chat with an agent: the first message creates a conversation titled from it.
2. New conversation (header button): the transcript is empty; the previous one stays in the sidebar.
3. Rename from the ⋯ menu, press Enter. Send another prompt: the title is kept.
4. Archive a conversation: it moves to *Archived*, the composer reads *Archived · Read-only*. Restore it and continue.
5. Restart the application: the list, titles and history remain, and each conversation resumes its own native session.
6. Start a turn and open the menu of that conversation: the actions are disabled until the turn ends.

## Native check

`tests/chat/native_test.go` (build tag `nativechat`) runs two conversations, a permission request and, for Claude, a Decision form against the real adapter with a temporary database. It stops when the reported cost reaches `AE_NATIVE_BUDGET_USD`. See the header of the file for the command.
