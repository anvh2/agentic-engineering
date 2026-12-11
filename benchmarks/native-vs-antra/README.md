# Antra Engineering Benchmark V1: native and orchestrated execution

This benchmark answers three separate questions about one frozen revision of Antra:

1. **Runtime correctness.** Does Antra run the real Claude Code and Codex harnesses correctly, including review, recovery and delivery? Answered with GO or NO-GO.
2. **Overhead.** What does Antra add in tokens, time, memory and CPU compared with the same harness, model and effort used directly?
3. **Effectiveness.** Is the engineering result better, equal or worse?

Every configuration runs once per task. One run shows what happened, not what usually happens, so no difference here is statistically significant.

The results are in [report.md](report.md) and, with interactive charts, in `report.html`.

`manifest.json` holds the exact revisions, hashes, models, settings, order, limits and the approval. This file explains the method.

## Configurations

| ID | Who does the work | Models, all at medium effort |
|---|---|---|
| A1 | Claude Code alone | claude-sonnet-5-5 |
| B1 | Codex alone | gpt-6.2-astra |
| C1 | Antra: Claude developer, Claude reviewer | claude-sonnet-5-5 twice |
| C2 | Antra: Codex developer, Codex reviewer | gpt-6.2-astra twice |
| C3 | Antra: Claude developer, Codex reviewer | claude-sonnet-5-5, gpt-6.2-astra |
| A2, B2, A3 | The native counterparts of C1, C2 and C3: one developer session and a fresh reviewer session | as C1, C2 and C3 |

Antra does not start an issue without a reviewer, so C1 and C2 always contain a second agent. Each result is therefore reported twice:

- **Task**: the first implementation turn. This is the fair comparison of A1 with C1 and B1 with C2.
- **Workflow**: everything until the result waits for the owner, including review and revisions.

A2, B2 and A3 follow a fixed script: implement, review in a new session, send blocking findings back to the first session, at most three rounds. That is the same limit as in Antra. Codex has no supported way to start subagents in the installed version, so one method serves both harnesses.

## Tasks

| ID | Task | Source revision | How the result is checked |
|---|---|---|---|
| T01 | Explain how an issue is executed; read only | ace7ee3 | 25 facts scored against a rubric; every `file:line` reference checked by script |
| T02 | Find and fix memory growth in streamed replies | 96b50f1, before the fix | 5 hidden tests, one of which measures allocation |
| T03 | Tell agents what their worktrees lack | aaf4730, before the fix | 4 hidden tests |
| T04 | Security audit; read only | 04cb394 | 11 known defects; other findings are reproduced by hand |
| T05 | Versioned health answer in a Go service and a web client | synthetic | Hidden Go and web tests, and the delivered commit |

The phases of the assignment do not schedule T04. It is ready but not part of the proposed budget.

Each fixture is a repository with a single commit, without history, remote or any text that names the defect. The hidden tests of T02, T03 and T05 fail on the fixture and pass with the reference solution, so they tell a fix from no fix.

## What is the same for both kinds of run

- The repository, task text and acceptance criteria.
- The role and engineering knowledge instructions. Native runs get the exact text that Antra injected for the same task and role, taken from an offline run.
- The harness binary, model, effort, sandbox mode, Claude skill exclusions and environment variables.
- An empty Go build cache, filled from the same offline module cache.

What differs is what Antra adds: its collaboration protocol and tools, worktrees, the reviewer, evidence and delivery. For T05, native runs are also asked to commit the result, because Antra does that itself after acceptance.

## How a run is measured

**Antra runs** go through the real interface in a headless browser: the issue's card is dragged to In Progress on the Working board, the run is watched live, then accepted and delivered as a local commit. The crash drills use data directories of their own. All other Antra runs happen in the owner's running application and its data, driven through its local bridge (`owner.py`), so the owner can follow them there. They are in a separate project with the reference project's configuration, because an execution gets a worktree of every repository of its project. Dedicated agents carry the models of the benchmark. No existing project, agent or global setting is changed, and all earlier records are compared with a backup after every run. The size of the data and the age of the process are recorded for each run, because they affect memory and start-up.

