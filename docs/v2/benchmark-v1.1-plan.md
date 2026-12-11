# Benchmark V1.1: plan

Status: prepared, **not started**. It uses paid inference and needs the owner's approval of the budget below. Nothing under `benchmarks/` changes; V1 stays as it is.

## Question

Did the hardening in #168 remove the runtime failures that V1 found, and what do the simplifications save? V1.1 compares Antra with Antra V1 on the same tasks. One run per configuration shows what happened, not what usually happens.

## Runs

Same tasks, models and effort as V1: `claude-sonnet-5-5` and `gpt-6.2-astra`, both medium.

| Order | Run | V1 result | V1 processed tokens | What it tests |
| --- | --- | --- | ---: | --- |
| 1 | T05-C1 | In review, 1 round, 3 turns | 788,892 | No extra turns |
| 2 | T05-C2 | In review, 3 rounds, 7 turns | 2,008,238 | F5: rounds forced by evidence matching |
| 3 | T02-C1 | In review, 1 round, 3 turns | 1,654,116 | No extra turns |
| 4 | T02-C2 | Review stopped without a cause | 955,704 | F6 |
| 5 | T03-C1 | Failed although the work was done | 3,621,517 | F7 |
| 6 | T03-C2 | Stopped at the 4M limit | 4,067,810 | Shorter workflow |
| 7 | T05-C3 | In review, 2 rounds, 5 turns | 1,160,115 | Mixed harnesses |

The native runs are not repeated. Claude Code 2.1.332 and Codex 0.174.0 are still installed, the same versions as in V1. If either changes before the start, the native counterparts have to run again.

## Budget to approve

| | Expected, from V1 | Stop limit |
| --- | ---: | ---: |
| Processed tokens, all runs | 14.3M | 28M |
| Claude, reported estimate | about $2.25 | $6 |
| Codex, weekly quota | about 20% | 40% |
| Per run | | 4M tokens, 90 minutes |

T03-C2 reached the 4M limit in V1. With the same limit it may be cut again. Raising it for this run to 6M makes a complete review more likely but is no longer the V1 condition.

## Measures

The V1 measures, plus for each run:

- turns, and how many were not an implementation, a review or a revision (V1: 1 in T05-C1 and in T02-C1);
- whether the recorded outcome and cause are right;
- recorded usage against the harness's own files, at most 2% apart;
- collaboration tool calls by the Developer (expected: none);
- disk used by worktrees.

Success: no false failure, no stop without a cause, no forced turn, and hidden tests no worse than V1.

## What differs from V1

- Acceptance criteria are gone. Their text moves unchanged to the end of the description, as migration 038 does.
- One worktree instead of two, and the final response is the handoff. The instructions are therefore different from the V1 snapshots and must be captured again in an offline run.

## Preparation

| Item | State |
| --- | --- |
| Fixtures T02, T03, T05 | Kept in `~/.ae-bench/v1/fixtures` |
| V1 raw results, logs and instructions | Kept in `~/.ae-bench/v1` |
| Hidden tests | Recovered to `~/.ae-bench/v1.1-recovery/tree/tasks`. Run against the fixtures, they pass and fail exactly as `fixture-check.json` records for V1 |
| Controller scripts | First versions recovered to `~/.ae-bench/v1.1-recovery/tree/scripts`. Later edits are in `commands/` and still have to be applied |
| Reference solution of the T05 service | Not recovered; only needed to prove again that the hidden tests pass on a correct solution |

They were deleted from disk with the benchmark worktree and recovered from the session that wrote them.

Before the first paid run:

1. Merge or freeze the revision of #168 and record its hash.
2. Apply the later script edits, and change `owner.py`, `bind.mjs`, `scenario.mjs`, `runner.py` and `drill.py` from the criteria field to the description.
3. Run every configuration once with scripted agents.
4. Back up the owner's database and evidence, as in V1.
5. Get the owner's approval of the budget.
