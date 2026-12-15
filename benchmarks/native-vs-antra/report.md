# Antra Engineering Benchmark V1: results

> **Historical** (11 December 2026, revision `ace7ee3`). Not repeated on `master`; Benchmark V1.1 is planned. Current docs: [map](../../docs/README.md).

Three tasks were solved with Claude Code and Codex used directly, and with the same harnesses, models and effort through Antra (revision `ace7ee3`, 11 December 2026). Every configuration ran once per task, so the figures show what happened in these runs. They do not show what usually happens, and no difference is statistically significant.

## Conclusions

| Question | Answer |
|---|---|
| Does Antra run the real harnesses correctly? | **NO-GO for unattended use.** 4 of 7 comparison runs went from start to local commit. Two were ended wrongly, one by a confirmed defect (F7) and one by a probable defect (F6). The seventh was cut by the benchmark's own limit. |
| Is the code better or worse? | **No difference measured.** All 14 finished developer turns pass their hidden tests, without a regression, with and without Antra. |
| What does Antra add to the developer's turn? | **Claude:** 1.1 to 2.9 times the tokens and 1.1 to 1.6 times the cost. **Codex:** no extra tokens (0.7 to 1.0 times). |
| What does Antra add to a small task with review? | 1.3 to 3.0 times the tokens and 1.1 to 4.2 times the time. Most of the extra tokens come from two known defects, F1 and F5. |
| What does Antra give in return? | An independent review, a decision per criterion with evidence, and a local commit, after three actions by the owner. |
| What improved the result most? | The Codex reviewer. It found a real mistake in Claude's code, both in Antra and without it. |

The first answer combines two decisions. The runtime gate before the comparison was NO-GO, because one mandatory check failed (F1). The owner waived that check and approved the comparison. The comparison then produced F6 and F7.

## What was run

| ID | Who does the work |
|---|---|
| A1, B1 | Claude Code alone, Codex alone |
| C1, C2, C3 | Antra: developer and reviewer are Claude and Claude, Codex and Codex, Claude and Codex |
| A2, B2, A3 | The same three teams without Antra: a developer session and a fresh reviewer session |

Claude uses `claude-sonnet-5-5` and Codex uses `gpt-6.2-astra`, all at medium effort. The harness records confirm both.

| Task | Content | Runs |
|---|---|---|
| T01 | Explain how an issue is executed; read only | A1 only, cut by the limit. C1, C2 and B1 are deferred |
| T02 | Find and fix memory growth in streamed replies | A1, B1, C1, C2 |
| T03 | Tell agents what their worktrees lack | A1, B1, C1, C2 |
| T05 | Versioned health answer in a Go service and a web client | A2, B2, A3, C1, C2, C3 |

Antra always works with a reviewer. The results are therefore given for the **developer turn**, which every configuration has, and for the **whole workflow** with review, which can be compared only in T05.

## Reliability

![How each run ended](charts/reliability.svg)

Of the seven runs through Antra, T02-C2 and T03-C1 ended wrongly although the developer's work was finished and correct.

- **F7, confirmed (T03-C1).** Claude left tests running in the background and was woken up again, so it reported three successful results in one turn. Antra accepts one and marks the turn as failed. The owner sees only "the native turn failed". Antra also missed 631,021 tokens and $0.12 of that turn.
- **F6, cause inferred (T02-C2).** The review was ended after 43 seconds and reported as stopped by the owner. Nobody had pressed Stop. The likely cause is a checkpoint that could not be stored. The original error was written only to a terminal that the benchmark cannot read.

What worked in every run through Antra: the configured model and effort, isolated worktrees, instructions equal to the native runs, live progress, and no process left behind. The owner's earlier records were unchanged after each run. Antra's token count matches the harness in 22 of 23 turns; the exception is F7.

## Quality

![Quality of the finished code](charts/quality.svg)

The hidden tests do not separate the configurations. One difference appeared in review. T05 requires "Unknown" when a degraded answer names no unhealthy dependency. The Codex reviewer noticed that a blank name was shown as "Degraded: ". After the runs, all six T05 results were checked for it:

- Both teams with only Claude kept the mistake, with and without Antra.
- Both teams with a Claude developer and a Codex reviewer found and fixed it in the first review round.
- Both teams with only Codex did not have it at the end.

In this sample, the choice of reviewer mattered and the orchestration did not.

## Tokens and cost

![Processed tokens](charts/tokens.svg)

![Cost reported by Claude Code](charts/cost.svg)

**Developer turn.** With Codex, Antra used 30 %, 4 % and 3 % fewer tokens than native. With Claude it used more in all four pairs, and in three of them Claude also made more requests. Each request reads the whole context again. Most of these tokens are cached, so the cost rises less than the count.

