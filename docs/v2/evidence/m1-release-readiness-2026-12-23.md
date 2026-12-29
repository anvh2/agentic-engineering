# M1 release readiness (2026-12-23)

Status words: **PASS** (ran, with evidence), **FAIL**, **BLOCKED** (could not run), **NOT RUN**, **OWNER VERIFICATION REQUIRED** (needs your Mac, your accounts, or paid inference). Nothing here claims a test passed that was not run.

## 1. Executive summary

- **Verdict: CONDITIONAL GO** for the automated scope, with the CI result of section 11 (every job that got a runner is green at the final code; the two macOS-only jobs were cancelled for lack of a runner) and the Owner items of section 14. It is **not GO**: native acceptance (real Claude and Codex runs, real xterm in the app window, release artifact launch) has not been done, and the macOS-only CI jobs get a runner only intermittently: `macOS vet, scan and desktop build` passed at `bb8eb290` but was cancelled without running at `ed2a576b`; the `package` job passed at `7256ccd5` and was cancelled at `bb8eb290` and `ed2a576b`.
- **Starting point:** PR #220 head `bb8eb290` (the Owner's terminal and file search commit) was red in CI with two real failures that would also have blocked the PR: the new terminal package broke the production layer boundary and its shell launch was not registered in the launch-site guard.
- **Fixed and pushed this session (4 commits, section 6):** the two guard failures; a leak where `cmd &` survived closing the integrated terminal; Ctrl+P, Ctrl+J and Ctrl+K typed in the shell being taken by the app; stale generated Wails bindings.
- **Not fixed, needs you:** Direct Chat has no budget check (CX-1); the macOS CI runner problem; the Owner decisions in section 14.
- **No P0 found.** No P1 remains open that I know of. Findings are listed in section 4.
- **No native inference, no paid inference, no restart or kill of your app** (it was reloaded by `wails dev` when I edited Go files, which you accepted).

## 2. Audited commit

- Final candidate: **`76253c3d7343ce50b297d3d1c6806ba27bcc31da`** (`hardening/m1-alpha3`), pushed to PR #220. Commits this session, oldest first:
  1. `ed2a576b` fix(workspace): move the terminal manager into the service layer
  2. `818f1660` fix(workspace): end background jobs when the integrated terminal closes
  3. `bdfdf044` chore(bindings): regenerate the Wails bindings for the Workspace file and terminal methods
  4. `76253c3d` fix(workspace): leave Ctrl+P, Ctrl+J and Ctrl+K to the shell inside the terminal
- This document and the three other documents of this audit are committed after `76253c3d`; they change no code, so the code under test is `76253c3d`. If a later commit changes code, this section and section 11 are wrong for it.
- Baseline at session start: HEAD `bb8eb290` = `origin/hardening/m1-alpha3`, nothing unsynced; the working tree held only regenerated Wails bindings (from your `wails dev`), which are now committed as `bdfdf044`. Four old stashes exist and were not touched. Four prunable worktree entries and `.worktrees/m1-final-staging` were not touched.

## 3. Requirement coverage matrix

The detailed 30-row matrix is `m1-hardening-uat-traceability.md` (R1.1 to R6.3, A-xx, QA-xx). This table maps the mission areas to evidence from this session. "Existing tests" are named in the cited files; this session ran the ones marked.

