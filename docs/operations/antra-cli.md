# Antra CLI

Antra Desktop is the human interface; the `antra` command is the agent
interface. Both call the same application services (validation, transactions,
workflow guards and notifications). The CLI never opens SQLite, never starts a
second runtime, never reflects over Wails bindings and does not need MCP.

Code: `app/internal/handler/cli` (server, client, grants, commands),
`app/cmd/cli.go` (dispatch and application lifecycle),
`app/internal/models/actor.go` (write attribution).

## Commands

Issues are named by their numeric id or their key (for example `AEP-12`),
objectives by id or key (`AEP-OBJ-1`),
projects by id or key (`AEP`), agents by id or username, roles by id or
name.
Every command accepts `--json` (structured result or error on stdout) and
`--timeout` (default `15s`). Flags may come before or after the issue id.

| Command | Flags | Service called |
| --- | --- | --- |
| `antra --help`, `antra help` | | none |
| `antra version [--json]` | | none (build information; works without a running app) |
| `antra issue --help`, `antra issue <cmd> --help` | | none |
| `antra issue list` | `--project <id>`, `--status <s>[,<s>]` | `Records.Issues`, `Records.Agents` |
| `antra issue get <id\|key>` | | `Records.Issues`, `Records.Agents` |
| `antra issue create` | `--title` (required), `--description`, `--project <id\|key>`, `--priority`, `--repository <name\|id>` (repeatable), `--base-branch <branch>`, `--objective <key>` with `--depends-on <issue>[,<issue>]` (Lead only; `--plan <key>` is an older form), `--context <file\|->` (the context manifest, see below) | `work.Service.Save`, `memory.Service.Resolve`, `objective.Service.PlanIssue` |
| `antra issue update <id\|key>` | `--title`, `--description`, `--status`, `--priority`, `--repository <name\|id>` (repeatable, replaces the scope), `--all-repositories`, `--base-branch <branch>` (empty returns to the current branch), `--context <file\|->` (replaces the manifest; one without entries removes it), `--version <n>` | `work.Service.Save`, `memory.Service.Resolve` |
| `antra issue assign <id\|key>` | `--assignee <agent id\|username\|name\|none>`, `--reviewer <agent id\|username\|name\|none>` (at least one; an empty one is unchanged), `--version <n>` | `work.Service.Save` |
| `antra issue comment <id\|key>` | `--body` (required, at most 16 KiB), `--key <uuid>` | `workflow.Service.Comment` |
| `antra issue message <id\|key>` | `--body` (required, at most 16 KiB), `--to <username>` (default: the assignee), `--key <uuid>`; active Lead agents only; labelled, no Director authority (ADR-025) | `workflow.Service.LeadMessage` |
| `antra issue start <id\|key>` | `--continue`, `--key <uuid>`; active Lead agents only; `--fresh` and continuing work whose attempts are used up stay Director decisions (ADR-021). `--after-review` starts a planned issue whose unfinished dependencies passed independent review but were not found in the target branch; the comment names them (ADR-023) | `workflow.Service.Start` + attribution comment |
| `antra issue stop <id\|key>` | active Lead agents only (ADR-021) | `workflow.Service.Stop` + attribution comment |
| `antra issue execution <id\|key>` | read-only: phase, attempts, turns with native session ids, worktrees, reported usage | `workflow.Service.Get` |
| `antra issue conversation <id\|key>` | `--attempt <n>` (0 = every attempt), `--limit <n>` (1 to 200, default 20), `--before <message id>`; read-only, active Lead agents only (ADR-021) | `collaboration.Service.Conversation` |
| `antra documents list\|get\|history\|create\|update\|templates` | see `antra documents --help`; every agent of the grant project. `get` prints the latest revision and warns when it is not the approved one; `--approved` prints that one. `create --supersedes <key>` names the document a new one replaces, once the Owner approves it | `document.Service` (ADR-022) |
| `antra documents search <text>` | sections that hold every word (some words when none does), in the groups approved, outcomes, drafts; `--type <type>\|outcome`, `--limit <n>` (default 10, at most 50), `--approved-only`, `--all` for superseded ones too. `--json` keeps `documents` and adds `sections` | `memory.Service.Search` (ADR-028) |
| `antra documents get <reference>` | a reference from a search, such as `AEP-PLAN-1@r3#4` or the outcome `AEP-12@x83`; or a key with `--outline` or `--section <n>`. Known secret formats are taken out | `memory.Service.Read` (ADR-028) |
| `antra objective list`, `antra objective get <id\|key>` | `--project <id\|key>` for `list`; every agent of the grant project (ADR-027) | `objective.Service.List`, `Get` |
| `antra objective status <id\|key>` | read-only, every agent of the grant project: stage, orchestration and approval, then per issue its status, agents, unmet dependencies, execution phase, attempt, review and integration, and the next step with whose it is | `objective.Service.Get`, `workflow.Service.List` |
| `antra objective create` | `--title` (required), `--description`, `--scope`, `--project`; active Lead agents only. The conversation it is created in becomes its primary conversation | `objective.Service.Create` |
| `antra objective update <id\|key>` | `--title`, `--description`, `--scope`, `--reason`, `--version <n>`; Lead only. A new scope of an approved objective waits for the Owner | `objective.Service.Update` |
| `antra objective link <objective> <issue>` | `--depends-on <issue>[,<issue>]`; Lead only. Plans the issue under the approval in force; refused before an approval and while a material change waits | `objective.Service.PlanIssue` |
| `antra objective attach <objective> <document>` | Lead only; a plan and a report stay with their objective | `objective.Service.Attach` |
| `antra objective pause\|stop\|resume <id\|key>` | `--reason`; Lead only. `resume` is refused for what the Owner halted | `objective.Service.Orchestrate` |
| `antra issue integrate <id\|key>` | `--commit <sha>` (default: the tip of the target branch); Lead only. Antra compares the reviewed snapshot with the branch and names what is missing | `workflow.Service.Integrate` |
| `antra documents status\|link\|pause` | older forms of the `antra objective` commands, on the objective of a plan | as above |
| `antra documents create\|update ... --plan <key> --verdict <READY\|LIMITATIONS\|NOT_READY> --commit [<repository>=]<sha>` | a `report` document names the plan it verifies, a verdict and one full commit per repository; the commits must exist in the repository's `local_path`; the fields are refused for other types | `document.Service.Create`, `Update` |
| `antra evidence add --plan <key> --kind check\|screenshot\|note` | active agents; the agent records what it ran itself (Antra never runs the command); repository, commit and dirty come from the working directory (a worktree maps to its repository) or `--repository`; recorder and role come from the grant. Bounds: command 2 KB, caption 500 bytes, note 4 KB, output last 16 KB, image 2 MB PNG/JPEG by magic bytes (screenshot route body limit 4 MiB) | `document.Service.AddEvidence` |
| `antra evidence ci --plan <key> --pr <n> [--repository <name>]` | active agents; Antra reads the pull request's checks with `gh` on the server (provenance `ANTRA`) and counts success, failure, cancelled, skipped and pending separately | `remote.GitHub.Checks` |
| `antra evidence list\|show --plan <key> [<EV-n>]` | read-only, every agent of the grant project; `show --save <file>` writes a screenshot | `document.Service.Evidence`, `EvidenceItem` |
| `antra project list` | | `Records.Projects` (only the grant's project for a project grant) |
| `antra project get <id\|key>` | | `Records.Projects` |
| `antra agent list` | `--all` (include inactive) | `Records.Agents` |
| `antra agent get <id\|username>` | | `Records.Agents` |
| `antra role list` | `--all` (include inactive) | `Records.Roles` (id, name, status) |
| `antra role get <id\|name>` | | `Records.Roles` (adds the role instructions) |
| `antra knowledge list` | | none (reads `$ANTRA_KNOWLEDGE_DIR/index.json`; works without the socket) |
| `antra guide [topic]` | without a topic lists the guides; `context-discovery` (every role: how to find and record context), `lead-planning`, `lead-orchestration`, `lead-integration`: Antra's own playbooks, embedded in the binary, read on demand | none (works without the socket) |
| `antra knowledge show <id>...` | `--required` (every document required before engineering work, in place of ids) | none (reads the documents the index lists) |

Values match the domain model: statuses `BACKLOG, TODO, IN_PROGRESS, IN_REVIEW,
DONE`; priorities `URGENT, HIGH, MEDIUM, LOW, LOWEST, NO_PRIORITY`. The CLI
accepts `in-progress` or `in progress` for `IN_PROGRESS`.

Behaviour that comes from the services, unchanged:

- `create` makes a `TODO` issue with the desktop's defaults (isolated
  workspace, no commits, `NO_PRIORITY` unless `--priority`). The key is
  allocated by the store.