**Natural variation is large.** The developer turns of T05-A2 and T05-A3 had the same prompt, model and settings. They used 163,611 and 310,416 tokens. A single difference of less than about two times can therefore be chance.

**Whole workflow.** Much of the extra use in T05 comes from turns that a defect caused:

| Team | Native | Antra | Antra without those turns | Cause |
|---|---|---|---|---|
| Claude + Claude | 0.26M | 0.79M (3.0×) | 0.47M (1.8×) | F5, an extra verification turn |
| Codex + Codex | 0.67M | 2.01M (3.0×) | 1.21M (1.8×) | F1, three turns after the first approval |
| Claude + Codex | 0.92M | 1.16M (1.3×) | 0.93M (1.0×) | F1, an extra verification turn |

The fourth column is a subtraction, not a measurement.

Codex reports no cost. Its use of the five-hour subscription window in T05 was 13 % for B2 and 31 % for C2.

## Time

![Elapsed time](charts/duration.svg)

In T02 the developer turn took the same time for Claude and 46 seconds less for Codex. In T05 it took 2 to 10 seconds longer for Claude and 68 seconds longer for Codex.

In T05 the whole workflow took 41 seconds longer with Claude, 27 seconds longer with the mixed team, and 9 minutes longer with Codex. About 5 of those 9 minutes belong to the turns that F1 caused.

Do not read T03 as overhead. The agents mostly waited for the repository's race tests. Claude reports 168 seconds of model time for T03-C1 and 104 seconds for T03-A1. The rest of the 3,830 seconds is repeated test runs, a ten-minute test timeout and about 20 minutes of waiting for a wake-up.

## Processor and memory

![Processor time](charts/cpu.svg)

![Peak memory](charts/memory.svg)

Antra and its WebView hold about 400 MB of physical footprint, whatever the task. That includes the owner's window and a development build. On top of that, tests and compilers decide the peak: up to 2.9 GB in T02. In T02 and T03 the tests also decide the processor time.

## Code discovery

![Code discovery in the developer turn](charts/code-discovery.svg)

Antra has no index of the repository, and the agents search with the same tools in both cases. Through Antra they opened the same number of files or fewer, and in most pairs they read a similar amount of text. Fewer files is not better by itself: all results passed the same tests.

## Human effort

![Steps a person has to start in T05](charts/human-effort.svg)

Antra needs three actions, however many review rounds there are. Without Antra, a person starts every session and passes on the text. That makes two actions when the first review approves and two more for each further round. T05-B2 also left its change without a commit, because the Codex sandbox keeps `.git` read-only. Antra delivered the Codex result as a commit.

These are counted steps. The time a person needs was not measured.

## What to fix first

1. **F7.** Accept several result events in one Claude turn, and count all their usage. Correct work is lost today.
2. **F6.** Keep and show the first error when a checkpoint cannot be stored. Then reproduce the case and confirm the cause.
3. **F1 and F5.** Do not ask for `npm ci` without a lockfile, accept "not applicable" for additional checks, and accept chained commands as evidence. These cause most of the extra tokens in T05.
4. **F3.** End the harness when the application dies, and recover the usage of the cut-off turn.
5. **F2 and F4.** Show the real reason for a budget stop, and give evidence rows unique keys.

After these fixes, repeat T02, T03 and T05 several times per configuration. Only then can the overhead be given as a range.

## Limits of this benchmark

- One run per configuration, on one machine, with subscription services whose speed varies.
- The 4M token limit was too low. It cut T01-A1 before the document was written, and the review of T03-C2. T01 therefore gives no comparison.
- Three T01 runs are deferred. The security audit, T04, was prepared but not scheduled.
- The limit is not part of Antra, but T03-C2 still counts as not completed.
- T02 and T03 are real defects of Antra's own repository, and T05 is small and synthetic. Other projects may behave differently.
- T05-A2 ran before T03-B1, because the Codex window was too full. The rest followed the planned order.
- The blank-name check was added after the runs.
- The runs used the owner's running development build, which already held 54 issues.
- While reading the evidence, the benchmark's own collectors were corrected several times and the stored records were evaluated again. No run was repeated or left out.

All executions together, including the gate, used 14.1M Claude tokens ($5.54 as reported) and 14.1M Codex tokens (32 % of the weekly window).

## Where the evidence is

| File | Content |
|---|---|
| [manifest.json](manifest.json) | Revisions, settings, limits, approvals |
| [README.md](README.md) | Method and commands |
| [results/summary.csv](results/summary.csv) | Every figure per run and scope |
| `results/timeseries.csv` (not committed) | Memory and processes per second |
| [results/verification.json](results/verification.json) | Hidden tests and changed files |
| [results/gate.md](results/gate.md) | Runtime gate, F1 to F5 |
| [results/findings.md](results/findings.md) | F6, F7 and the effects of the limits |