| Area | Expected behavior | Implementation | Existing test coverage | Missing coverage | Verification this session | Status | Evidence |
|---|---|---|---|---|---|---|---|
| 4.1 Lifecycle: start, migrations, shutdown, recovery | Clean start on new and upgraded DBs; graceful stop; crash recovery without auto-resume | `cmd/application.go`, `store/sqlite/upgrade.go`, `workflow/recovery.go` | `store/sqlite` (CI job), `tests/recovery`, `cmd` tests | Real window start, white screen, app lock on a real launch | `tests/recovery` ran locally (136 s); SQLite store race green in CI at `ed2a576b` | PASS (automated); launch **OWNER VERIFICATION REQUIRED** (checklist A) | section 9 |
| 4.2 Project, repository, workspace | Link, unlink guards, worktrees, file browser, search, terminal | `service/project`, `external/workspace`, `handler/desktop/workspace_*` | many (see traceability R2, R3.3) | Terminal job cleanup, shell keys (found missing) | New tests added and passing; handler, mockisolation, boundary suites ran | PASS (automated) after fixes; real xterm **OWNER VERIFICATION REQUIRED** (checklist B, C) | F-1..F-5 |
| 4.3 Team and agent configuration | Effective config applied at launch; unsupported settings not shown as working | `agent.ResolveLaunch`, `launch.effective`, `RequireSkillExclusions` | `launch_config_test.go`, `native_profile_test.go`, mockisolation | Native enforcement | Not re-run beyond CI; DuckDB `launch.effective` suite ran locally | PASS (mock); native **OWNER VERIFICATION REQUIRED** | capability audit section 8 |
| 4.4 Knowledge | Manifest-first, checksums, per-role | `service/knowledge` | `tests/knowledge`, `context_test.go`, `TestAgentChatPromptBudget` | Historical saving not reproducible | `TestBootstrapPayloadAudit`, prompt budget ran | PASS (deterministic); benchmark claim **OWNER decision** | capability audit section 6 |
| 4.5 Issue lifecycle | Single launch per trigger, valid transitions, retry caps | `workflow/start.go` | `TestRepeatedStartRequestRunsOnce`, `TestConcurrentControlsLaunchOneTurn`, retry rounds | none found | 28 execution tests ran locally (300 s) | PASS | section 9 |
| 4.6 Chat and conversations | No lost or misattributed messages; stop and resume | `service/collaboration/chat` | `tests/chat`, watchdog, permission tests | Native streaming, real permission cards | `tests/chat` budget test ran; CI shards green at `ed2a576b` | PASS (automated); native **OWNER VERIFICATION REQUIRED** | checklist D1, D2 |
| 4.7 Execution orchestration | State machine, handoff, cancel, timeout, no orphan | `workflow`, `runtime`, `acpclient/pool.go` | `tests/execution` (about 70 files) | Native adapters | Same 28 tests; CI shards green at `ed2a576b` | PASS (automated) | section 9 |
| 4.8 Native ACP runtime | Handshake, resume, cancel, errors | `external/acpclient`, `external/agent` | package tests, fake adapters | Real Claude and Codex | macOS arm64 packages ran locally and passed; one CI failure not reproduced | PASS (fake adapter); native **OWNER VERIFICATION REQUIRED** | F-6 |
| 4.9 Budget and resource safety | HARD at turn boundary; no idle inference; bounded timers | `observability/budget`, `workflow/budget.go`, pool idle timer | `hard_budget*_test.go`, `stop_cause_test.go`, pool tests | Direct Chat budget | Tests ran; timer inventory read | PASS for issue executions; **gap CX-1** in Direct Chat | section 8 |
| 4.10 Delivery | Group, retry without rerunning agents, unlink guards | `service/delivery` (cannot import workflow) | delivery tests, `issue_delivery_*` | Real GitHub | CI shards green | PASS (fixtures) | traceability R2.2 |
| 4.11 Code review | Evidence, verdicts, stale evidence | `workflow/review.go`, tracer | `review_*` tests | Visual large diff | CI shards green | PASS (automated) | traceability |
| 4.12 Observability and DuckDB | One `launch.effective` per turn; allowlist intact; no false "incomplete" | `store/duckdb/validate.go`, `workflow/launch_evidence.go` | `launch_evidence_test.go`, `validate_test.go`, `tests/execution` DuckDB | none | Real DuckDB suites ran locally: store, integration, `tests/execution -run DuckDB` (62 s) | PASS | section 9 |
| 14.1 Terminal and file search | See checklist | `service/project/terminal`, `handler/desktop` | terminal and handler tests | Real xterm, native UI | Real PTY with real zsh on macOS arm64 ran under `-race`; mock UI tests | PASS (PTY and mock UI); **OWNER VERIFICATION REQUIRED** (checklist B, C) | F-3, F-4 |
| 14.2 Bindings and dependencies | Bindings match Go and allowlist; lockfile install; audit | `cmd/wails_bindings_test.go` | allowlist test | Tracked bindings were stale | `npm ci` in a scratch copy, typecheck, 48 frontend tests, build; `npm audit`; `govulncheck` | PASS | F-5, section 9 |
| 14.4 Visual acceptance | Fonts, overflow, focus | frontend | `tests/e2e` mock harness | Real window | Not run (no screenshots taken) | NOT RUN; **OWNER VERIFICATION REQUIRED** | checklist A, B |
| 14.5 Artifact and rollback | Artifact from exact SHA; launch on temp dir; backup and upgrade | `tools/ldflags.sh`, `package-macos.sh` | CI `package` job with launch smoke | Visual white-screen check, upgrade on a copy | CI `package` job PASS at `76253c3d` (ad hoc signed, 20 s launch smoke on a scratch data directory). Local scratch build from a clone at `76253c3d`: arm64, `io.github.anvh2.antra`, revision stamped exact, `modified=false`, 82 MB, embedded frontend contains the terminal panel. I did not launch it myself (see below) | PASS (build and 20 s smoke); window rendering and upgrade **OWNER VERIFICATION REQUIRED** | checklist A and Rollback |