- `update` and `assign` go through `work.Service.Save`, so the execution guard
  (`WhileEditable`), the status transition table and optimistic versioning
  apply. Without `--version` the server edits the version it just read; with
  `--version` a stale edit fails with `conflict`. The runtime owns
  `IN_REVIEW`/`DONE` transitions exactly as for the desktop.
- `assign` only records the assignee; it never starts an execution. Starting
  work is a separate step: the Director in the desktop, or an active Lead agent
  through `antra issue start` (ADR-021). Both go through the same workflow
  budget, attempt and review guards.
- `comment` uses the workflow comment path (validation, idempotency by key,
  the "Done issues need reopening" and "accepting" rules). See the security
  model for what differs for agent comments.

- `--context` reads a context manifest from a file, or from stdin with `-`:

  ```json
  {"entries": [
    {"kind": "document", "ref": "AEP-PLAN-1@r3", "section": 4, "reason": "the limits to keep", "required": true},
    {"kind": "outcome", "ref": "AEP-12@x83", "reason": "what the earlier issue found"},
    {"kind": "code", "ref": "app@1a2b3c4d5e6f:internal/work/service.go", "reason": "the guard to extend"}
  ]}
  ```

  At most 30 entries, each with a reason of at most 200 bytes. Antra checks
  every reference in the issue's project, pins it to a revision, and fills in
  the digest and status; one it cannot resolve is refused by name. An edit
  without `--context` keeps the stored manifest. `issue get` prints it, a list
  of issues leaves it out.

