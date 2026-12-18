# Engineering review of the Product Research deliverables, and of the docs PR (cycle 2)

- Reviewer: Engineering role (independent cross-review). Written 2026-12-15.
- Code baseline: `anvh2/agentic-engineering` master `51554ae5`, read-only at `/home/user/w/ae`. Docs PR: branch `docs/consolidate-2026-12` (`c561e341`), read-only at `/home/user/w/ae-docs`.
- Reviewed: `market/market-landscape.md` + `market/sources.csv`; `users/evidence-review.md`, `users/user-segments.md`, `users/validation-kit.md`, `users/sources.csv`; F-006; audit `test-output/SUMMARY.md` and raw `go test -json` output.
- Method: every statement about what Antra does was checked against code (file:line below, paths under `app/`). 11 competitor and evidence claims were opened at the cited URL on 2026-12-15 (several were served as stored copies, noted). 40+ factual claims in the docs PR were checked against code, workflows and the audit run.
- Nothing in the deliverables or the repository was modified.

## Verdicts

| Deliverable | Verdict | Blocking | Should fix | Nit |
|---|---|---|---|---|
| `market/market-landscape.md` + `sources.csv` | **Changes requested** | 1 (M1) | 4 | 2 |
| `users/evidence-review.md` | **Approve with changes** | 0 | 4 | 2 |
| `users/user-segments.md` | **Approve with changes** | 0 | 3 | 1 |
| `users/validation-kit.md` | **Changes requested** | 1 (V1) | 3 | 0 |
| Docs PR `docs/consolidate-2026-12` | **Approve with changes** | 0 | 3 | 3 |

Overall: the research is careful and mostly well labelled; the arithmetic in the segment scores and the survey margin of error is correct. The problems are concentrated where the research describes Antra itself: it slightly over-credits Antra (cross-vendor review is not enforced, Codex cost is not recorded, there is no exportable evidence record), states the subscription-terms position as settled when Antra's own code says it is not, and overstates F-006's 2.2-2.5x figure as plan-limit consumption. The validation kit assumes measurements Antra cannot capture today. The docs PR is accurate on every count, name and number checked; its weak spot is test durations.

## 1. Antra claims checked against code