Launch of the locally built artifact: my attempt to run the binary with a temporary profile was refused by the session's permission classifier, so I did not launch it and tried no other way. The CI launch smoke above covers "stays up for 20 seconds"; it does not look at the window, so a white screen is still unchecked. The exact commands are in the checklist, Part A.

## 4. Findings by severity

| ID | Sev | Finding | Status |
|---|---|---|---|
| F-1 | P1 | `TestProductionDependencyBoundaries` failed at `bb8eb290`: `handler/desktop` imported `external/workspace/terminal` across a layer boundary. CI shard 1/6 red | **Fixed** `ed2a576b` |
| F-2 | P1 | `TestEveryHarnessLaunchSiteIsGuarded` failed: the terminal's `exec.Command` for the shell was not in the launch-site registry. CI shard 6/6 red | **Fixed** `ed2a576b` (registered as an Owner-opened interactive tool). Judgment call, see section 5 |
| F-3 | P2 | Closing the integrated terminal left background jobs (`cmd &`) alive. Antra started them and no longer tracked them; a crashed app's watcher could not find them either | **Fixed** `818f1660` |
| F-4 | P2 | In Workspace, Ctrl+P and Ctrl+J were taken by the app even inside the terminal (file search opened; terminal hid) and Ctrl+K opened quick actions. They are shell editing keys | **Fixed** `76253c3d` |
| F-5 | P3 | Tracked Wails bindings lacked the Workspace file and terminal methods that the allowlist test lists | **Fixed** `bdfdf044` (regenerated by `wails dev`, not hand edited) |
| F-6 | P3 | `TestACPModelResumeWithoutOptionsStartsAVerifiedFreshSession` failed once on the GitHub macOS runner at `bb8eb290` ("peer disconnected before response"). Not reproduced: 15 runs plus 120 runs under CPU load with `-race`; macOS tests green at `ed2a576b` | **Open, unreproduced.** Treated as a runner flake. If it recurs on the final head it is a real defect to investigate in the fake adapter or pool |
| F-7 | P2 | Direct Chat has no budget check; the app budget covers issue executions only | **Open**, Owner decision (CX-1) |
| F-8 | P3 | Hidden terminal still polls the backend every 700 ms while the Workspace page is open | **Open**, not changed (low cost: it reads an in-memory buffer) |
| F-9 | P3 | Starting a terminal immediately after another is closed relies on call order that Wails does not guarantee; it needs a human-speed gap to be safe. Not reproduced, theoretical | **Open**, not changed (speculative) |
| F-10 | Info | The terminal shell is `zsh -f -i`, so your `.zshrc` is not read (no aliases, nvm, prompt) | By design; Owner may want otherwise |
| F-11 | Info | 2 high `npm audit` findings, both dev-only (`jsdom` to `parse5`); production audit reports 0 | Accepted risk, test tooling only |
| F-12 | Info | The macOS jobs are cancelled after 15 minutes when no runner is assigned (intermittent) | Infrastructure; see section 11 |

