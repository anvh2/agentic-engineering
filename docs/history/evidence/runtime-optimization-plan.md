# Runtime optimization plan (AEP-12 follow-up)

> **Historical** (dated 2026-12-09). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Branch `feat/runtime-optimization-aep12`, stacked on `fix/m0.1-usage-reliability`. Started 2026-12-09.

Goal: raise the completion rate of real engineering tasks while lowering processed tokens, turns, attempts and sessions, without weakening quality, security, independent review or evidence. A cheap failed execution is not an optimization.

Evidence labels used below: **hermetic** (unit, fixture, AgentMock), **build** (compiles and passes static checks), **native** (a real Claude or Codex turn through the owner app). Nothing is called native unless a native turn ran.

## Baseline (AEP-12, observed)

| Metric | Value |
| --- | --- |
| Processed input | 1.82M tokens |
| Output | 23.9k tokens |
| Turns / attempts / native sessions | 10 / 2 / 4 (6 resumed turns) |
| Wall time | about 15 minutes |
| Cost | Claude $0.5614; Codex unreported (not zero) |
| Persistent sessions | OFF |

Targets for a comparable workload: at most 400k processed input, 2 to 4 turns, 1 attempt, at most 2 sessions, no false gate failure, no missing command failure, no unexplained usage discrepancy, correct delivery and isolation.

Observed per-turn size (owner database, AEP-12 turns): a Claude turn reads 125k to 177k cached input with 6 to 14 uncached tokens; a Codex turn reads 93k to 269k cached input with 0.7k to 26k uncached. The Developer and Reviewer bootstrap is about 9 KB (about 2.3k tokens, audit below). So the processed-input total is dominated by the native harness's own context re-read on every model request, and the lever Agentic Engineering controls is **how many turns and requests run**, not the size of its own prompt.

## Workstreams

| ID | Workstream | Status | Acceptance criteria | Evidence |
| --- | --- | --- | --- | --- |
| A | Native telemetry completeness | Done (hermetic) | The AEP-12 batched `git add` / `git commit` failures reach Evidence, Activity and the gates with source and batch position; an unreadable record is UNAVAILABLE, never complete; no command is invented; replayed streams are not doubled; resumed threads read only their latest turn | commits `c107692`, model/effort attribution in the F commit; ADR-009 |
| B | Deterministic reviewer gates | Done (hermetic) | No keyword matching; automated / evidence / manual / conditional kinds; the AEP-12 criterion text passes by inspection; a claimed test run must be real; follow-up reasons match the criterion; reviewer prompt stays within the 3400-byte phase ceiling | commit `fa87b68`; ADR-010 |
| C | Instruction hierarchy and Git ownership | Done (hermetic) | Binding vs overridable rules are explicit and tested; a Director or task can ask for a refused Git attempt as a probe; the sandbox is unchanged; the runtime owns commits and delivery | commit `2659be0`; ADR-011 |
| D | Context efficiency | Measured; no change justified | Per-source context measured; changes only where a source is large and avoidable | bootstrap audit below |
| E | Persistent sessions | Validated hermetically; default stays OFF | ON vs OFF on equivalent workloads; enabled by default only with a measured benefit | native comparison below |
| F | Cost accounting and budgets | Partly done | Codex model attributed from the record; unknown cost never zero; limits labelled enforceable, advisory or post-turn | commit for model attribution; limits table below |
| G | Orchestration | Covered by A to C | Fewer follow-up turns and failed attempts from false gates | benchmark below |
| H | Lead UX | Done (build) | Start fresh visible beside Retry; refusal names it; explicit Request changes in review | commit `feat(ui)`; native UI check below |

### D. Context measured (bootstrap, no inference)

`TestBootstrapPayloadAudit` against the real knowledge checkout (the instruction text a Developer or Reviewer receives at session start; the same size in FULL_BOOTSTRAP and MANIFEST_FIRST because the checkout already ships a compact bootstrap):

| Role | Languages | Effective bootstrap | Estimate | Loaded / available documents |
| --- | --- | --- | --- | --- |
| Developer | go | 8,903 B | about 2,226 tokens | 4 / 1 |
| Developer | go, typescript | 9,201 B | about 2,301 tokens | 4 / 2 |
| Reviewer | go | 9,093 B | about 2,274 tokens | 4 / 1 |
| Reviewer | go, typescript | 9,390 B | about 2,348 tokens | 4 / 2 |

All are inside the 24 KB document-body budget. Resumed turns do not resend the bootstrap, and the follow-up and re-review prompts are deltas. The remaining context is the native harness's own base context, which is outside this application's control.

### F. Limits and their enforcement

| Limit | Value | Enforcement |
| --- | --- | --- |
| Attempts per issue | 3 | enforceable (refused before launch) |
| Review rounds per attempt | configured, default 3 | enforceable |
| Reviewer verification follow-ups | 1 | enforceable |
| Per-issue spend, HARD | settings | enforceable only where the harness reports cost before the turn ends; Claude yes (native cap), Codex no, so HARD is refused for Codex turns |
| Per-issue spend, WARN | settings | advisory |
| Token and duration totals | observed | post-turn: known only after the turn ends |

## Benchmark protocol