| Claim in the deliverables | Where | Code evidence | Result |
|---|---|---|---|
| Native harness launch: unmodified `claude` and `codex` CLIs | market §1.7, F5; segments header | Issue turns run the user's CLI: `claude -p --output-format stream-json …` (`internal/external/agent/claude.go:56`), `codex exec --json --sandbox workspace-write …` (`codex.go:30`), spawned by `exec.Command(spec.Path, …)` (`launch.go:103`). No bypass flag. **But Director chat goes through `claude-agent-acp`, which embeds the Claude Agent SDK** (`internal/external/acpadapter/manifest.go:66-112`, `LicensePending`, note "Legal confirmation is open") | True for issue work; incomplete for chat (see M1) |
| BYO subscriptions | segments header; market F5/I4 | The CLI process inherits the user's environment and its own sign-in; Antra stores no Anthropic/OpenAI credential, only a per-turn MCP bearer token (`execution/runtime/credentials.go`) | True (an API key in the CLI's env would also be used) |
| Independent reviewer; cross-model review | market §1.9, I2; segments header "(cross-model possible)"; kit H2 "enforced independent review" | `start.go:283` requires assignee ≠ reviewer (different **agent**), nothing requires a different harness or model. No default team is seeded | "Independent agent" enforced; "cross-vendor" is a configuration, **not enforced** |
| Review loop with round limit, escalation | evidence-review §4.2; kit H2 | `defaultMaxReviewRounds = 3` (`workflow/service.go:28`), round check `review.go:163`, escalation of repeated rejection `review.go:147-157` | True |
| Only the human accepts | segments header; kit Q15 | Accept requires `IN_REVIEW` (`workflow/accept.go:110,138`); agents have only 4 MCP tools, none accepts (`handler/mcp/server.go:234-253`) | True |
| Evidence recorded: turns | segments header | `execution_turns` (`db/migrations/057_target_models.sql:283`) | True |
| Evidence recorded: commands run | market §1.6; kit H2 | `COMMAND` observations in `execution_events.payload` (057:305-310); Codex commands reconciled from rollout, can be `PARTIAL`/`UNAVAILABLE` (`workflow/evidence.go:78-88`) | True, with a stated Codex gap |
| Evidence recorded: usage and cost | segments header; market §1.6, Q5; kit H2 | `usage` table, `cost_micro_usd` NULL = unknown (057:399-418). Claude turns: the CLI's own `total_cost_usd`, stored as `ESTIMATED` (`agent/claude.go:413,776`; `observability/usage.go:222-225`). **Codex turns: no cost, `UNKNOWN`** (`agent/codex_test.go:98` asserts `CostUSDEstimate == nil`) | Partly true: Claude cost is an API-price estimate, Codex cost is not recorded |
| Requests per turn | kit §6 | Per-request records in traces (`agent/requests.go`, `workflow/turn_trace.go:414` `requests_observed`), DuckDB | True (in the Tracer, not in SQLite) |
| Share of plan limit used | kit §6, H3 | Not recorded. Only a limit-hit error is detected (`agent/agent.go:69-72`, `runtime/runner.go:301` `ProviderLimited`) | **Not capturable** |
| Snapshot reviewed | kit H2 | `delivery_repositories.snapshot_commit`, `patch_checksum` (057:453-470); patch preview with checksum (`workflow/evidence.go:58-75`) | True |
| Reviewer claims vs observed commands | kit H2 | Reviewer verification is free text, not parsed (docs `runtime.md` §2); only check is "assignee ran N passing tests" on a disputed rejection (`workflow/summary.go:101-120,251`) | Partly: both are shown, no automatic comparison |
| Delivery ends at a draft PR | segments header; market | `gh pr create --draft` (`external/remote/github.go:136`); policies `KEEP_ISOLATED` (default), `EXPORT_PATCHES`, `LOCAL_COMMITS`, `PULL_REQUESTS` (migration 056:31, 057 projects default) | True as an upper bound; default delivers nothing |
| An evidence record that lands on GitHub / can be handed to a client | market I3; segments SEG-E/SEG-G | PR body is one line: "Delivered by Agentic Engineering from the reviewed snapshot <sha> … This is a draft" (`service/delivery/engine.go:396`). No export of verdicts, commands or cost exists | **Not built** |
| macOS only | segments header, C-07 | Desktop packaging only for darwin (`build/darwin/`, `cmd/link_darwin.go:1`, `release.yml` arm64); process table darwin-only (`agent/process_table_darwin.go`) | True for the shipped app |
| Per-role scoped knowledge | segments header; T6 | `knowledgeApplicable` filters by role and language (`service/knowledge/select.go:28-52`); 24 KB bootstrap (`knowledge/types.go:5`) | True |
| Request overhead 2.2-2.5x (F-006) | evidence-review T9; segments SEG-A; kit H3 | F-006: 3 tasks, **Claude/Claude only**, one run each, Antra `49ce21f`, requests 2.2-2.5x but reported cost 1.45-1.81x | Correctly cited number, over-read as plan-limit use (U5) |
| No outbound product telemetry | kit H5 "trial telemetry" | Only a loopback OTLP **receiver** (`handler/otlp/receiver.go`); no analytics client | Trial telemetry does not exist (V1) |

## 2. Issues: `market/market-landscape.md` and `market/sources.csv`

**M1 (blocking). The subscription-terms position is stated as settled; Antra's own code says it is not.**
- Evidence: §1.7 "Antra's native-harness design is the compliant pattern" and F5. The legal page (S53, fetched) adds two conditions the doc drops: "preinstalling or running Claude Code in your products or services … requires agreeing to our Commercial Terms of Service", and "Developers building products … including those using the Agent SDK, should use API key authentication". Antra's issue turns run the unmodified CLI with the user's login (compliant pattern), but Director chat runs `claude-agent-acp`, a binary that embeds the Claude Agent SDK, against the user's subscription login (`acpadapter/manifest.go:66-112`, licence status `LicensePending`, "Legal confirmation is open"). S57 (fetched) also confirms that `claude -p`, the mode Antra uses for every issue turn (`claude.go:56`), draws on subscription limits, and that a change to Agent SDK and third-party-app usage was only paused (15 Jun 2026).
- Change: in §1.7 replace "Antra's native-harness design is the compliant pattern, but it is not a moat." with "Antra's issue turns follow the pattern Anthropic's terms describe (the unmodified `claude` binary, each user's own sign-in), subject to the Commercial Terms condition for products that run Claude Code. Its Director chat uses an Agent SDK-based adapter on subscription sign-in, which the terms steer to API keys; Antra's code marks this as open legal confirmation. Inference; not a moat." Add the two conditions to F5 and to `sources.csv` S53, and add a Q7 to §8: "Get written confirmation from Anthropic for (a) a desktop app that launches the user's `claude -p`, (b) the ACP/Agent SDK chat path on subscription sign-in."