## 5. Root causes and judgment calls

- **F-1:** the Owner's terminal package was placed in `internal/external/` but is a stateful manager used only by a handler; handlers may import services, not adapters (`tools/dependencies.go`). Moved to `service/project/terminal` (no behavior change). It now imports `external/agent` for process tracking, which services may do.
- **F-2:** the launch-site test requires either a `NativeLaunchAllowed` guard or an explicit allowlist entry with a reason. I added the entry ("the Owner-opened interactive shell, never a harness") instead of guarding it, because the guard returns an error in AgentMock builds and the terminal is not a harness. If you prefer the terminal to be unavailable in mock builds, change the entry to a guard call. This is a policy choice, not a mechanical fix.
- **F-3:** a terminal hangup reaches only the foreground job, and the shell was killed before it could signal its own jobs. The fix records descendants (`ProcessTree`, same as native launches) before the kill and ends what is left. On non-macOS the process table is unavailable, so the background-job test skips there and the macOS CI job now runs the package. Limit: jobs a shell orphans less than 5 seconds before the shell itself exits on its own are not recorded.
- **F-4:** the window-level capture handler treated Ctrl like Command. Inside the terminal panel only Command is an app key now.

## 6. Implemented fixes and regression tests

| Fix | Test added or used |
|---|---|
| F-1, F-2 | existing `TestProductionDependencyBoundaries`, `TestEveryHarnessLaunchSiteIsGuarded` (unchanged; they failed and now pass); allowlist entry in `tests/mockisolation/launchsites_test.go` |
| F-3 | new `TestStopEndsForegroundAndBackgroundJobs` in `service/project/terminal/terminal_test.go`. It failed before the fix (`background job outlived the closed terminal`) and passes after, 3 runs under `-race` |
| F-4 | extended `tests/productivity-ui.test.mjs`: Ctrl+P, Ctrl+J, Ctrl+K typed in the terminal are not intercepted. It failed on `p`/`j` conditions before the guard in `workspace.tsx` and on `k` before the guard in `quick-actions.tsx` |
| F-5 | existing `cmd/wails_bindings_test.go` allowlist; frontend typecheck and tests with the regenerated bindings |
| CI | `ci.yml`: macOS job also runs `./internal/service/project/terminal` |

## 7. Test commands and results (local, macOS arm64, `GOTOOLCHAIN=go1.26.12`, Apple Silicon)

