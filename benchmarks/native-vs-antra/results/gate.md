# Runtime gate (phase B1), 2026-12-11

**Result: NO-GO under the rule that was set before the runs.** One mandatory check failed in one of four runs. The owner then waived that check and approved the comparison on this revision, with the defect counted as behaviour of the product.

Baseline `ace7ee3`, Claude Code 2.1.332 with `claude-sonnet-5-5`, Codex 0.174.0 with `gpt-6.2-astra`, all at medium effort.

| Mandatory check | GATE-C1 Claude | GATE-C2 Codex | T05-C1 Claude | T05-C2 Codex |
|---|---|---|---|---|
| Configured model and effort, from the native records | pass | pass | pass | pass |
| Execution, injected context, live streaming | pass | pass | pass | pass |
| Stop, Retry, crash, recovery, Start Fresh | pass | pass | – | – |
| Isolation of worktrees and sessions | pass | pass | pass | pass |
| Review, criteria and evidence | pass | **failed** (F1) | pass | pass, with extra rounds (F1) |
| Token accounts agree on every completed turn | exact | exact | exact | exact |
| Hard budget of one cent stops the work | pass (F2) | pass, refused before the first turn | – | – |
| Acceptance and local commit | pass | **not reached** (F1) | pass | pass |
| No native process left at the end | pass | pass | pass | pass |

T05 solutions: both fixed 13 of 13 hidden tests without a regression. Delivery left `main` unchanged and made one commit on its own branch.

## Findings in the application

None was fixed; the baseline is frozen.

- **F1, blocks correct work.** The preflight tells agents to run `npm ci` in every package without `node_modules`, also where there is no lockfile and no dependency, so the command cannot succeed. The Codex reviewer reports that failure as an additional check. Any additional check that did not pass vetoes the approval, and "not applicable" is not accepted for one. In GATE-C2 all three criteria had passed and the reviewer approved twice, yet the execution ended FAILED. In T05-C2 the same check led to a verification turn, a third review round and a delivered `web/package-lock.json` that nobody asked for. The three turns after that approval used 800,932 of 2,008,238 tokens and about 5 of 12 minutes. The Claude reviewer did not report the check. The fixture's package has no lockfile, which is unusual but valid.
- **F2, wrong explanation.** When Claude stops at the hard budget it says "Reached maximum budget". The execution shows only "the native turn failed; see the run evidence". The separate budget line does show the overrun.
- **F3, usage lost after a crash.** A Claude process outlives a killed application until the next start. In the 10 seconds before the restart it used tokens that the application never recorded: the cut-off turn used 112,767 tokens and shows no usage. Codex usage was recovered from its session record.
- **F4, display.** The evidence list uses the criterion's ID as a unique key, but reviewers are told to repeat an ID for several commands. React reports duplicate keys, and rows may be dropped or doubled.
- **F5, extra turn.** All four runs needed a "complete verification" turn. The cause in T05-C1 was commands chained with `&&`, which the runtime does not accept as evidence. That turn used 314,787 of 788,892 tokens, mostly cache reads, and cost $0.08 of $0.49.

## Corrections to the benchmark's own tools

Found by reading the evidence, fixed and tested before the comparison. The stored raw records were evaluated again; no run was repeated.

- Resumed sessions report running totals. They are now reduced to the single turn.
- A request between two turns in quick succession was counted twice.
- File reads and edits in combined shell lines were missed.
- The audit for forbidden access flagged a participant's own files after they had been archived.
- One gate check expected the word "budget" in the error text. Its raw result stays 42 of 43; the enforcement itself worked.

## Conditions

- The two drills ran on data of their own. T05-C1 and T05-C2 ran in the owner's application, which had been up for about 9 hours and held 54 issues, 47 executions and 5,345 events. The earlier records were compared with the backup after each run: no row changed.
- An execution gets a worktree of every repository of its project. The issues are therefore in a separate project, "Agentic Engineering - Benchmark", with the reference configuration. In the original project participants would have seen the real repository and its history.
