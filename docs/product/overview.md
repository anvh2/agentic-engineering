# Product overview

Status: **Current** for what Antra does today, checked against the code at `51554ae5` (2026-12-15). Items marked **Planned** are not implemented. This page describes the product; it makes no strategy or market claims.

## What Antra is

Antra is a macOS desktop application in which AI coding agents, running in their own Claude Code and Codex command-line harnesses, work on engineering issues under a human **Director**. The Director writes the issue and assigns the agents; the agents implement and review in isolated Git worktrees; only the Director accepts the result; Antra then delivers it, at most as a draft pull request.

The repository is `anvh2/agentic-engineering`; the application lives in `app/`. "V2" in older documents means this Go application; the earlier TypeScript/Mastra system (V1) exists only in git history.

## Who it is for

An engineer or small team lead who already uses Claude Code and Codex and wants several agents to work on real repositories with independent review, recorded evidence and a human decision at the end, rather than running each CLI by hand.

## Core workflow (Current)

1. **Set up.** Create a **project** (a key such as `AEP` and one or more local Git repositories). Add **agents** in **Team**: each has a harness (Claude or Codex), a model and effort, a **role** and optional knowledge assignments. Connect an **engineering-knowledge** source in **Knowledge**.
2. **Write an issue** on the **Work** board with its requirements in the description, an assignee (the Developer) and a reviewer, which must be two different active agents before work can start. The issue chooses where the work runs (an isolated worktree, or the current checkout) and whether agents may commit.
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