| Command | Result |
|---|---|
| `gofmt -l $(git ls-files '*.go')` | clean |
| `go vet ./...`; `-tags integration ./tests/collaboration`; `-tags nativeacceptance ./tests/...`; `-tags agentmock . ./cmd/... ./tests/mockisolation`; `go build -tags agentmock ./...` | all clean |
| `go test -race ./tools ./tests/mockisolation ./internal/handler/desktop ./internal/service/project/...` | PASS |
| `go test -race -tags agentmock ./tests/mockisolation`; `-run Mock ./cmd/` | PASS |
| `go test -race ./internal/external/agent ./internal/external/acpclient ./internal/service/project/terminal` (macOS CI job's packages) | PASS (37 s, 10 s, 2 s) |
| `go test -race -run TestSeedDependencies ./internal/external/workspace` | PASS |
| `go test -race -count=60 -cpu 1,4 -run TestACPModel ./internal/external/acpclient` under CPU load | PASS (231 s) |
| `go test -race -tags duckdbintegration ./internal/store/duckdb ./tests/integration/duckdb` and `-run DuckDB ./tests/execution` | PASS (2 s, 8 s, 62 s) |
| `go test -race ./tests/recovery` | PASS (136 s) |
| 28 execution tests (hard budget, fail-closed budget, stop, stop cause, control storm, fresh, retry rounds, turn handoff, review independence and interruption, session bootstrap, telemetry resilience, deactivated agent) | PASS (300 s) |
| `go test ./tests/knowledge -run TestBootstrapPayloadAudit` (two pack revisions); `./tests/chat -run TestAgentChatPromptBudget` | PASS |
| `govulncheck -tags desktop ./...` | 0 vulnerabilities affect the code (1 in imported package and 1 in a required module are not called) |
| Scratch copy of `app/frontend`: `npm ci`, `npm run typecheck`, `npm test` (48 of 48), `npm run build`, `npm audit --omit=dev` | PASS; production audit 0; dev audit 2 high (F-11) |
| `wails build -skipbindings -ldflags "$(tools/ldflags.sh)"` in a clone at `76253c3d` | PASS (15 s build); artifact checked read-only |

NOT RUN locally: the complete `go test -race ./...` and the full `tests/execution` suite (CI runs both and exceeds 20 minutes under `-race`); `golangci-lint` (CI job); real-account native runs.

## 8. Performance and resource-safety evidence

- **Timers and workers:** every production timer or ticker was listed by search: chat silence watchdog, ACP pool idle timer, process-tree recorder tick (5 s, only while a tracked process exists), execution duration and silence guards, delivery redrive with capped exponential backoff. None starts a model turn. Delivery cannot import the workflow (`tools/dependencies.go`), so it cannot start agents.
- **Idle inference:** nothing in Antra starts a turn without an Owner action or the fixed order of an execution. Pool idle expiry closes sessions (`TestACPPoolKeepsThenExpiresIdleSession`). Provider-side activity of processes you start yourself cannot be seen by Antra.
- **Caps:** 3 attempts, 3 review rounds; HARD budget refuses before the next turn and fails closed when spend or the harness cost is unmeasurable.
- **Terminal:** one shell at a time; 256 KiB output buffer, drained on read; input capped at 64 KiB per call; sizes bounded (2 to 500 columns, 2 to 300 rows); shell and descendants ended on close, repository switch (frontend unmount), and app shutdown (`OnShutdown`); after a crash the process watcher can now find them.
- **File search:** at most 20,000 entries visited and 10,000 files returned, depth 32, names only, `os.Root` confinement, no symlinks, hidden, dependency, build or key-like names. Truncation is reported.
- **No before/after performance change was made**, so none is claimed. No memory growth or goroutine-leak soak was run; that is NOT RUN.

## 9. Evidence locations

Local run outputs are in this session's transcript; the scratch build and logs are under the session's scratchpad and are temporary. The reproducible commands are in section 7.

## 10. Native runtime verification gaps (all OWNER VERIFICATION REQUIRED)

Real Claude and Codex handshake, session resume, permission cards, streaming and cost reporting; real xterm rendering, focus, paste and resize in the app window; launch of the release artifact on a clean profile and database upgrade on a copy; Finder-launch PATH; the native process watcher after a real crash; signed and notarized packaging (D-2); visual acceptance of all screens. The minimal path is `m1-owner-acceptance-checklist.md`.

## 11. CI status by exact SHA

| SHA | Result |
|---|---|
| `bb8eb290` (start) | FAIL: Go race shard 1/6 (F-1), shard 6/6 (F-2), macOS tests (F-6). macOS vet, scan and desktop build **PASS** (9 steps, includes `go vet`, govulncheck and the production desktop build); `package` CANCELLED (no runner, 15 min); DuckDB integration PASS |
| `ed2a576b` | Go lint, vet and build PASS; Go race shards 1 to 6 PASS; SQLite store race PASS; macOS tests PASS; frontend PASS; secret scan PASS; DuckDB integration PASS; **macOS vet, scan and desktop build: CANCELLED after 15 min, no steps ran**; **package: CANCELLED** (same reason); aggregate "Project checks" FAIL because of those |
| `76253c3d` (final code) | Go lint, vet and build PASS; Go race shards 1 to 6 PASS; SQLite store race PASS; frontend and efficiency tools PASS; secret scan PASS; DuckDB integration PASS; **macOS alpha release `package` PASS** (desktop build, ad hoc signed bundle, launch smoke: "Antra.app stayed up for 20 seconds with a scratch data directory", internal test DMG uploaded); **macOS tests CANCELLED and macOS vet, scan and desktop build CANCELLED** (no runner after 15 min, 0 steps, also after one rerun at 17:48 UTC); aggregate "Project checks" FAIL because of those two |

CI RESULT FOR `76253c3d`: **not a full green**. Every job that got a runner passed, and the two macOS-only jobs did not run. The macOS test packages and vet were run locally on arm64 instead (section 7). The commit that adds these documents is docs-only and is not the evidence for this verdict.

A cancelled job is not a pass. Runner availability is intermittent: `macOS vet, scan and desktop build` ran and passed at `bb8eb290` and was cancelled after 15 minutes without a step at `7256ccd5` and `ed2a576b` (the `a8d5626f` run was cancelled earlier by a newer push); `package` passed at `7256ccd5` and was cancelled at `bb8eb290` and `ed2a576b`. Local equivalents ran for the final code (vet, govulncheck, desktop build from the exact SHA); they are not a CI verdict. A rerun of the cancelled jobs on the final head is the way to close this.

## 12. Remaining risks

- Native runtime, terminal UI and release artifact are unverified on a real Mac (section 10).
- The macOS vet and package CI jobs are cancelled for lack of a runner on some heads; the signed package path (D-2) is unverified.
- F-6 may recur on the macOS runner.
- Direct Chat spend is not capped by the app budget (F-7).
- The manifest-first token saving claimed in older evidence does not reproduce on current packs (capability audit section 6).
- The machine's engineering-knowledge checkout is on `feat/lean-engineering-efficiency`; its local `main` is a stale `0.2.0` manifest this build cannot load. Antra's behavior depends on which pack revision the Owner connects.

## 13. Accepted limitations (from existing decisions, unchanged)

C-02 and C-05 (CLI only in Direct Chat), A-01 (pre-057 database reset with backup), A-04, A-11, A-16, A-17 (P2 open items in the traceability matrix), Codex has no cost reporting so HARD refuses it (A-06), Codex per-role exclusions are recorded as unenforced unless you turn on `RequireSkillExclusions`. Pending your acceptance as listed in section 14.

## 14. Owner decisions

Nothing below was decided or changed by me.

| ID | Decision | State |
|---|---|---|
| D-1 | Network access and private dependencies inside runs | open; runs stay offline; preflight warns |
| D-2 | `macos-signing` secrets and environment restriction | open; signed path unverified |
| D-3 | Keep or hide "Always allow" in Chat | open |
| D-4 | Release name (suggested `v0.1.0-alpha.4`), chat knowledge on demand versus inline, accept C-02 and C-05 | open |
| D-5 | Isolation from your own MCP servers, hooks and plugins | open (recommended: show what loads first) |
| D-6 and QA-018 option 2 | Worktree location | open; recommended keep for M1 |
| Per-role MCP and plugin exclusions on Codex | not enforced; recorded in launch evidence | open |
| Historical token and cost benchmarks | do not reproduce on current packs | open; re-benchmark needs native runs |
| Native runtime and Optimized mode quality | not measured | open |
| New: F-2 policy (terminal registered as a tool instead of guarded) | judgment call by me | please confirm |
| New: CX-1 Direct Chat budget scope | enforce or state "issue only" | open |
| New: naming of Playbooks and Context Handoff pages | see capability audit | open |
| New: terminal shell reads `.zshrc` or not | `zsh -f` today | open |

Evidence that may let you close a decision: none of the above was resolved by new evidence this session, except that the benchmark item should not be closed on the old numbers.

## 15. Release verdict

**CONDITIONAL GO**, on these conditions: (1) you accept the local macOS runs in place of the two cancelled macOS CI jobs, or those jobs are rerun green on the final code; (2) you do `m1-owner-acceptance-checklist.md` Parts A to C (no inference) and Part D if you want runtime confidence; (3) you take the section 14 decisions. If a rerun is red, or any checklist stop condition triggers, the verdict is NO-GO until it is understood.

Phases not done as the mission described: Phase 3 soak and memory stress (NOT RUN, no evidence of a problem and no budget for speculative work), full local `go test -race ./...` (left to CI), visual acceptance screenshots (NOT RUN), release artifact launch (BLOCKED, refused), Trellis source internals (README and layout only). Time used: well under the 7-hour limit; one stabilization pass.