Every successful mutation calls the desktop's issue notification
(`desktop.IssueEvents.Notify`, the `issue-execution` event), so an open
desktop refreshes the issue.

## Output and exit codes

Human output goes to stdout; errors go to stderr as `antra: <message>`. With
`--json`, results and errors are printed on stdout. Results:
`{"issues":[...]}` for list, `{"issue":{...}}` for get/create/update/assign
(`comments` included), `{"issue":"AEP-1","comment":{...},"disposition":"recorded"}`
for comment. Errors are always `{"error":{"code":"...","message":"..."}}`;
messages are the services' public messages, never internal errors.

| Exit | Codes | Meaning |
| --- | --- | --- |
| 0 | | ok |
| 1 | `timeout`, `canceled`, `internal` | other failure |
| 2 | `usage`, `invalid_argument` | bad arguments or rejected input |
| 3 | `not_running`, `not_ready` | Antra is not running, or its runtime has not started |
| 4 | `unauthorized`, `forbidden` | missing/unknown/revoked/expired token, or outside the grant |
| 5 | `not_found` | issue, project or agent not found |
| 6 | `conflict` | stale version or a state the workflow refuses |

## Transport

- The desktop listens on a unix socket `<DataDir>/antra-cli.sock` (mode
  `0600`). The data directory is created `0700` when it does not exist; an
  existing directory keeps its mode. A stale socket left by a crash is
  removed at start; a live socket or a regular file at that path is never
  replaced. The socket is removed on shutdown.
- Protocol: JSON over HTTP/1.1 (`net/http`) on the unix listener:
  `GET /v1/issues`, `GET /v1/issues/{ref}`, `POST /v1/issues`,
  `PATCH /v1/issues/{ref}`, `PUT /v1/issues/{ref}/assignee`,
  `POST /v1/issues/{ref}/comments`, `GET /v1/projects`,
  `GET /v1/projects/{ref}`, `GET /v1/agents`, `GET /v1/agents/{ref}`, `GET /v1/roles`,
  `GET /v1/roles/{ref}`.
  Unknown JSON fields are rejected.
- Limits: 256 KiB request body, 30 s per request, 32 concurrent requests,
  header/read/write timeouts. A request that outlives its deadline answers
  `timeout`.
