# Product overview

Status: **Current** for what Antra does today, checked against the code at `51554ae5` (2026-12-15). Items marked **Planned** are not implemented. This page describes the product; it makes no strategy or market claims.

## What Antra is

Antra is a macOS desktop application in which AI coding agents, running in their own Claude Code and Codex command-line harnesses, work on engineering issues under a human **Director**. The Director writes the issue and assigns the agents; the agents implement and review in isolated Git worktrees; only the Director accepts the result; Antra then delivers it, at most as a draft pull request.

The repository is `anvh2/agentic-engineering`; the application lives in `app/`. "V2" in older documents means this Go application; the earlier TypeScript/Mastra system (V1) exists only in git history.

## Who it is for

Intended for an individual engineer who already uses Claude Code and Codex on macOS and wants several agents to work on real repositories, with independent review, recorded evidence and their own decision at the end, rather than running each CLI by hand. One person (the Director) per installation: there are no shared projects, no team review and no multiple users. This describes the intended user, not a measured one: no one outside the team uses Antra yet.

## Core workflow (Current)

1. **Set up.** Create a **project** (a key such as `AEP` and one or more local Git repositories). Add **agents** in **Team**: each has a harness (Claude or Codex), a model and effort, a **role** and optional knowledge assignments. Connect an **engineering-knowledge** source in **Knowledge**.
2. **Write an issue** on the **Work** board with its requirements in the description, an assignee (the Developer) and a reviewer, which must be two different active agents before work can start. Developer and Reviewer can use the same or different harnesses (for example, Claude implements and Codex reviews); Antra requires a different agent, not a different harness or model. The issue chooses where the work runs (an isolated worktree, or the current checkout) and whether agents may commit.
3. **Start.** Antra checks both CLIs, prepares one worktree per repository, builds each agent's context from the knowledge pack, and runs the Developer's native turn. The agent uses its own tools and sandbox; Antra adds four MCP tools for messages, the objective and the review verdict.
4. **Handoff and review.** The Developer's final response is the handoff. The Reviewer inspects the change in its own turn and records `APPROVED` or `CHANGES_REQUESTED` with its own verification. Up to three review rounds run automatically; a repeated rejection of unchanged work, or a Developer's `BLOCKED:` response, is escalated to the Director.
5. **Director.** The Director follows progress live, can comment to an agent, stop, retry (same worktree and sessions) or start fresh (a new execution), and sees the diff, the verdict, observed commands, usage and cost.
6. **Accept.** Only the Director accepts, and only the latest independent approval of an unchanged change can be accepted. The Director can also move an issue to Done by override; that marks nothing accepted or delivered.
7. **Deliver.** Per the chosen policy: keep the worktree, export patches, make local commits, or push and open a **draft pull request** with the `gh` CLI. Review, CI and merge then happen on GitHub, outside Antra.

Other parts of the app: **Chat** (talk directly to an agent or a harness through its ACP adapter, with its own usage), **Insights** (sessions, usage and cost, and the Execution Tracer built from recorded telemetry), and **Settings** (budgets, harness paths, desktop preferences). Budgets can stop a turn; unknown usage or cost is shown as unknown, never as zero.

Architecture and mechanics: [architecture overview](../architecture/overview.md), [runtime](../architecture/runtime.md).

## What it is not

- Not a replacement harness: it does not re-implement Claude Code or Codex, change their permissions, or bypass their sandboxes.
- Not a judge: Antra does not decide whether work is correct. The Reviewer agent checks, the Director decides.
- Not a CI or merge tool: delivery stops at the draft pull request.
- Not a hosted service: one local desktop application with local SQLite and DuckDB files; agents run as local processes under the user's own CLI accounts.
- Not distributed publicly: alpha builds are unsigned, un-notarized Apple Silicon DMGs published as draft prereleases ([release](../engineering/release.md)).

## Known limitations (Current)

What a first user meets, checked against the code at `51554ae5`. Paths are under `app/`.

