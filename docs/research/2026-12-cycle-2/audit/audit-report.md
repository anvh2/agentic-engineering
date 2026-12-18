# Antra engineering audit, Phase 2 (master 51554ae5)

Date: 2026-12-15. Lab: Engineering role, audit workstream. Scope: all of `app/` and `.github/` on master `51554ae5` (merge of #213, after #207 and #212). Nothing was committed, pushed or posted. Outputs: `cycle-2/audit/test-output/`.

## Summary

1. The core is sound: layering is enforced by a test, the migration path is transactional with a verified backup, MCP and git calls are hardened, delivery is idempotent, and the Linux-runnable suites pass (688 of 708 top-level race tests; the 20 failures are the two macOS-only packages).
2. **A-01 (High):** the first launch of the alpha on any pre-057 database discards every project, agent, role, setting and issue. The backup is kept, but nothing in the app tells the user. This affects only data directories created by earlier builds (today the founder's and internal testers'); a fresh install is unaffected. The owner baseline says 057 must not run on the founder's real database, and the alpha uses that same data directory.
3. **A-02 (High, inferred):** the draft PR step finds `gh` through the app's own PATH. An app opened from Finder usually does not have Homebrew on its PATH, so delivery would stop at that step. The mechanism was reproduced here; a 5-minute check on a Mac settles it.
4. **A-03 (High):** the DMG is unsigned and not notarized, its bundle identifier is invalid, and a tag builds a release without running the Go suites. That is acceptable only for an internal alpha with a written Gatekeeper workaround.
5. Medium: a quadratic legacy migration (054) can block startup for minutes; failures are invisible (stderr only); HARD budget blocks every Codex turn, and the app recommends HARD anyway; the default knowledge pack failed context building for Go agents at its last check, and knowledge integrity and discovery gaps (F-001c, F-005, F-009) are unchanged; CI skips master after merges; actions are pinned by tag; agents still inherit user MCP servers and the SSH agent; the acceptance screen hides the decisive evidence (A-17); the Get started checklist ticks before Execute can work (A-20).
6. Release verdict for the macOS alpha: **no-go today.** Go for an **internal alpha** (defined under Release readiness: the founder and invited people with repository access, on their own Macs, told about the data reset) once the must-haves in the single list under Release readiness are done: A-01 decided and implemented, A-02 verified on a Mac (5 minutes) and fixed if it fails, the A-03 minimum (ad-hoc signature, bundle id, written Gatekeeper steps), CI required on the tag's SHA, one recorded native acceptance run on that SHA (needs your approval for paid inference), the default knowledge pack checked, the budget guidance corrected, and a log file if anyone other than you installs. Most are hours of work; the native run and the knowledge check need you or an outside fix (estimates in the founder checklist). Not ready for anyone outside the team until it is signed and notarized and the Claude chat adapter licence (#132) is cleared.
7. Not run here: macOS, the Wails build, native Claude or Codex turns, the orphan watcher, govulncheck (the vulnerability database host is blocked by this network).

## Method and evidence labels

- **Observed**: read at `51554ae5`, cited as path:line (paths relative to `app/` unless they start with `.github/`).
- **Experiment**: run here on Linux (Go 1.27.5 with GOTOOLCHAIN=local, 4 CPUs); output file named. Experiment code lives in `/home/user/w/tools-audit/` (a copy of `app/`); nothing was added to `/home/user/w/ae`.
- **External**: vendor or platform behaviour not checked here.
- **Inference**: reasoned from code; not executed end to end. **Hypothesis**: plausible, unverified.
- **Severity** = user impact × likelihood for the alpha audience. High: a first user loses data or cannot finish the core loop. Medium: degraded or confusing, with a workaround. Low: quality or debt. Info: no action. Medium (product) marks a finding graded by its effect on the product's main claim rather than by code risk.
- Earlier lab findings F-001..F-017 and the team's own QA pack (`docs/v2/qa-pr207/`, verified on PR head `035bff08`, not on master) were reused rather than redone. After the documentation PR, `docs/v2/owner-baseline-pr207.md` is `docs/history/pr207/owner-baseline.md` and `docs/v2/qa-pr207/` is `docs/history/pr207/qa/`.

## Current capabilities

| Capability | Code location | Reachable from UI | Tested how | Engineering judgement (Inference; no user evidence) |
|---|---|---|---|---|
| Projects and repositories | service/project, store/sqlite/projects.go; pages Projects, project settings | Yes (Home > Projects) | unit + tests/core | Necessary plumbing; works |
| Team: agents, roles, harness paths, skill exclusions | service/team, pages/team.ts | Yes (Team) | tests/team, unit | Works; team.ts is the densest UI code |
| Harness detection and doctor | external/discovery, service/team/doctor | Yes (sidebar indicators, Overview "Connect your agents") | unit; native presence not testable here | Clear readiness signal for the harnesses; its effect on users is unmeasured |
| Knowledge sources (GitHub sync, JSON import, local), library, Engineering DNA | service/knowledge, external/github | Yes (Knowledge) | 797 lines of unit tests, tests/knowledge; real-EK tests pass here (go-test-knowledge-real-ek.txt) | Plumbing works; discovery gives developers almost none of the guides they need (F-005), integrity check runs at launch, not at import (A-07) |
| Context preview | service/execution/runtime/context_builder.go | Yes (Project settings > Context preview) | unit | Shows exactly what each agent receives; discoverability unknown |
| Issue board, composer, comments, mentions | service/work, workflow/comment.go, work/*.tsx | Yes (Work: Working / Backlog) | tests/core, tests/execution | Core loop; works under agentmock |
| Developer + Reviewer native execution, handoff, review gate, revision rounds | service/execution/workflow, runtime, external/agent | Yes (Run from issue) | tests/execution (171 tests), tests/acceptance, tests/recovery; agentmock on macOS; native only by hand (QA report 05) | The product's centre; well tested in simulation; native evidence is one run per task |
| Acceptance (Accept & Deliver, Request changes, Stop, Done override) | workflow/accept.go, work/execution.tsx | Yes | tests/acceptance | Hard to misuse; the decisive evidence is hidden in collapsed groups (A-17) |
| Delivery: patch, commit branch, push, draft PR | service/delivery, external/workspace/publish.go, external/remote | Yes (delivery dialog) | delivery service_test, tests/acceptance with fakes | Idempotent design; native delivery never run; `gh` lookup at risk in a Finder-launched app (A-02) |
| Director chat with agents (ACP adapters, managed Node download) | service/collaboration/chat, external/acpclient, acpadapter | Yes (Chat) | acpclient tests (macOS only; fail on Linux) | A side channel; downloads pinned by sha256; Claude adapter licence pending (#132) |
| Sessions, Usage & Cost, Execution Tracer | service/observability, store/duckdb, observability/*.tsx | Yes (Insights) | unit; DuckDB tests only with tag `duckdbintegration` (macOS PR job and path-filtered Linux workflow) | Shows unknown Codex cost as unknown; usefulness to users unmeasured |
| Budget (WARN / HARD) | observability/budget, workflow/budget.go | Yes (Settings) | tests/execution TestHardBudget* | Works for Claude; HARD blocks Codex (A-06) |
| Crash recovery: interrupt on restart, orphan watcher, lost-turn usage | workflow/state.go:215-250, runtime/turns.go:310, cmd/process_watcher.go | No UI (notices on issues) | tests/recovery pass here; watcher tests macOS-only | Solid design |
| Quarantine | none found | No | none | Not implemented on master (A-19) |

## Engineering strengths (verified)

- **Layering is enforced.** `tools/dependencies.go` encodes the rules for each module and layer, and `TestProductionDependencyBoundaries` passes. golangci-lint v2.15.0 reports 0 issues; gofmt, vet (default, integration and nativeacceptance tags) and build are clean.
- **Migrations are careful.** The migration history is checksummed and contiguous, and a newer schema is refused (store/sqlite/migrate.go). Before an upgrade the store runs an integrity check and a foreign key check, takes a `VACUUM INTO` backup and verifies it by row counts, then upgrades in one transaction with foreign keys rechecked before commit (upgrade.go:31-99, 145-185). A failed upgrade leaves the database unchanged and deletes the redundant backup.
- **SQLite is configured for safety.** WAL, `synchronous(FULL)`, `busy_timeout`, `_txlock=immediate`, file mode 0600 (storage.go:49-69).
- **The MCP server is hardened.** Loopback only; Host and Origin checks; one bearer token per turn, expiring and resolved to a live turn; size and concurrency limits; panics recovered; errors reduced to safe classes (handler/mcp/server.go:60-130, runtime/turns.go:319).
- **Git calls are hardened.** `core.hooksPath=/dev/null`, `fsmonitor` off and `GIT_TERMINAL_PROMPT=0` everywhere (workspace.go:442-459). Knowledge sync allows https only, with no redirects (github/git.go:255-262). Branch and object names are validated before `push`.
- **Delivery is idempotent.** The delivery engine reads the remote ref before pushing, finds an existing PR before creating one, refuses a PR whose head is not the reviewed commit, and keeps an operation ledger for each repository (delivery/engine.go:337-416). Push requires `RemoteAuthorized` from the acceptance (plan.go:216).
- **Outside code is controlled.** ACP adapter downloads are pinned by sha256 (acpadapter/manifest.go:68-158). Native child processes get an environment allowlist (agent/launch.go:18-41). Events and final text are redacted before persistence (agent/redact.go).
- **Recovery is designed in.** RUNNING turns are interrupted at startup, ACCEPTING returns to IN_REVIEW (workflow/state.go:229-233), and an orphan watcher plus `EndOrphans` end native processes left by a crash. All 9 tests in tests/recovery pass here.

## Technical debt

- **Size and concentration.** About 34.6k hand-written production Go lines, 32.4k test lines, 15.9k generated model lines; `service/execution` alone is 7.3k lines. The #207 module split helped. The remaining weight sits in workflow (start.go, prepare.go, turn.go, view.go, each 330-400 lines) and the 820-line `agent/claude.go`.
- **Generated code (A-12).** go-queryset emits 2,521 methods; about 50 distinct method names are called outside `models`. GORM's SQLite driver links `mattn/go-sqlite3` (cgo) next to `modernc.org/sqlite`.
- **Frontend (A-15).** String-template pages that set `innerHTML` sit beside React views; all of it ships as one 712 kB chunk.
- **Legacy migrations 001-056** are still applied in full before 057 discards their data (A-04).
- **Dead output.** The native stderr tail is captured and never read (A-05).

## Product limitations

- The data reset at 057 means the alpha starts empty for anyone who used an earlier build (A-01).
- Codex cost is never known, so HARD budgets and cost-per-issue exclude half the harness matrix (A-06, F-006).
- Knowledge discovery gives Go developers almost no task guides (F-005), and digests are checked at launch rather than at import (A-07).
- Agents inherit the user's MCP servers, hooks and SSH agent, so unattended runs can reach outside the sandbox (A-10).
- macOS on Apple Silicon only; unsigned. No HTTP(S)_PROXY passthrough to git or gh (CleanEnv allowlist), so corporate proxy users cannot sync knowledge or open PRs (Inference).
- Plan-limit draw: through Antra, Claude used 1.1 to 2.9 times the developer-turn tokens of native Claude Code in Benchmark V1 (revision `ace7ee3`, 11 Dec 2026, one run per configuration; `benchmarks/native-vs-antra/report.md:11`); Codex used none extra. Users on Claude plans reach their limits sooner (Observed in the benchmark; not re-measured on master). Antra records no share of plan limit, only a limit-hit error (`external/agent/agent.go:69-72`).
- Claude chat adapter licence pending (#132): Director chat uses `claude-agent-acp`, marked `LicensePending` (`external/acpadapter/manifest.go`); the UI asks for explicit consent. Resolve before an external alpha.
- Cross-vendor review is not enforced: `service/execution/workflow/start.go:283` only requires the reviewer to be a different agent; a different harness or model is the user's configuration (Observed).
- Cost evidence is partial: Codex turns record tokens but no cost (stored `UNKNOWN`; `external/agent/codex_test.go:98` asserts no cost estimate), and Claude cost is the CLI's own API-price estimate, stored as `ESTIMATED` (Observed).
- No exportable evidence record: verdicts, commands and cost stay in local SQLite and DuckDB; the draft PR body names only the reviewed snapshot (`service/delivery/engine.go:396`) (Observed).
- Execute needs a connected knowledge pack and two different active agents (`start.go:283-305`); the default pack failed context building for Go agents at its last check (A-07), and the Get started checklist does not say so (A-20).

## Findings by severity

Full rows, including evidence strings, are in `findings.csv`. Recommendations are bounded; none is a refactor.

### High

**A-01 Opening a pre-057 database discards all business data without telling the user.**
- Evidence: Observed in `db/migrations/057_target_models.sql:1-62`, which counts and then drops 22 tables, including projects, agents, roles, settings, knowledge, issues, executions and usage. `store/sqlite/upgrade.go:94-99` sets `legacyResetVersion = 57`. `storage.go:70-81` handles a legacy database whose upgrade fails by moving it aside and reopening empty. No code outside the store reads the `.report.json`.
- Experiment (`exp-upgrade-v37-to-head.txt`): a released-style v37 database with 18 non-empty tables opens at version 57 with 0 rows in every business table; the backup and report sit beside it.
- The owner baseline (`docs/v2/owner-baseline-pr207.md:119`) accepts the reset because "the product has not shipped", and says never to run it against the owner's real database. The alpha DMG opens the same default data directory (`config/config.go:140`, `agentic-engineering/v2`).
- Impact: the founder, or any internal tester who ran a dev build, opens the alpha and finds an empty app. The data can be recovered only by hand from the `.bak` file, and putting the `.bak` back does not help with this build, because the next launch upgrades it again (Inference from the upgrade path).
- Who is affected: only installations that ran a build before 057 (today the founder and internal testers). A fresh install is unaffected.
- What is lost: re-creatable in the app in minutes: projects, repository links, agents, roles, settings, the knowledge source. Not re-creatable in the app: issues, executions, conversations, usage and cost history (kept only in the `.bak`).
- Recommendation: decide before tagging; the options and their trade-offs are owner decision 1 below. Owner: founder decides; Alex implements.

**A-02 Draft PR creation depends on `gh` being on the app's own PATH.**
- Evidence: Observed. `external/remote/github.go:43` calls `exec.CommandContext(ctx, "gh", …)`. Go resolves the name with the parent process's PATH; the `CleanEnv` PATH (which adds `/opt/homebrew/bin`) only reaches the child.
- Experiment (`exp-gh-path.txt`): a binary that exists only on the child's PATH fails with `executable file not found in $PATH`.
- External: apps opened from Finder or the Dock get launchd's PATH (`/usr/bin:/bin:/usr/sbin:/sbin`); Homebrew's `gh` is in `/opt/homebrew/bin`. `git` resolves (`/usr/bin/git`), so push succeeds and PR creation fails.
- The same root cause makes "Detect project tools" (`handler/desktop/project_discovery.go:22`) report gh, docker and kubectl as missing.
- Impact: delivery, which ends at a draft PR, stops at its last step for normal users. The QA smoke launched through LaunchServices but never ran a delivery (QA report 10: "native delivery" not run). This is an Inference until checked on a Mac.
- Recommendation: resolve `gh` from `agent.ResolvedPATH()` or a Settings path, as for the harness binaries; check it in the delivery preflight; add a test with `PATH=/usr/bin:/bin`. Owner: Alex (small).

**A-03 Release packaging is not distributable, and a tag ships without the test suites.**
- Evidence: Observed in `.github/workflows/release.yml`: no `codesign` or `notarytool` step; the tag build runs only `go vet`, the frontend typecheck and frontend tests; the release does not depend on CI for the tagged commit. `build/darwin/Info.plist:9-10` sets `CFBundleIdentifier com.wails.Agentic Engineering`, which contains a space. `wails.json` fixes productVersion at 0.1.0, so the tag is not stamped into the bundle. The QA pack's D-7 (strict codesign verification fails) and D-8 are still open.
- Impact: Gatekeeper blocks copies downloaded to other Macs. On macOS 15 the user has to approve the app in System Settings (External). A broken commit can be tagged and published as a draft release.
- Recommendation: internal alpha minimum: ad-hoc bundle signature, reverse-DNS bundle id, version from the tag, a release job that requires a green CI run on the tag's SHA, and written Gatekeeper steps. External testers additionally need Developer ID signing and notarization. Owner: founder (Apple account) and Alex.

### Medium

**A-04 A quadratic legacy migration can block startup for minutes.**
- Evidence: Observed in `054_conversations_messages_usage.sql:113` and `:199`, which run a correlated `count(*) … WHERE x.id <= cm.id` for every chat message or usage row. `cmd/application.go:136-147` holds the application lock for the whole upgrade, and every binding's `ready*()` waits on it.
- Experiment (`exp-upgrade-v37-scaling.txt`, measured while the race suite ran):

  | Director chat messages | Database size | Upgrade time |
  |---|---|---|
  | 2,500 | 10.8 MB | 3.7 s |
  | 5,000 | 21 MB | 12.5 s |
  | 10,000 | 42 MB | 52 s |
  | 20,000 | 83 MB | 4 min 10 s |
  | 100,000 | | not finished after 10 min |

  Migration 057 then discards all of it.
- Impact: the app would look hung on first launch (Inference; not run on a Mac). If the user quits, the transaction rolls back and the next launch starts over. Whether real databases hold this many messages is unknown (Hypothesis).
- Recommendation: for a database below 57, go straight to the 057 shape, since rows are discarded anyway; or use `ROW_NUMBER()`. Show an "Upgrading database" state. Owner: Alex.

**A-05 Failures are invisible to the user.**
- Evidence: Observed. The only logger writes to stderr (`cmd/application.go:65`); an `.app` has no visible stderr. A startup failure surfaces as "issue execution failed; see application diagnostics" (`internal/pkg/erp/errors.go:112`), and no diagnostics view exists. The native CLI's stderr tail is collected and never read (`agent/launch.go:118,195`).
- Impact: startup failures (a refused upgrade, a newer schema, a busy lease) and the generic "see application diagnostics" error leave the user with no log. Many runtime errors are already actionable (`IssuePreflightFailed` and `IssueNativeRunFailed` point at the execution log, `errors.go:131,136`), so the gap is mainly startup. Must-have if anyone other than the founder installs the alpha, because a failed first run then yields no report; should-have if the founder, who can launch from Terminal, is the only user.
- Recommendation: write a capped, redacted log file under the data directory; show the startup cause and the log path in the UI; keep the native stderr tail with the turn. Owner: Alex.

**A-06 HARD budget blocks Codex, and the app recommends it.**
- Evidence: Observed. `service/execution/workflow/budget.go:79` refuses every Codex turn under HARD. The limit is one desktop-wide value in dollars, applied to each issue's spend, with no global cap (`observability/budget/policy.go:73-95`). The Overview and Settings guidance suggests "$10 per issue with Stop before the next turn" without mentioning Codex (`frontend/src/services/readiness.ts:56`).
- Impact: a user who follows the app's advice gets Codex agents that fail at their first turn, including a Codex Reviewer in the Claude-implements, Codex-reviews pairing; N parallel issues can spend N times the budget. F-002a is still valid. Severity stays Medium; the guidance text change is a must-have for the alpha (readiness criterion 9).
- Recommendation: say in the guidance that HARD stops Codex; offer per-harness enforcement (HARD for Claude, WARN for Codex); decide what the alpha recommends. Owner: founder decides, Alex implements.

**A-07 Knowledge integrity and discovery are unchanged from F-001c, F-005 and F-009.**
- Evidence: Observed. `service/knowledge/import.go:16-110` has no digest check; digests are checked only when context is built (`select.go:117-120`). Discovery still matches exact words against non-generic tags (`select.go:127-157`). Sync clones a branch or tag and cannot pin a commit (`external/github/git.go:164`).
- Experiment (`exp-f001-pack-import.txt`): the engineering-knowledge pack at 4a278a7 imports with 44 entries, then the Go developer and reviewer contexts fail with "knowledge checksum mismatch: standards.go.STANDARD.md". The lab's EK clone was not refreshed, so whether EK main has since been fixed is not known here.
- Impact: knowledge is required to run an issue (`start.go:305`), so if EK main still fails, Execute fails for every Go repository. That check is readiness criterion 10 (must-have); the code fixes below stay Medium.
- Recommendation: verify digests at import, list every applicable on-demand document in the index, allow a commit pin. Before tagging, build a Developer and a Reviewer context from EK main for a Go and a TypeScript repository (one command). Owner: Alex.

**A-08 CI does not verify master after merges.**
- Evidence: Observed. `ci.yml:2-4` triggers only on `pull_request` and `workflow_dispatch`. `macos-nightly.yml` runs the race shards daily on the default branch; that part of F-010a is now covered. Lint, vet, build, gitleaks, govulncheck and the desktop build still run only on PRs. No workflow runs `tests/stress` (tag `stress`), `tests/ui/run.sh` or the native acceptance suites. Coverage (Experiment, `coverage-by-module.txt`) is lowest exactly where these suites would help: `handler/desktop` (the Wails bindings) is at 12.1% and `cmd` (startup) at 18.2%.
- Recommendation: add `push: branches: [master]` (or a nightly full CI run), a weekly stress job, and a native acceptance record tied to the SHA of each alpha tag. Owner: Alex.

**A-09 The release supply chain relies on mutable tags.**
- Evidence: Observed. Actions are pinned by tag (`actions/checkout@v4`, `upload-artifact@v4`, `download-artifact@v4`, `setup-go@v5`, `setup-node@v4`), including the release job, which holds `contents: write`. Only the golangci-lint action is pinned by SHA. `duckdb-integration.yml` has no `permissions` block and a push trigger for the stale branch `feat/v2-m1-runtime-hardening`. The Wails build runs `npm install` (`wails.json:5`), not `npm ci`. govulncheck v1.1.4 could not run here (vuln.go.dev is blocked by this network), so the last vulnerability result is CI's.
- Impact: with no signing, nothing else attests the published DMG.
- Recommendation: pin by SHA (Dependabot can bump), scope the DuckDB workflow's permissions and drop the stale branch, use `npm ci`, attest the checksums. Owner: Alex.

**A-10 Agent turns inherit user MCP servers, hooks, plugins and the SSH agent.**
- Evidence: Observed. `agent/launch.go:20` allowlists `SSH_AUTH_SOCK`. `claude.go:56` uses `--mcp-config` without `--strict-mcp-config`, and the tests forbid that flag (`isolation_test.go:76`). F-011 S1 and S2 are still valid.
- Recommendation: show which servers and hooks will load before the first unattended run; offer an opt-in isolated profile; drop `SSH_AUTH_SOCK`; record the trade-off as an ADR-005 addendum. Owner: founder decides, Alex implements.

**A-17 The acceptance screen hides the decisive evidence (Medium, product; raised from Low after review).**
- Evidence: Observed. `work/execution.tsx` has 9 `<details>` groups; tests-on-snapshot (line 153), the reviewer's claims against observed commands (line 163, free text) and files in scope are all collapsed. F-013 is still valid.
- Impact: the Director's accept decision is where recorded evidence becomes visible, and that is the product's main claim. From a code view this is Low; from a product view it is Medium (Inference; no user evidence). Not a release blocker.
- Recommendation: show the three facts open above the Accept button (the summary specified in F-013). Owner: Alex.

**A-20 The Get started checklist completes before Execute can work (Medium, UX/first run).**
- Evidence: Observed. The Overview checklist has three steps, Link a repository, Set up your team and Create an issue; "Set up your team" is done when one agent exists (`frontend/src/pages/overview.ts:50-53`, `done: agents.length > 0`). Execute refuses without two different active agents and without a knowledge source (`service/execution/workflow/start.go:283-305`; no source is configured by default, `runtime/context_builder.go:170-178`); the messages are "select a configured assignee and a different configured reviewer" and "connect engineering knowledge before running the issue" (`internal/pkg/erp/errors.go:116-117`).
- Impact: a first user completes the checklist and the first Execute fails. The messages are actionable, so Medium, not High.
- Recommendation: add the step "Connect engineering knowledge"; mark "Set up your team" done when two active agents exist, described as "A Developer and a different Reviewer". Owner: Alex (small).

### Low

- **A-11** The runtime lease (`runtime.lock`) is passed to every native child (`runtime/runner.go:205-207`). A descendant that escapes process tracking keeps the app from restarting, with "acquire local lease: resource temporarily unavailable". Experiment: `exp-lease-orphan.txt`. The orphan watcher and `EndOrphans` mitigate this for recorded processes; the watcher could not be tested here. Recommendation: name the process holding the lease in the error.
- **A-12** Generated-code and dependency weight (see Technical debt). Trim after the alpha.
- **A-13** The product identity is inconsistent. The window title (`cmd/application.go:120`), the PR body and commit message ("Delivered by Agentic Engineering", `delivery/engine.go:314,396`), the bundle id, the data directory and the empty state ("Welcome to Engineering") do not say Antra.
- **A-14** 20 tests fail on Linux in `internal/external/acpclient` and `internal/external/agent` ("list processes: unsupported operation"; F-010c still valid). Skip them with a message on platforms without process listing.
- **A-15** Hand-built HTML through `innerHTML` with manual `escapeHTML` (pages/team.ts, controller.ts, components/layout.ts) in a webview that has Go bindings. No injection was found; the risk is future edits. Keep new UI in React; add a lint rule.
- **A-16** Two weak assertions remain:
  - `tracing/recorder_test.go:200-201` now calls `first.Ordinal("t1")` twice and never compares `second`, so the replay rule its message names is still unchecked. F-010b and F-012 have changed rather than been fixed.
  - `tests/recovery/crash_test.go:52` still uses `minEvents = 1`.

### Info

- **A-18** Instructions and the knowledge bootstrap travel in argv (`claude.go:103,112`; Codex `developer_instructions`), so they show in process listings. No secrets were observed in them.
- **A-19** There is no quarantine mechanism on master. Recovery means interrupting at restart and ending orphans. If quarantine is expected, write it down as a requirement.
- **Positive result:** the stress, data-race and leak work in the QA pack (D-1 to D-3 fixed) matches what was seen here. The race suite ran clean apart from the macOS-only packages.

### Recheck of earlier lab findings (against 51554ae5)

| Finding | Status | Note |
|---|---|---|
| F-001c ImportJSON skips sha256 | **Still valid** | exp-f001-pack-import.txt; fails at launch (A-07) |
| F-002a HARD budget dollars, desktop-wide; HARD refuses Codex | **Still valid** | budget.go:79; UI now recommends HARD (A-06) |
| F-003 PR #207 head red / recovery regression | **Changed** | merged; CI green on PR; crash test accepts 1 event (A-16) |
| F-005 discovery recall 0% for Go developers | **Still valid** | select.go logic unchanged (Observed; not re-scored) |
| F-006 cost model | **Still valid** | no new runs; nothing in code changes it |
| F-009 knowledge contract (branch clone, no SHA pin, status unused) | **Still valid** | git.go:164; status raises bootstrap priority only (context.go:123) |
| F-010a master unchecked after merge | **Changed** | nightly macOS race on master added; lint, build and scans still PR-only (A-08) |
| F-010b recorder test self-compare | **Changed** | no longer self-compare; replay across attempts still unchecked (A-16) |
| F-010c Linux red baseline | **Still valid** | 20 failures (A-14) |
| F-011 S1, S2 (user MCP and hooks, SSH_AUTH_SOCK) | **Still valid** | A-10 |
| F-011 S3 knowledge as injection channel | **Still valid** | follows F-009 |
| F-011 controls (MCP auth, env allowlist, sandbox, snapshot verification) | **Still valid (strength)** | rechecked in code |
| F-012 untested edges / mutation ~80% | **Not rechecked** | mutation not re-run; no evidence of change |
| F-013 acceptance UX | **Still valid** | A-17 |
| F-014 layering holds; concentration | **Changed** | module split landed; dependency test now encodes module order; core concentration moved to execution/workflow |
| F-017 PR #207 landing | **Fixed** | merged with #212, #213 |

## Evidence and test results

All Go commands ran in `/home/user/w/ae/app` unless marked; durations include contention from parallel runs.

| Command | Result | Duration | Output file |
|---|---|---|---|
| `npm run typecheck` (frontend) | pass | 7 s | npm-typecheck.txt |
| `npm run build` (in a byte-identical copy so `dist/` in the checkout stays untouched) | pass; 712 kB chunk warning | 10 s | npm-build.txt |
| `npm test` (frontend) | 23 of 23 pass | 3 s | npm-test.txt |
| `gofmt -l .` | clean (0 files) | 1 s | gofmt_-l.txt |
| `go vet ./...` | clean | 109 s | go_vet.txt |
| `go vet -tags integration ./tests/collaboration`; `-tags nativeacceptance ./tests/...` | clean | 15 s; 17 s | go_vet_-tags_*.txt |
| `go build ./...` | pass | 7 s | go_build.txt |
| `go test -race -count=1 -timeout 45m -json ./...` | 40 packages pass, 2 fail, 31 without tests; top-level tests 688 pass, 20 fail, 4 skip. The 20 failures are all in acpclient and agent (macOS process table) | 37 min | go-test-race.txt |
| `go test -race -count=1 -timeout 60m -tags integration -json ./tests/...` | 13 packages pass, 9 without tests; top-level tests 253 pass, 0 fail, 3 skip (real-EK tests need AE_KNOWLEDGE_ROOT) | 33 min | go-test-race-integration-tests.txt |
| `go test -coverpkg=./... -coverprofile ./...` (no race) | same 2 macOS-only packages fail; hand-written production coverage 75.4% (61.2% including generated code and test helpers) | 3.5 min | go-test-cover.txt, coverage.out, coverage-by-module.txt |
| golangci-lint v2.15.0 `run --timeout=5m ./...` | 0 issues | 120 s | golangci-lint.txt |
| govulncheck v1.1.4 `./...` | **not run**: vuln.go.dev blocked by this network (403) | 16 s | govulncheck.txt |
| gitleaks v8.30.1 `dir --redact=100 --no-banner .` | no leaks (4.39 MB scanned) | 26 s | gitleaks-dir.txt |
| Real-EK knowledge tests (`AE_KNOWLEDGE_ROOT=/home/user/w/ek`, ek 4a278a7), in the copy | 3 of 3 pass | 11 s | go-test-knowledge-real-ek.txt |
| `-race -tags duckdbintegration` DuckDB store, DuckDB integration, and `-run DuckDB ./tests/execution` | 2 of 2 packages ok; 9 of 9 execution tests pass | 19 s + 89 s | go-test-duckdb-*.txt |
| Experiment: upgrade v37 to head | 18 non-empty tables, then 0 | <1 s | exp-upgrade-v37-to-head.txt |
| Experiment: upgrade time vs chat messages | quadratic (see A-04) | 5.5 min | exp-upgrade-v37-scaling.txt |
| Experiment: `gh` lookup vs child PATH | not found unless on the parent PATH | <1 s | exp-gh-path.txt |
| Experiment: lease held by an orphaned grandchild | restart refused until it exits | 6 s | exp-lease-orphan.txt |
| Experiment: F-001 pack import and launch | import ok; Go developer and reviewer launch fail | <1 s | exp-f001-pack-import.txt |

**Not run here:** macOS jobs (process-table packages, AgentMock isolation, DuckDB tag suites, darwin vet and build), the Wails desktop build and DMG, native Claude or Codex turns, `tests/ui`, `tests/stress`, mutation testing. A green CI run is not evidence of product readiness. The native evidence is the QA pack's one run per task on `035bff08`, not on master.

### Coverage by module

Source: `go test -coverpkg=./... -coverprofile`, Linux, no build tags. Blocks are merged across test binaries. Full table: `coverage-by-module.txt`.

| Module | Statements | Covered |
|---|---|---|
| service/execution | 3,704 | 82.2% |
| service/observability | 999 | 85.3% |
| service/collaboration | 806 | 75.6% |
| service/delivery | 560 | 79.1% |
| service/knowledge | 508 | 78.3% |
| service/team | 306 | 75.8% |
| service/configuration | 68 | 47.1% |
| service/project, service/work | 54, 59 | 90.7%, 86.4% |
| store/sqlite | 1,544 | 85.2% |
| store/duckdb | 653 | 50.5% (the rest runs under tag `duckdbintegration`, which passed separately) |
| external/agent | 2,025 | 83.1% (process-table code fails on Linux) |
| external/acpclient, acpadapter | 508, 472 | 74.0%, 85.2% |
| external/workspace, remote, github, discovery | 478, 102, 147, 239 | 79.9%, 78.4%, 44.2%, 74.9% |
| handler/mcp, handler/otlp | 140, 114 | 85.0%, 77.2% |
| **handler/desktop** (Wails bindings, the whole UI contract) | 589 | **12.1%** |
| **cmd** (composition root, startup) | 413 | **18.2%** |
| models (generated go-queryset) | 3,997 | 6.4% (confirms A-12) |
| **Hand-written production total** | 14,823 | **75.4%** |

The gaps that matter: the binding layer the UI calls and the startup path (where A-01, A-04 and A-05 live) are barely exercised by Go tests. The only end-to-end coverage of that path is `tests/ui`, which no workflow runs (A-08).

## Release readiness for the macOS alpha

**Definitions.** *Founder-only alpha*: the founder alone, on their own Mac, able to launch from Terminal. *Internal alpha*: the founder and invited people with repository access, on their own Macs, told in writing about the data reset. *External alpha*: anyone outside the team. This report's go/no-go is for the internal alpha; the last column says what a founder-only alpha could defer.

**Verdict: no-go as of 51554ae5. Go for the internal alpha once every must-have below is done.** Not ready for an external alpha until it is signed and notarized and third-party licences are cleared.

| # | Criterion | Status | Gap | Internal alpha | Founder-only |
|---|---|---|---|---|---|
| 1 | Existing users keep, or knowingly lose, their data | **Fail** | A-01: silent 057 reset in the shared data directory | Must | Must |
| 2 | Delivery reaches a draft PR from a Finder-launched app | **Unknown, likely fail** | A-02; needs one manual run on a Mac | Must | Must (or launch from Terminal) |
| 3 | The bundle opens on another Mac with documented steps | **Fail** | A-03: invalid bundle id, strict signature check fails (D-7), no written steps | Must | Should |
| 4 | The tagged commit passed full CI | **Not enforced** | A-03, A-08 | Must | Must |
| 5 | Native acceptance on the tagged SHA (Claude and Codex, both roles; a restart; a delivery) | **Not done on master** | QA native runs were on 035bff08, delivery never run natively | Must | Must |
| 7 | Failures diagnosable by the tester | **Fail** | A-05 (log file) | Must | Should |
| 9 | Budget guidance safe for both harnesses | **Fail** | A-06 (guidance text change only, decision 3a) | Must | Must |
| 10 | The default knowledge pack (EK main at the tag date) builds a Developer and a Reviewer context for a Go and a TypeScript repository | **Unknown** | A-07; last check failed at EK 4a278a7 | Must | Must |
| 6 | Upgrade of an existing database tested at realistic size | **Partial** | synthetic only; quadratic path (A-04); moot if decision 1 is (a) | Should | Should |
| 12 | First-run checklist matches what Execute requires | **Fail** | A-20 | Should | Could |
| 13 | Acceptance screen shows the decisive evidence | **Fail** | A-17 | Should | Could |
| 8 | Signing and notarization | **Not configured** | needs an Apple Developer ID | External | No |
| 11 | Third-party licences cleared for external testers | **Open** | #132 (Claude chat adapter) | External | No |

Rows are grouped by priority; criterion numbers are kept from the first version of this report so references stay valid. The single must-have list for the internal alpha: 1, 2, 3, 4, 5, 7, 9, 10. Should-have: 6, 12, 13. Needed for an external alpha: 8, 11.

### Founder checklist

Effort figures are engineering estimates (Inference), not measurements.

| Decide (you) | Approve spend (you) | Engineering does |
|---|---|---|
| Decision 1, data at first launch (A-01) | One native acceptance run on the tag's SHA, criterion 5 (estimate: a few dollars of inference and about an hour of attention) | Implement decision 1 (option (a): hours; (d) or (e): days) |
| Decision 2, alpha audience and signing (A-03) | | Check A-02 on a Mac (5 minutes), fix `gh` lookup if needed (half a day) |
| Decision 3, budget guidance (A-06) | | A-03 minimum: bundle id, ad-hoc signature, written Gatekeeper steps (about a day) |
| Decision 5, release gate | | Release job requires green CI on the tag's SHA (half a day) |
| | | Knowledge pack check, criterion 10 (15 minutes; a fix in EK, if needed, is outside this repository) |
| | | Budget guidance text (under an hour); log file and startup cause in the UI, A-05 (about a day) |

## Owner decisions needed

1. **Data reset at first launch (A-01).** Under every option a fresh install is unaffected; the question is what happens to the founder's and internal testers' existing data directories.
   - (a) New data directory for the alpha. The old file is never touched, but the alpha starts empty and setup (projects, agents, roles, settings, knowledge source) must be re-entered, which takes minutes. Old history stays readable only with an earlier build. Effort: hours.
   - (b) Run 057 with a blocking notice and the backup path. One data directory; the app also starts empty, and the old data survives only in the `.bak`, which this build cannot open. Effort: about a day.
   - (c) Silent, as today. Not acceptable: it breaks the owner baseline, which says 057 must not run on the founder's real database.
   - (d) Carry projects, agents, roles and settings through 057 and discard only execution history. No re-setup, but it is a data migration over 22 tables and reverses part of the 057 decision. Effort: days.
   - (e) (a) plus an explicit, one-time export of setup from the old database and import into the new data directory, run by the user. Keeps the founder's setup without changing 057; issues and history are not carried. Effort: a few days.
   - Recommendation: (a), unless the founder values keeping the setup over keeping 057 simple; then (e) rather than (d), because it leaves the 057 migration as approved.
2. **Alpha audience and signing (A-03).**
   - (a) Internal only: ad-hoc signature and Gatekeeper steps.
   - (b) External testers: enrol an Apple Developer ID, then sign and notarize in CI.
   - Recommendation: (a) now, (b) before anyone outside the team installs.
3. **Budget default for the alpha (A-06).**
   - (a) Recommend WARN.
   - (b) Recommend HARD for Claude-only teams, with the Codex warning shown.
   - (c) Per-harness enforcement (a small feature).
   - Recommendation: (a) plus the warning text for the alpha, then (c).
4. **Agent isolation (A-10).**
   - (a) Keep the native experience; disclose which servers and hooks load.
   - (b) Add an opt-in isolated profile.
   - Recommendation: (a) for the alpha, (b) next.
5. **Release gate (A-03, A-08).** Should a tag require a green CI run on its SHA and a recorded native acceptance run? Recommendation: yes to both. The native run costs an estimated few dollars of inference (not measured on master), which needs the founder's approval each time.
6. **Legacy migrations (A-04).** Approve collapsing pre-057 upgrades into a direct reset? This changes how the 057 decision is implemented, not the decision itself. Recommendation: yes, if (1) is not (a) or (e).

## Addendum (16 Dec 2026, read on GitHub after push access returned)
- A draft prerelease **v0.1.0-alpha.1** already exists, created 15 Dec 2026 17:37 UTC by the macOS alpha release workflow from tag `v0.1.0-alpha.1` at `51554ae5`, with `Antra-v0.1.0-alpha.1-darwin-arm64.dmg` and `SHA256SUMS.txt`. It is a draft, so it is not public. Per this audit it should stay unpublished until the alpha must-haves are done (A-01, A-02, A-03, A-20); publishing is the founder's decision (PDR-011, PDR-013).
- PR #207 was merged at head `55cd6214` while its CI run's aggregate "Require all checks" job was red (the DuckDB integration run on that head also failed). The code on master `51554ae5` passes DuckDB and integration tests on Linux in this audit, so this is a process gap (A-08), not a known code defect.
