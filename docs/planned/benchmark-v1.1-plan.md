# Benchmark V1.1: plan

> **Planned.** Not started as of 2026-12-15. It was written against PR #168; any run must use the current `master` and record its SHA.

Status: prepared, **not started**. The owner gave a conditional go on 2026-12-12. Paid inference starts only after the owner approves the budget below. Nothing under `benchmarks/` changes; V1 stays as it is.

## Question

Did the hardening in #168 remove the failures that [V1](../../benchmarks/native-vs-antra/report.md) found, and what do the simplifications save? V1.1 compares Antra with Antra V1 on the same tasks, models and effort: `claude-sonnet-5-5` and `gpt-6.2-astra`, both medium. One run per configuration shows what happened, not what usually happens.

## Scope

Antra's workflow code changed for every configuration (handoff, worktree, review contract), so no Antra result of V1 stands for the new code. A run is repeated only when it tests a finding or measures a simplification. What is already settled is not repeated:

- **Native runs (A and B):** not repeated. The CLIs Antra starts from the PATH are still Claude Code 2.1.332 and codex-cli 0.174.0, the V1 versions. If either changes before the start, the native counterparts have to run again.
- **T02-C1:** not repeated. It succeeded in V1, and T05-C1 measures the same Claude path more cheaply.
- **T01:** stays deferred, as in V1.

### Core runs

| Order | Run | Developer and reviewer | V1 | Why it is repeated |
| --- | --- | --- | --- | --- |
| 1 | T05-C1 | Claude, Claude | In review, 3 turns, one of them only a handoff | Baseline: the handoff turn is gone (ADR-013) |
| 2 | T05-C2 | Codex, Codex | 3 review rounds, 7 turns, forced by evidence matching | F5 (#188) |
| 3 | T02-C2 | Codex, Codex | Review stopped without a cause | F6 (#186), whose cause is still unconfirmed |
| 4 | T03-C1 | Claude, Claude | Failed although the work was done; usage lost | F7 (#185) |

T05 runs first because it is the cheapest: a failure there stops the batch before the expensive T03.

### Optional runs

| Run | V1 | What it would add | Recommendation |
| --- | --- | --- | --- |
| T05-C3 | In review, 2 rounds | The only path where a Claude handoff reaches a Codex reviewer | Run it if the core runs pass; deterministic tests cover the path |
| T03-C2 | Stopped at the 4M limit, review incomplete | Whether the shorter workflow fits | Skip. No finding depends on it, and it is the most expensive run |

## Estimate and hard budget

Expected figures come from V1. For runs that V1 did not complete, the missing review is estimated from the review of the same task in another configuration.

| Run | Expected tokens | Expected Claude cost | Expected Codex weekly quota | Hard limit |
| --- | ---: | ---: | ---: | ---: |
| T05-C1 | 0.8M | $0.49 | | 1.5M |
| T05-C2 | 2.0M or less | | 5% | 3M |
| T02-C2 | 1.3M (V1 stopped at 0.96M) | | 4% | 2.5M |
| T03-C1 | 4.8M (V1 failed at 3.6M, before review) | $1.20 | | 6M |
| **Core total** | **8.9M** | **about $1.70** | **about 9%** | **13M, $4, 15%** |
| T05-C3, optional | 1.2M | $0.27 | 1% | 2M |
| T03-C2, optional | 4.1M or more | | 7% or more | 6M |

- **Claude cost** is Claude Code's own API-equivalent estimate. The subscription is not billed per token.
- **Codex** reports no cost. Its use is measured as the share of the weekly quota.
- **Each run** has the hard limit above, set as a HARD budget on its issue, so Antra itself stops the run; this also checks F2 (#190). Each run also ends after 90 minutes.
- **The batch** stops at 13M tokens, $4 of Claude estimate or 15% of the Codex weekly quota, whichever comes first. The optional runs need these limits raised by their own hard limits.
- **T03-C1:** V1 ran its Claude developer without a limit. The 6M limit can cut a review that runs the race tests many times; then it counts as not completed, as T03-C2 did in V1.

## Expected improvements over V1

| Measure | V1 | Expected in V1.1 |
| --- | --- | --- |
| False failures and stops without a cause | 2 of 7 runs (T03-C1, T02-C2) | None |
| Turns that were neither implementation, review nor revision | 1 in T05-C1 and in T02-C1 | None |
| Review rounds in T05-C2 | 3 | 1 or 2. More only for a real defect, named in the review |
| Workflow tokens, T05-C1 | 788,892 | Lower: one turn fewer |
| Workflow tokens, T05-C2 | 2,008,238 | Lower: fewer rounds |
| Collaboration tool calls, whole workflow | 6 in T05-C1 | Fewer: the Developer needs none, because its final response is the handoff |
| Worktrees per issue and repository | 2 | 1 |
| Recorded usage against the harness's own files | Lost in T03-C1 | Complete, at most 2% apart |
| Hidden tests | See V1 | No worse than V1 |

Success requires the first row and the last row. The others are measured and reported; one run cannot prove a saving.

## Preparation still needed

| Item | State |
| --- | --- |
| Fixtures T02, T03, T05 | Kept in `~/.ae-bench/v1/fixtures` |
| V1 raw results, logs and instructions | Kept in `~/.ae-bench/v1` |
| Hidden tests | Recovered to `~/.ae-bench/v1.1-recovery/tree/tasks`. Against the fixtures they pass and fail exactly as V1's `fixture-check.json` records |
| Controller scripts | First versions recovered to `~/.ae-bench/v1.1-recovery/tree/scripts`. Later edits are in `commands/` and still have to be applied |
| Reference solution of the T05 service | Not recovered. Only needed to prove again that the hidden tests pass on a correct solution |

Before the first paid run, at no inference cost:

1. Freeze the revision of #168 and record its hash.
2. Apply the later script edits. Change `owner.py`, `bind.mjs`, `scenario.mjs`, `runner.py` and `drill.py` from the criteria field to the description.
3. Run every chosen configuration once with scripted agents, budgets and limits included.
4. Back up the owner's database and evidence, as in V1.

## Approval needed

The core runs within 13M tokens, $4 of Claude estimate and 15% of the Codex weekly quota. Separately, whether to add T05-C3.