**Time** starts when the card is dropped or the native process is launched. It ends when the last turn ends (task) or when the result waits for the owner (workflow). Application start, acceptance and delivery are reported separately.

**Tokens** come from the harnesses' own session files, which exist for both kinds of run. They are compared with the total the harness reports at the end of a turn and with what Antra recorded. A difference above 2 % is reported as not reconciled.

**Cost** is the API-equivalent estimate that Claude Code reports. Codex reports none, so its cost stays empty. Both run on subscriptions; consumed quota is listed for Codex, and Claude does not expose it.

**Memory and CPU** are read from the macOS kernel once per second for the whole process tree: Antra, its WebView, the harnesses and everything they start. Resident memory counts shared pages more than once; the physical footprint does not. Processes that live for less than a second can be missed. The controller's own use is recorded separately.

**Files, reads and commands** are derived from the tool calls in the session files. A search over a pattern such as `*.go` does not count as reading those files.

**A missing figure is an empty cell, never zero.**

## The runtime gate

Comparison starts only after these checks pass with the real harnesses. If a mandatory one fails, the evidence is kept and the comparison does not start.

| Check | Where |
|---|---|
| Login, effective model and effort | All four gate runs, from the native session files |
| Execution, injected context and live streaming | T05-C1, T05-C2 |
| Developer and reviewer cooperation, criteria and evidence | T05-C1, T05-C2 |
| Stop, Retry, crash of the application, recovery, Start Fresh | GATE-C1, GATE-C2 |
| Isolation of worktrees, sessions and earlier attempts | GATE-C1, GATE-C2 |
| Token accounting | T05-C1, T05-C2: three accounts agree within 2 % |
| Budget enforcement | GATE-C1, GATE-C2: a hard budget of one cent |
| Acceptance and local commit | All four |
| No process left, clean exit | All four |

## Isolation

- The controller's files are in `~/.ae-bench/v1`, which participants are told nothing about. A participant works in `~/ws/<hash>`, and that directory is moved away after each run.
- Claude's project settings deny reading the controller's files, the original repository and earlier sessions, and deny web tools.
- **Codex cannot be prevented from reading other files or using the network** with the owner's configuration. The task text forbids it, and every run is searched for such access afterwards. A run that looked at a solution is reported as contaminated, not removed.

## Limits

- A run warns at 500,000 processed tokens and stops at the limit in the manifest. The check reads the session files every five seconds, so one more request can pass.
- A run stops after 90 minutes.
- A run with Codex starts only while less than 60 % of the five-hour window is used. Until then, a run that needs only Claude may go first. Waiting for the window is not part of any measurement.
- Totals for the whole program are in the manifest. `program.py` starts nothing beyond them.
- There are no automatic retries, and no run is overwritten or left out.

## Known weaknesses

- One repetition, one machine, and subscription service whose speed varies.
- The controller knows the configurations. T01 and T04 are scored from copies without names to reduce that bias.
- The T04 list was made by the engineer who fixed the defects. It is not complete.
- The owner's application is a `wails dev` build of the frozen sources. It is not the production binary, it keeps memory from earlier runs, and the owner's own window is part of its process tree. Application start is measured only in the drills.
- Antra ends a turn after 200 tool calls, 60 minutes or 10 silent minutes. Native runs have no such limits. This is part of the product and is not equalized.
- A provider may still have parts of a prompt cached from an earlier run. Configurations alternate, and the cached tokens of each first request are recorded.

## Commands

```
python3 scripts/test_collectors.py      offline tests of the collectors
python3 scripts/verify.py selftest      rubric, reference checker and finding paths
python3 scripts/fixtures.py check       hidden tests against fixture and reference solution
python3 scripts/runner.py antra --task T05 --config C1 --mock
python3 scripts/drill.py --config C1 --mock
python3 scripts/program.py status
python3 scripts/report.py              charts and report.html from results/ and report.md
python3 scripts/program.py next         needs approval; runs one execution
```