- The server starts after the issue runtime is ready (`application.start`)
  and stops first in `application.stop`: every grant is revoked, then the
  server shuts down gracefully (`http.Server.Shutdown` bounded by
  `ShutdownTimeout`). Each request
  resolves the services through the application's `readyRecords`,
  `readyWork` and `readyIssues` accessors and answers `not_ready` while they
  are unavailable.
- The client reads `ANTRA_CLI_SOCKET` and `ANTRA_CLI_TOKEN`. A missing socket
  variable, a missing socket file or a refused connection exits 3 with
  "Antra is not running". SIGINT/SIGTERM cancel the request.
- Dispatch: the desktop binary is also the CLI. `cmd.Run` runs the CLI before
  loading configuration when `filepath.Base(os.Args[0])` is `antra` or the
  first argument is `issue`, `project`, `agent`, `role` or `version`. That path opens no database and
  does not start Wails.
- PATH: at startup the desktop creates `<DataDir>/bin/antra` (directory
  `0700`) as a symlink to `os.Executable()`. The macOS bundle ships
  `Antra.app/Contents/Resources/bin/antra` -> `../../MacOS/Antra`, created by
  `app/tools/package-macos.sh` before the bundle is sealed; `BinDir` prefers it.

## Integration contract

```go
package cli

type Scope struct { AgentID int64; AgentName string; ProjectID int64; Label string }
type Credentials struct { Socket, Token string }
func (c Credentials) Env() map[string]string // ANTRA_CLI_SOCKET, ANTRA_CLI_TOKEN
func NewGrants(socket string) *Grants
func (g *Grants) Issue(scope Scope, ttl time.Duration) (Credentials, func()) // func revokes; ttl <= 0 means 12h
func (g *Grants) RevokeAll()
func BinDir(dataDir string) string // directory to prepend to PATH
func SocketPath(dataDir string) string
```

The application owns one `*cli.Grants` (`application.grants`, accessor
`application.CLIGrants()`) and the PATH directory (`application.CLIBinDir()`).
A native session launcher issues one grant per session from the server-side
identity of the agent it starts, merges `Credentials.Env()` into the session
environment, prepends `CLIBinDir()` to `PATH`, and calls the revoke function
when the session ends.

Wired today: **agent chats** (`RunAgentContextChat`). When the CLI server is
serving (`application.cliReady`), the chat service passes the ACP pool an
environment function. The pool calls it once when it starts the adapter
process for that agent and project, so the grant is scoped to the agent id
and project the runtime resolved, never to anything the agent typed. The
grant is revoked when that adapter process shuts down (idle timeout, Stop
that kills it, app shutdown) and, as a backstop, by `RevokeAll` at stop.
The first prompt of a new session opens with two sentences: the agent's role
and what the CLI is for, with the name of the `context-discovery` guide, then
the rule to run `antra knowledge show --required` before engineering work. A
Lead is also told how planning starts. The opening stays within 1,000 bytes for
every role. The token itself is never put in a
prompt. Engineering knowledge is not injected: the chat service writes the
role's selected documents and an `index.json` (bootstrap documents marked
`required`) to one directory per conversation under the cache directory and
sets `ANTRA_KNOWLEDGE_DIR` for the adapter process. Follow-up turns in a live
or resumed native session send the Owner's text alone. When the CLI server is
not serving, the opening names that directory instead. See
`docs/v2/evidence/context-efficiency-audit.md` for the measured effect.

Not wired yet: the Director console (`RunPrompt`, no agent identity) and
issue executions (they keep using the embedded MCP with turn-bound tokens).

## Security model

- **Grants.** Tokens are 32 random bytes from `crypto/rand`
  (base64url, 43 characters), held only in memory as SHA-256 digests and
  compared in constant time. They expire (default 12 h), can be revoked one by
  one, and are all revoked at shutdown; they never survive a restart. Tokens
  are never logged or printed; the audit log line per request records the
  operation, agent id/name, label, grant project and outcome.
- **Identity comes from the grant.** No command takes an actor, author,
  agent or project-of-the-caller argument. The server reads the agent from
  the grant.