**M2 (should fix). Antra is credited with a cross-vendor reviewer it does not enforce.**
- Evidence: §1.9 and I2 speak of "independent, cross-vendor review"; §6 says no product "requires a different vendor's reviewer by policy". Antra does not either: `start.go:283` only requires a different agent.
- Change: in I2 write "an independent reviewer agent (Antra enforces a different agent; a different vendor is the user's configuration today)". If enforced cross-vendor review is to be a claim, list it as a product gap, not a capability.

**M3 (should fix). The "one record per change" gap is described as Antra's target without saying which parts Antra lacks.**
- Evidence: §1.6, §6, I2 list handoff, verdict, commands run, cost and human decision. Antra records all of them locally, except cost for Codex turns (`UNKNOWN`, `codex_test.go:98`) and with Claude cost as the CLI's API-price estimate (`claude.go:776`), and nothing leaves the machine (PR body, `engine.go:396`).
- Change: add after the §6 bullet: "Antra records these locally today, with two gaps: no cost for Codex turns and no export or PR attachment of the record (code at 51554ae5)." In I3, mark the GitHub check / PR artifact as not built.

**M4 (should fix). Labels: inferences presented as Empirical, and two label schemes across the cycle.**
- Evidence: §1.1 ends "Empirical", but "is now a commodity" is the lab's inference (`sources.csv` I01 says so). §1.7 and §1.9 carry no label though they are inferences. The users workstream uses Empirical / Survey / Vendor-funded / Community / Inference / Hypothesis; this file uses Empirical / Vendor claim / Press report / Community feedback / Inference / Hypothesis, so a merged reading cannot compare labels.
- Change: §1.1 "Empirical (products exist); 'commodity' is Inference (I01)". Label §1.7 and §1.9 "Inference". Add one line to §2 mapping the two schemes (Vendor claim = Vendor-funded applied to a capability or number; Press report has no users-side equivalent).

**M5 (should fix). Q1's benchmark cannot be run as written with Antra today.**
- Evidence: Q1 compares "Antra cross-review" with Claude Code Review, Copilot review and `/codex:review` on 20-40 historical PRs, measuring cost per review. Antra has no review-only mode: every execution starts with an assignee turn (`workflow/start.go`; no review-only path in `internal/`). Cost per review is available for a Claude reviewer (estimate) but not for a Codex reviewer (tokens only).
- Change: in Q1 add "Antra has no review-only mode, so either (a) give the assignee the historical patch to apply unchanged and score only the reviewer turn, noting contamination, or (b) add a review-only start as a small engineering item first. Compare cost in tokens per review turn; convert Codex tokens with list prices and label the result Estimated."

**M6 (nit). Q4 is partly answered by S22.** The Agent HQ post (fetched) says you can "Assign agents to existing pull requests to request changes or further analysis". Add this to Q4 so the trial checks whether that covers reviewing another agent's PR.

**M7 (nit). Conductor "future unclear".** TechCrunch (fetched) says core features keep working "until early next year". Replace "future unclear" with "core app works until early 2027 per TechCrunch; after that unclear".

## 3. Issues: `users/evidence-review.md` (and `users/sources.csv`)

**U1 (should fix). The OpenAI Codex plugin is called "reported" and "unverified"; it is verified, and its review gate is an enforced loop.**
- Evidence: S34 / C-26b cite a MindStudio blog, "not verified against OpenAI documentation". The market file verified it from `openai/codex-plugin-cc` (S50), and I re-read that README: `/codex:review`, `/codex:adversarial-review`, and an optional review gate where a Stop hook runs a Codex review and "the stop is blocked so Claude can address them first". That is an enforced writer-reviewer loop. §4 implication 2 and the T5 synthesis say DIY setups and plugins lack "an enforced loop"; that is no longer true.
- Change: replace S34 with the OpenAI repository (label Empirical, vendor docs); in T5 and §4.2 write "What they lack is a human acceptance step bound to a reviewed snapshot, and a durable per-change record; an enforced review loop exists in the Codex plugin's optional gate." Apply the same edit in `user-segments.md` (SEG-A counter-evidence) and `validation-kit.md` (H2 "Current evidence").

