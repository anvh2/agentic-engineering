# M1 stabilization audit and handover

Start at master `04cb3947baf4260d3699489abf96f6fc9658b303` (PR #154). The program runs on `qa/m1-stabilization`. Use `git log master..HEAD` for the verified increments. Final release acceptance belongs to the owner.

## Strategy and coverage

Run the least expensive independent oracle that can falsify each claim. Assign one file area per investigator. Preserve a failing assertion or measurement, verify the change independently and reuse the combined race and integration results. Keep expensive desktop, packaging, soak and native exercises separate from unit CI. Use isolated SQLite databases, Git repositories and synthetic agents. Stop each experiment on timeout or an unmet prerequisite.

| Risk and entry point | Existing evidence or oracle | Next uncovered boundary |
| --- | --- | --- |
| Wails board, project changes and issue submission | Frontend tests, AgentMock desktop fixture | Two active cards, durable statuses, repeated interactions |
| Agent/reviewer loop and tool availability | Execution state machine, environment doctor, AgentMock sockets | Runtime stop during blocked process I/O, environment failure after launch |
| Native session and process ownership | Process fixtures, stop/retry/crash tests | Stalled persistent transport and disposal |
| Chat, replay and resource consumption | Transcript assembly, SQLite persistence and desktop sampling | Fragmented replies, historical retained state, idle process tree |
| Token, model request and cost attribution | Provider fixtures and AEP-12 records | Missing counters across turns, unmeasured work |
| Workspace and delivery | Isolated Git fixtures, policy and snapshot checks | Concurrent retry, failure between external effect and persistence |
| Data integrity | SQLite migration and recovery fixtures, tagged DuckDB suite | Interrupted or incomplete migration history |
| MCP/OTLP, telemetry and privacy | Authenticated loopback tests, revocation, bounded ingress, redaction | Release-profile regression checks, dependency scans |
| Host compatibility | macOS arm64, Go 1.26.11, Node 22.23.2 | Other architectures, packaged WebView and isolated 8/16 GB machines |

## Threat model

The desktop owner controls acceptance and delivery policy. Agents receive a scoped turn identity. Repository content, tool results and remote Git providers are external inputs. The desktop bridge, loopback MCP and OTLP handlers, native child processes, Git adapter and database each cross a trust boundary. Protect worktree contents, reviewed snapshot identity, execution credentials, evidence integrity and the usage ledger. Review host and bearer validation, scope revocation, redaction, input limits, worktree isolation and policy gates. Check existing defensive assertions using synthetic credentials and fixtures.

## Cycle 1 · CI discovery

Source `04cb394`. Comparing the macOS workflow with the package test directory showed 6 of 8 frontend files scheduled. Reviewer independence and saved skill exclusions were missing (#163). CI now uses the package's existing discovery command. Locked install, typecheck, all eight files, production frontend build, Go vet and both Python efficiency tests passed locally. Vite emitted its existing bundle-size warning (692.66 kB raw JS). These checks exercised a macOS arm64 development host. Packaged interaction, the Go race suite and remote CI are separate gates.

## Independent verification queue

Run the combined suites on the revision recorded in the latest checkpoint. For independent Claude verification, start with the changed behavior and named test in each cycle, compare its red/green evidence, then choose a residual case from the matrix. Do not repeat unchanged suites with matching revision evidence. Native provider usage, workstation RAM budgets and owner acceptance require separately recorded evidence.