- **Agents are never the Owner.** Every CLI request runs with
  `models.WithActor(ctx, models.ActorRuntime)`. Issue creation and status
  activities and comments made through the CLI are stored with actor
  `RUNTIME` (shown as "System" on the board); desktop writes keep the
  default `HUMAN`. An agent comment is recorded on the issue only: it is not
  delivered to the execution's agents as a Director message and it never
  relaunches an execution that waits in review (both remain Director powers
  in the workflow service).
- **Project scope.** A grant with `ProjectID != 0` can list, read, create in
  and change only issues of that project; anything else answers `forbidden`
  (exit 4). `create` defaults to the grant's project.
- **Projects, agents and roles** are read-only. Roles, like agents, are
  global in the domain model, so `role list|get` show every role to every
  grant.
- **Projects and agents** are read-only. `project list|get` follow the same
  project scope. The team is global in the domain model, so `agent list|get`
  show every agent to every grant (id, username, name, role name, harness,
  status; no knowledge paths or model settings).
- **All-projects grants (`ProjectID == 0`)**, used by the Director console or
  an all-projects agent chat, may read and change issues of every project,
  still attributed to `RUNTIME`, but `create` must name `--project`
  explicitly so an issue never lands in a project by accident. This is the
  narrowest rule that keeps the console useful; issue a project grant
  whenever the session belongs to one project.
- **Token visibility (accepted risk).** The token is in the adapter
  process environment, so every child process the agent starts inherits it,
  and the agent can print it with `env`, which would place it in tool output
  and chat history. Any credential an agent can use is readable by that
  agent; the controls are scope (one agent, one project, never Owner
  credentials), server-side authorization, the audit log, and revocation when
  the adapter process ends. A follow-up can shorten the lifetime further or
  default grants to read-only.
- **What agents cannot do through the CLI:** start or stop an execution unless
  the agent is an active Lead (ADR-021); accept an execution or choose its delivery; move an issue into a runtime-owned status; complete an issue
  manually or reopen a Done one; change projects, agents, roles, settings, knowledge or budgets;
  authorize deliveries; act as the Director; read or mint tokens.

## Capability matrix