**U2 (should fix). Vendor-funded label applied inconsistently; vendor sources called independent.**
- Evidence: the label is defined as "published, commissioned or sponsored by a company that sells into the conclusion". S03 (Google RCT of Google's AI tools) is "Empirical; vendor-internal", S04 (Microsoft co-authors, Copilot) "Empirical; co-authored by Microsoft", S11 (JetBrains) "Survey" in the table but "Survey; Vendor-funded" in `sources.csv` C-04b, and the conflict note lists DORA (Google Cloud) among "independent sources". 
- Change: label S03, S04 and S11 "Vendor-funded" in the table and CSV; in the conflict-of-interest note replace "Independent sources (METR, DORA, Stack Overflow, academic papers)" with "Sources without a direct product interest in the conclusion (METR, Stack Overflow, academic papers; DORA is Google-run and weighted as such)".

**U3 (should fix). C-01 "roughly doubled" compares two different instruments.**
- Evidence: Stack Overflow (fetched) takes 31% from the 2025 main survey (~49k, self-selected) and 59% from a 1,100-person pulse; it does not describe the pulse method. The single/multiple/coordinated shares sum to 102% with no explanation.
- Change: C-01 "31% in the 2025 main survey vs 59% in an April 2026 pulse of 1,100 (different samples; direction, not size)". C-03: add "shares sum to 102%; question wording not published".

**U4 (should fix). F-006 caveats are missing where it carries a conclusion.**
- Evidence: T9 synthesis calls Antra's 2.2-2.5x request overhead "the largest product risk". F-006 measured 3 tasks, one run each, Claude assignee and Claude reviewer only, at `49ce21f`; reported cost rose 1.45-1.81x, and F-006 itself says requests are not the cost measure. A Claude-plus-Codex team splits the load across two plans.
- Change: "Antra Claude/Claude made 2.2-2.5x the requests and 1.45-1.81x the reported cost of native Claude on 3 tasks, one run each (F-006, Benchmark V1, older commit). Plan limits follow tokens and compute, so the cost ratio is the better proxy; a cross-vendor team spreads it over two plans. Not yet measured on the current code or cross-vendor."

**U5 (nit). C-23 subject.** VentureBeat (fetched): 47% of respondents say their organisations rely on the writing agent to review. Write "47% of respondents say their organisation relies…".

**U6 (nit). S-id collision with the market file.** Both files use S01… for different sources (S01 = METR here, claude.com/pricing there). Prefix one set (for example `U-S01`) before the workstreams are merged.

## 4. Issues: `users/user-segments.md`

**S1 (should fix). "A tool that halves their week is a non-starter" (SEG-A counter-evidence) and "burns plan limits faster" assert a 2x plan-limit effect F-006 did not measure.** Replace with the U4 wording, and keep "usage-limit cost" as the weakest point but as a hypothesis to measure (H3).

**S2 (should fix). The evidence record is treated as something a contractor or agency can hand to a client; Antra has no export.**
- Evidence: SEG-E "the evidence record is the product's natural deliverable to a client"; SEG-G JTBD "a record I can hand over". The record lives in local SQLite and DuckDB; the PR body carries only the snapshot SHA (`engine.go:396`).
- Change: add to K2 notes for SEG-E and SEG-G: "No export or shareable record exists today (code at 51554ae5); a hand-over would need an export or a PR attachment, which is a product item." Consider K2 = 4 for SEG-G.

**S3 (should fix). Header "usage, cost and traces recorded".** Change to "usage, Claude cost (CLI estimate; Codex cost not recorded), commands and traces recorded; delivery optional, at most a draft GitHub PR (default keeps the worktree)". Also "(cross-model possible)" is correct; keep it.

**S4 (nit). Cross-reference.** SEG-A barriers cite "F-006, C-40"; in `sources.csv` F-006 is C-39b and C-40 is usage limits. Write "(F-006 = C-39b; C-40)".

## 5. Issues: `users/validation-kit.md` (feasibility)

**V1 (blocking). Several confirm/kill measures rely on data Antra does not record.**
- "share of plan limit used" per issue (§6, H3): not recorded; only a limit-hit error (`agent/agent.go:69-72`).
- H5 "Trial telemetry (with consent)": Antra sends nothing off the machine; there is no usage telemetry.
- H2 evidence source "Trial logs (Antra's own recorded evidence)" for "user agrees the finding is real": verdicts and findings are stored (`messages` type `REVIEW`, 057:342-344), agreement is not.
- "accept/reject": acceptance is recorded (`ACCEPTED`); there is no Director "reject" action, only Stop, Start fresh, a comment, or Done by override.
- Change: add a "How each measure is captured" column to §5 and §6: turns, requests, tokens, verdicts, commands and Claude cost from Antra (participant exports a per-issue summary or shares a DuckDB/SQLite extract they review first); plan-limit share by reading `/usage` in Claude Code and Codex's status before and after each issue (manual, approximate); agreement and checking time on a researcher form; retention by self-report at day 7 and 14. Define "rejected" as Stop or Start fresh without acceptance within the trial.

**V2 (should fix). H2 has no comparison arm, so it cannot attribute catches to cross-model review.** Antra can already run the control: for each issue, also run a same-harness reviewer (assign a second Claude agent as reviewer when the assignee is Claude). Add: "Each participant's 3 issues are run twice where budget allows, cross-vendor and same-vendor reviewer, order alternated; report agreed findings per arm." This is the experiment I2 in the market file calls the only defensible claim.

**V3 (should fix). "Checking time with and without the evidence pack" is not a defined design, and "evidence pack" is not a product feature.** The same person cannot check the same change twice without learning. Change to: "alternate issues between 'diff only' and 'Antra's execution view (verdict, observed commands, usage)'", and replace "evidence pack" in H2 and Q15 with "the execution view (diff, verdict, observed commands, usage, Claude cost)".

**V4 (should fix). Cost in H3 and Q14 is framed as "about twice as many requests".** Use the U4 wording in Q14 ("uses more of your plan than one agent alone, about 1.5-2x in a small test") so the survey does not anchor on an unmeasured figure.

Feasible as written: the interview guide, survey, recruiting, the arithmetic of the thresholds (±12 pp at n = 60, p = 0.4 is correct), and the shadow trial's per-issue turns, requests, tokens, verdicts and observed commands.

## 6. Source spot-checks (fetched 2026-12-15)

| # | Claim (deliverable, id) | Source | Matches? | Note |
|---|---|---|---|---|
| 1 | Anthropic allows an end user to sign in to the unmodified Claude Code binary; bans routing subscription credentials; limits assume "ordinary, individual usage" (market S53) | code.claude.com legal-and-compliance | **Partial** | All three quoted correctly; omits "requires agreeing to our Commercial Terms" for products running Claude Code and "Agent SDK … should use API key authentication" (M1) |
| 2 | Agent SDK and `claude -p` draw on subscription limits; change paused 15 Jun; Max/Ultra/Team API credits from 7 Oct (market S57) | support.claude.com article 15036540 | Yes | |
| 3 | OpenAI Codex plugin: `/codex:review`, `/codex:adversarial-review`, optional review gate (market S50) | raw.githubusercontent openai/codex-plugin-cc README (stored copy) | Yes | Publisher not stated in the README; repo and marketplace are OpenAI's. Gate blocks Claude's stop until issues are addressed (U1) |
| 4 | Claude Approvals: policy file, `seats` per path, `claude: approves|comments`, observe mode, classifiers, blocks merge only as a required check, public beta Team/Enterprise (market S04) | code.claude.com approvals | Yes | |
| 5 | Copilot code review "balanced" = three reviewer models plus a combiner, 6 Nov 2026 (market S21) | github.blog changelog (stored copy) | Yes | |
| 6 | Agent HQ: assign Copilot, Claude, Codex or all three; draft PRs; Pro+/Enterprise; public preview, 4 Feb 2026 (market S22) | blog.github.com (stored copy) | Yes | Does not say whether native harnesses are used; mentions assigning agents to existing PRs (M6) |
| 7 | Bugbot from $40/seat to usage, avg $1.00-1.50/run, renewals after 8 Jun 2026 (market S12) | cursor.com blog (stored copy) | Yes | |
| 8 | Vibe Kanban shut down, most users free, continues as community OSS, 10 Apr 2026 (market S38) | vibekanban.com/blog/shutdown | Yes | "the vast majority are free users" |
| 9 | Meta acquired Conductor, terms undisclosed, cloud shut 20 Nov (market S39) | techcrunch.com | Yes | Core features continue to early 2027 (M7) |
| 10 | 47% rely on the writing agent to review; 45% review capacity top bottleneck; 82%, 26%, 18%; n = 377/325; CodeRabbit sponsor (users S21) | venturebeat.com | Yes / partial | Subject is respondents' reports about their organisations (U5); field dates not on the page |
| 11 | Agent use 31% → 59%; 69/17/16 single/multiple/coordinated; 68% prefer single agent; n = 1,100 (users S08) | stackoverflow.blog agents-on-a-leash | Partial | Figures match; 31% is from the 2025 main survey, 59% from the pulse; shares sum to 102% (U3) |

Figures-with-source-date-scope-limitation check: the market `sources.csv` and users `sources.csv` give source, publisher, date and label for every row, and the users table gives sample and limitation; the market CSV has no sample/limitation column (limitations are in prose and §2 "Not verified"). Acceptable; adding a limitation column to the market CSV would make them symmetric (not counted as an issue).

## 7. Docs PR technical accuracy (`docs/consolidate-2026-12`)

Checked and **correct** at `51554ae5` (45 claims):

| Area | Claims checked | Evidence |
|---|---|---|
| Wails bindings | 6 objects, 67 methods; 7/5/12/36/5/2 per object | `cmd/wails_bindings_test.go:10-24` |
| Config | 16 `AE_*` options and every default (10m ACP idle, 60m/10m/200/3 turn limits, 4096/100/250ms events, 5s/15s/2m, 64 MiB, 8/2/0 SQLite) | `config/config.go:40-117` |
| Models and schema | 22 table structs; latest migration 57; 21 indexes, 4 triggers, no `uid` in 057; message types `TEXT/HANDOFF/REVIEW`, sender types; `usage` cost kinds; `uq_knowledge_name_status` | `internal/models`, `db/migrations/057_target_models.sql` |
| SQLite connection | WAL, `synchronous(FULL)`, `busy_timeout` 10 s, `journal_size_limit` 4 MiB, 8/2 conns | `store/sqlite/storage.go:28,52-54` |
| DuckDB | 7 tables; `duckdb-go/v2 v2.20001.0` | `db/migrations/duckdb/001_telemetry.sql`, `go.mod:7` |
| Runtime | 4 MCP tools; `claude -p …` and `codex exec …` flags; `allowUnsandboxedCommands: false`; `acceptEdits` for implement only; 3 review rounds; 3 attempts; 10 phases, 7 attempt statuses, 5 issue statuses; turn limits in `workflow/guard.go`; adapter versions 0.115.0 / 2.13.0 / Node 22.23.5; min/tested CLI 2.1.328/2.1.332 and 0.172.0/0.174.0; 200 ms event coalescing; Tracer refresh 3 s; OTLP env from `claude_telemetry.go` | `handler/mcp/server.go:234-253`, `agent/claude.go:30,56,77`, `agent/codex.go:30`, `workflow/service.go:28-29`, `models/execution.go`, `models/issue.go`, `workflow/guard.go:23-26`, `acpadapter/manifest.go`, `handler/desktop/issue_events.go:15`, `frontend/src/observability/Tracer.tsx:43` |
| Knowledge | 24 KB bootstrap, 2 MiB per document, 32 MiB total; role/language applicability | `knowledge/types.go:5`, `knowledge/source.go:18-19`, `knowledge/select.go:28-52` |
| Data directory | `agentic-engineering/v2`, cache `agentic-engineering`, `runtime.lock`, `processes/`, `process-watcher.log`, `evidence/`, `adapters/` | `config/config.go:136-149`, `cmd/collaboration.go:52,118`, `cmd/process_watcher.go:13`, `cmd/application.go:72` |
| Delivery and release | Draft PR via `gh`; 4 policies; `macos-15`, 90 min, arm64, `--draft --prerelease`; `Antra`, 0.1.0; bundle id `com.wails.Agentic Engineering`; min macOS 10.13 | `remote/github.go:136`, migration 056:31, `.github/workflows/release.yml:19-80`, `wails.json`, `build/darwin/Info.plist:11,21` |
| CI | 4 workflows; 6 Linux race shards, `-tags integration`, 45m, excludes agent/acpclient/sqlite; SQLite job 25m; 3000-file rule; govulncheck v1.1.4; Gitleaks v8.30.1; nightly 19:00 UTC, 4 shards, 60m | `.github/workflows/ci.yml:34,61-104,188,237`, `macos-nightly.yml:7-37` |
| Rules and tools | `TestProductionDependencyBoundaries`, `TestModuleBoundaries`, `TestEveryTestFileBelongsToACodeFile`; golangci linters and `gofmt` formatter; Go 1.26.12, Wails v2.10.2; build tags `integration`, `agentmock`, `duckdbintegration`, `stress`, `nativeacceptance`; `release-scope.ts` four flags off | `tools/*_test.go`, `.golangci.yml`, `go.mod:3,11`, `frontend/src/release-scope.ts:2-5` |

Issues:

**D1 (should fix). `AGENTS.md` tells agents to run `go test -race ./...` with Go's default 10-minute timeout; that run will time out.** The audit (`go-test-race.txt`) measured `tests/execution` at 2031 s (34 min) under `-race` on a 4-CPU Linux host. README, `app/README.md` and `testing.md` all add `-timeout 45m`. Change the AGENTS.md rule to "`go test -race -timeout 45m ./...` in `app`".

**D2 (should fix). Test durations in `testing.md` are understated.** It says `internal/store/sqlite` "takes 5 to 10 minutes under -race" and `tests/execution` "needs more than Go's default 10-minute timeout". Measured on the audit host (4 CPUs, overlapping runs, so an upper bound): `internal/store/sqlite` 880 s (14.7 min), `tests/execution` 2031 s default build and 1938 s with `-tags integration` (32-34 min, 75% of the 45-minute timeout), whole default suite 2229 s. Change to: "`internal/store/sqlite` takes 5 to 15 minutes under `-race` (CI gives it 25); `tests/execution` takes about 30-35 minutes on a 4-CPU machine, close to the 45-minute timeout; CI splits it across six shards."

**D3 (should fix). ADR text contradicts the current schema without an amendment.** `decisions.md` ADR-018 D3 says messages have types `MAIL`, `HANDOFF`, `REVIEW`, `DIRECTOR`, `AGENT`, `SYSTEM` and conversations a `ref_source`; migration 057 has `type IN ('TEXT','HANDOFF','REVIEW')` (057:358), `sender_type` and `conversations.type`. ADR-008's note says the fingerprint "lives in `execution_turns.launch`"; 057 has no such column (it is in `execution_turns.metadata`, 057:290). `database.md` is right, so a reader gets two answers. Per the PR's own convention ("add a new ADR rather than rewriting"), add one dated amendment line under ADR-018 and ADR-008: "Schema as of migration 057: see database.md."

**D4 (nit). README and `app/README.md` present `go test -race ./...` as the everyday check without saying it fails on Linux.** The audit shows 20 failures in `internal/external/agent` and `internal/external/acpclient` ("list processes: unsupported operation"); `testing.md` mentions macOS, the READMEs do not. Add "on Linux, exclude `internal/external/agent` and `internal/external/acpclient` (they read the macOS process table), as CI does".

**D5 (nit). `nativeacceptance` also tags `cmd/acceptance.go`.** `testing.md` lists only `tests/execution/execution_test.go` and `tests/native`. Add `cmd/acceptance.go` (the acceptance wiring).

**D6 (nit). `testing.md` lists `app/tests/` subdirectories but omits `fixtures`.** Add it beside `helpers`.

## 8. What I would add to memory or follow up (for the main session to decide)

- Antra's Director chat uses `claude-agent-acp` (Agent SDK) on the user's subscription sign-in, flagged in code as open legal confirmation (`acpadapter/manifest.go`); issue turns use `claude -p`. Source: code at `51554ae5`. Relevant to any terms or platform-risk statement.
- Antra has no review-only mode and no export of the per-issue record. Source: code at `51554ae5`. Both block parts of the planned validation and benchmark work.