- **Codex cost is unknown, and a hard budget refuses Codex turns.** Codex reports tokens but no cost, so its cost is stored and shown as unknown. With the budget set to stop before the next turn (HARD), every Codex turn is refused before it starts, including a Codex Reviewer (`internal/service/execution/workflow/budget.go:79-82`). The app's own first-run suggestion is a HARD budget (`frontend/src/services/readiness.ts:56`). Use warn only if any agent runs on Codex.
- **Claude cost is an estimate.** It is the Claude CLI's own reported cost, stored as estimated; it is not what a subscription plan charges.
- **Running an issue needs a knowledge pack and two agents.** Execute is refused until an engineering-knowledge source is connected and the issue has two different active agents (`internal/service/execution/workflow/start.go:283-305`). The Overview's "Get started" checklist does not list the knowledge step and ticks "Set up your team" after one agent (`frontend/src/pages/overview.ts:50-53`).
- **Cross-vendor review is not enforced.** Antra checks that the Reviewer is a different agent (`start.go:283`); whether it uses a different harness or model is the user's configuration.
- **Draft pull requests need the `gh` CLI**, installed and signed in (`internal/external/remote/github.go:43`). In an app opened from Finder, `gh` may not be found (engineering audit finding A-02, not yet checked on a Mac).
- **More Claude tokens than native.** In Benchmark V1 (revision `ace7ee3`, 11 Dec 2026, one run per configuration) Claude used 1.1 to 2.9 times the developer-turn tokens and 1.1 to 1.6 times the cost of native Claude Code; Codex used no extra tokens ([report](../../benchmarks/native-vs-antra/report.md)). Users on Claude plans reach their limits sooner. Not re-measured on `master`.
- **Not cleared for unattended use.** The same benchmark concluded NO-GO for unattended use (4 of 7 comparison runs completed) ([report](../../benchmarks/native-vs-antra/report.md)). The runtime has been hardened since; that has not been re-measured (Benchmark V1.1 is planned).
- **No exportable evidence record.** The evidence stays in the local databases; the draft pull request body names only the reviewed snapshot (`internal/service/delivery/engine.go:396`).
- **First launch over an older data directory starts empty.** See [release](../engineering/release.md#what-is-shipped).
- **Claude chat adapter licence pending.** Director chat uses `claude-agent-acp`, whose licence confirmation is open ([ACP adapter licences](../engineering/acp-adapter-licenses.md), #132).
- **macOS on Apple Silicon only**, unsigned and not notarized.

## What has been measured (Historical, dated)

- **Benchmark V1** (11 Dec 2026, revision `ace7ee3`): 4 of 7 comparison runs completed; no code-quality difference measured (all 14 finished developer turns passed their hidden tests); token and cost figures as above; the Codex reviewer found a real defect in Claude's code. [Report](../../benchmarks/native-vs-antra/report.md).
- **PR #207 QA** (14 Dec 2026, PR head `035bff08`): orchestration, isolation, recovery and accounting were measured; benefit over a bare native harness, knowledge effect, native delivery and the dashboard were not. Verdict: product value partially validated. [Release readiness](../history/pr207/qa/10-release-readiness.md), [product value](../history/pr207/qa/07-product-value-assessment.md).
- Neither has been repeated on `master`.

## Installing and first run (alpha)

For someone installing an alpha DMG, not building from source. Items marked *pending* depend on open engineering audit findings.

1. **Before you install over an earlier build:** an existing data directory is emptied on first launch, and the old data is kept only in a backup file ([release](../engineering/release.md#what-is-shipped)). Copy `~/Library/Application Support/agentic-engineering/v2` somewhere safe first if you may need it.
2. **Open the DMG** and drag `Antra.app` to Applications. The app is not notarized, so macOS blocks the first open. Gatekeeper steps for this build are *pending* (audit finding A-03); macOS normally lets you approve a blocked app under System Settings > Privacy & Security (standard macOS behaviour, not verified on this build).
3. **Prerequisites:** `git`; the `claude` and `codex` CLIs installed and signed in (minimum versions in [runtime](../architecture/runtime.md#6-director-chat)); the `gh` CLI signed in if you want draft pull requests. **Team > Harnesses** shows what Antra detected.
4. **Connect an engineering-knowledge source** in **Knowledge**. Execute is refused without one.
5. **Create two agents** in **Team**: a Developer and a different Reviewer. Execute is refused with one.
6. **Set the budget to warn only** in **Settings** if any agent uses Codex (see Known limitations).
7. **Create a project**, link a local Git repository, write an issue and start it.
8. **Data and backups:** `~/Library/Application Support/agentic-engineering/v2` (or `AE_DATA_DIR`); backups and restore in [database](../architecture/database.md#migrations-and-upgrades).
9. **Logs:** the app writes its log only to standard error, which an app opened from Finder does not show. Launching `Antra.app/Contents/MacOS/Antra` from Terminal shows it. A log file is *pending* (audit finding A-05).

## Hidden in the current build

`app/frontend/src/release-scope.ts` turns off skill suggestions, runtime profile choice, knowledge loading choice and MCP plugin controls; the UI shows them as "Coming soon".

## Planned (not implemented)

| Item | Where it is tracked | State |
|---|---|---|
| M2: a Lead agent that plans and delegates issues | [#192](https://github.com/anvh2/agentic-engineering/issues/192) (epic), [#193](https://github.com/anvh2/agentic-engineering/issues/193) | Not started; readiness assessed in [M2 readiness audit](../history/evidence/m2-readiness-audit-2026-12-12.md) |
| Dynamic risk classification of issues | [#194](https://github.com/anvh2/agentic-engineering/issues/194) | Not started |
| Selective review (low risk without AI review) and new verdicts | [#195](https://github.com/anvh2/agentic-engineering/issues/195) | Not started; its verification policy is not approved |
| Durable escalation to a Lead or the human | [#196](https://github.com/anvh2/agentic-engineering/issues/196) | Partly covered today by ADR-016 (escalation waits for the Director) |
| Total cost accounting per goal, including Lead turns | [#197](https://github.com/anvh2/agentic-engineering/issues/197) | Not started |
| Benchmark V1.1 against the hardened runtime | [plan](../planned/benchmark-v1.1-plan.md) | Prepared, not started; needs a budget approval for paid inference |
| Data retention and archiving | [policy](../planned/retention-policy.md) | Designed, not implemented; nothing is pruned |
| On-demand knowledge reachable from Director chat | [#198](https://github.com/anvh2/agentic-engineering/issues/198) | Open |
| Signed, notarized distribution with a proper bundle identifier | [release](../engineering/release.md#known-distribution-gaps) | Not configured |

Issue states above are as recorded in this repository's documents on 2026-12-12/13; check GitHub for the latest.