| Module | Existing binding / service | Proposed CLI command | Side effects | Status |
| --- | --- | --- | --- | --- |
| Issues | `ListWorkingIssues` / `Records.Issues` | `antra issue list` | none | implemented |
| Issues | `ListWorkingIssues` (one issue) / `Records.Issues` | `antra issue get` | none | implemented |
| Issues | `SaveWorkingIssue` (new) / `work.Service.Save` | `antra issue create` | new issue, CREATED activity (RUNTIME), desktop notify | implemented |
| Issues | `SaveWorkingIssue` (edit) / `work.Service.Save` | `antra issue update` | issue version bump, STATUS_CHANGED activity (RUNTIME), notify | implemented |
| Issues | `SaveWorkingIssue` (assignee, reviewer) / `work.Service.Save` | `antra issue assign` | assignee and reviewer change, notify; no execution start | implemented |
| Issues | `CommentOnIssue` / `workflow.Service.Comment` | `antra issue comment` | comment + COMMENTED activity (RUNTIME), notify; on Done issues the comment is recorded without delivery, reopening or execution changes, and the issue stays Done. | implemented |
| Issues | `CompleteIssueManually` / `work.Service.CompleteManually` | `antra issue complete` | forces DONE with a Director reason | not exposed: a Director override |
| Executions | `StartIssue` / `workflow.Service.Start` | `antra issue start` | launches native turns, spends budget; attribution comment (RUNTIME) | implemented for active Lead agents only (ADR-021) |
| Executions | `StopIssue` / `workflow.Service.Stop` | `antra issue stop` | cancels running turns; attribution comment (RUNTIME) | implemented for active Lead agents only (ADR-021) |
| Executions | none (no desktop binding) / `workflow.Service.LeadMessage` | `antra issue message` | stores an AGENT message from the Lead and delivers it like a Director comment; starts one revision turn on IN_REVIEW; never resets review rounds | implemented for active Lead agents only (ADR-025) |
| Executions | `AcceptIssue`, `AcceptIssueWithDelivery` / `workflow.Service.Accept*` | none | human acceptance | not exposed: human acceptance boundary |
| Executions | `GetIssueExecution`, `ListIssueExecutions` / `workflow.Service.Get/List` | `antra issue execution` (get only) | none | implemented (get); list not yet |
| Executions | `ListAttemptSummaries`, `GetExecutionTrace` / tracer | `antra execution trace` | none | not yet |
| Conversations | `IssueConversation` / `collaboration.Service.Conversation` | `antra issue conversation` | none | implemented for active Lead agents only, scoped by the issue's project (ADR-021) |
| Messages | `SendConversationMessage` / `workflow.Service.SendConversationMessage` | none | Director message to running agents | not exposed: Director message; agents use MCP `send_message` inside executions |
| Messages | MCP `send_message`, `read_messages`, `submit_review` (turn principal) | none | execution mailbox | not exposed: already served by the embedded MCP with turn-bound tokens |
| Projects | `ListProjects` / `Records.Projects` | `antra project list\|get` | none | implemented (read-only) |
| Projects | `SaveProject`, `SelectProject`, `ScanProjectFolder`, `DetectProjectTools` | none | project configuration | not exposed: Director configuration |
| Repositories | `SaveProject` repositories, `BrowseRepository`, `CurrentRepository`, `SaveChatRepository` | none | local paths, dialogs | not exposed: desktop-only and path selection |
| Agents | `ListTeamAgents`, `ListInactiveTeamAgents` / `Records.Agents` | `antra agent list\|get` | none | implemented (read-only) |
| Agents | `TeamAgentActivity` / `Records.AgentActivity` | `antra agent activity` | none | not yet |
| Agents | `SaveTeamAgent`, `SetTeamAgentActive`, `DeleteTeamAgent` / `team.Service` | none | team configuration | not exposed: Director configuration |
| Agents | `ScanAgent`, `ListAgentModels`, `InstallAdapter`, `CheckEnvironment`, `Discover*` | none | probes, installs | not exposed: environment administration |
| Roles | `ListRoles` / `Records.Roles` | `antra role list\|get` | none | implemented (read-only) |
| Roles | `SaveRole`, `SaveRoleSkillExclusions`, `PreviewRoleLaunch`, `PreviewExecutionContext` | none | role configuration | not exposed: Director configuration |
| Knowledge | the role's selected documents, written per conversation (`index.json`) | `antra knowledge list\|show` | none | implemented (agent chats; read-only, local files) |
| Knowledge | `SaveKnowledge`, `DeleteKnowledge`, `SyncKnowledgeSource`, `ImportJSON`, `SyncRepository`, `LoadLocal`, `ReadEntry`, `ListGitRefs` | none | permanent knowledge | not exposed: permanent knowledge approval boundary |
| Deliveries | `IssueDelivery`, `IssueDeliveryHistory`, `ProjectDeliveries`, `PullRequestStatus`, `PreviewDelivery` | `antra delivery get\|list` | none (PR status reads the provider) | not yet |
| Deliveries | `RetryDelivery` / `delivery.Service` | none | remote git operations | not exposed: delivery authorization is the Director's |
| Usage / budget | `ChatUsage`, budget in `Settings`/`SaveDesktopSettings`, execution spend | `antra usage` (read-only) | none | not yet; changing budgets is not exposed |
| Console | `RunPrompt`, `StopPrompt`, `RunAgentContextChat`, `ChatHistory`, `RecordChatNote`, `OpenTerminal` | none | native harness sessions | not exposed: the CLI runs inside those sessions |
| Settings | `Settings`, `SaveDesktopSettings`, `SaveHarnessPaths` | none | application settings | not exposed: Director configuration |

## Known limitations

- Agent identity is not persisted on issue records: the domain model's
  `Actor` is `HUMAN` or `RUNTIME` (enforced by a SQLite CHECK), so CLI writes
  are stored as `RUNTIME` and the agent id/name appear only in the audit log
  and the response. Persisting the agent needs a schema change (an `AGENT`
  actor plus an agent reference) and is left for a follow-up.
- The desktop reloads the board on the notification only when the issue has
  no execution or its execution phase changed. A CLI edit of an issue with an
  unchanged execution refreshes the execution panel but not the board card
  until the next board load.
- `list` and `get` read all issues through `Records.Issues`, as the desktop
  board does; there is no server-side pagination yet.