Equivalent workload: one docs-only evidence task in a throwaway project, Codex Developer and Claude Reviewer, criteria written with explicit kinds, worktree isolation, local delivery. Finite limits set before native runs: at most 6 turns, 2 attempts, total native spend ceiling $5 (Codex cost recorded as unreported, separately). Cold and warm cache are reported separately where the provider reports them.

## Native results (observed through the owner app, 2026-12-09)

Same workload both times: the AEP-12 probe rewritten with explicit criterion kinds and a probe request, Codex Developer (`m1-codex-dev`, gpt-6.1-sol, medium) and Claude Reviewer (sonnet 5.5), isolated worktrees, `NO_COMMITS`, accepted with Keep isolated. Single samples on a cold cache: the model work is not identical between runs, so differences between rows are indicative, not attributable.

| Metric | AEP-12 baseline | AEP-13 (persistent OFF) | AEP-14 (persistent ON) | Target |
| --- | --- | --- | --- | --- |
| Processed input (uncached + cache read + cache write) | 1.82M | **578,654** | **469,627** | at most 400k |
| Output tokens | 23.9k | 6,895 | 6,197 | |
| Turns | 10 | 2 | 2 | 2 to 4 |
| Attempts | 2 | 1 | 1 | 1 |
| Native sessions | 4 | 2 | 2 | at most 2 |
| Review follow-up turns | 1 or more | 0 | 0 | |
| Wall time | about 15 min | about 2.5 min | about 2.2 min | |
| Claude cost (reported) | $0.5614 | $0.1619 | $0.1538 | |
| Codex cost | unreported | unreported | unreported | recorded separately, never zero |
| Codex model on the usage row | blank | gpt-6.1-sol | gpt-6.1-sol | |

Per turn (input = uncached + cache read + cache write): AEP-13 Codex 418,959 and Claude 159,695; AEP-14 Codex 353,601 and Claude 116,026. Native spend for both runs: $0.32 Claude plus Codex, well inside the $5 ceiling.

### Target verdicts

| Target | AEP-13 | AEP-14 |
| --- | --- | --- |
| 2 to 4 turns, 1 attempt, at most 2 sessions | met | met |
| No false gate failure | met: the conditional AC-5 was `NOT_APPLICABLE`, the other six passed by inspection, no follow-up | met |
| No missing command failure | met: the `git add` and `git commit` exit-128 results appeared in Activity and Evidence, marked as recovered from the Codex session record | met, through the persistent app-server path |
| No unexplained usage discrepancy | met: usage rows complete, Codex model attributed | met |
| At most 400k processed input | **missed** (578,654) | **missed** (469,627) |

### Bottleneck for the missed target

The Codex Developer turn alone is 419k (OFF) and 354k (ON) of the total, and 392k and 330k of that is cache read. A turn makes about 10 to 15 model requests; each re-reads the native harness's own context (tool catalogue, skills, MCP definitions, its system prompt) before any task text. The application's own bootstrap is about 2.3k tokens, so trimming it cannot reach the target. What remains controllable is the number of model requests a Developer makes: this probe task asked for about a dozen shell commands plus reading three files and writing a report, and the Developer made them in sequence. Reaching 400k for this workload would need the harness's base context to shrink or the Developer's tool calls to be batched, neither of which Agentic Engineering owns. The 1.82M to about 0.5M reduction came from removing the failed attempt, the false-gate follow-up and the resumed-turn overhead, not from a smaller prompt.

### Persistent sessions, ON versus OFF

AEP-14 processed 19% fewer tokens than AEP-13 and ran slightly faster, but the Codex turn made a different number of requests in each run, so the difference cannot be credited to persistence. Both modes resume the native session, and the large cost (cache reads of the harness's own context) is the same in both. The persistent path did run natively for Codex (10 per-request usage events) and its command reconciliation worked. Default stays OFF: there is no measured token benefit, only an unattributed difference in one sample, and persistence adds failure modes (lost process, fallback to per-turn). The live setting was changed to ON for AEP-14 and restored to OFF afterwards.

### Native findings that changed the code

1. The first native Codex turn after the reconciliation fix exposed two script shapes the parser could not align (a non-tool `text()` print and `Promise.allSettled`); a third (AEP-14, commands mapped from a list) followed. All three are fixed and tested. Scanning the real rollouts afterwards resolved all 10 batches of AEP-13 and 16 of the 17 commands of AEP-14; the remaining one is reported as unrecoverable, never invented.
2. The effective model and effort for a Codex exec turn are now observed from Codex's own record instead of reading UNAVAILABLE.

### Limits of this evidence

- Two native runs, one workload, single samples. Nothing here is a statistical claim.
- The parser fixes for the second and third script shape were validated against the real rollouts after the fact; the live app that produced AEP-13 and the first half of AEP-14 ran the earlier parser (its PARTIAL notes are visible in those executions).
- Delivery used Keep isolated. Local commits, patch export and pull-request delivery were not exercised in this run. Retry, Start fresh, Request changes and the HARD budget were exercised natively afterwards; see [m1-native-acceptance-2026-12-10.md](m1-native-acceptance-2026-12-10.md).
- No Claude-on-Codex reviewer and no frontend or backend code-change task was benchmarked.
