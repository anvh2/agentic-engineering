# Engineering review of the cycle-2 product strategy

Reviewer: Engineering role (AERL). Date: 2026-12-15. Code: `/home/user/w/ae` master `51554ae5` (read-only; schema at migration 057). Reviewed: `strategy/strategy-proposal.md` (SP), `strategy/pdrs.md` (PDR), `executive-summary-vi.md` (VI), against `audit/audit-report.md` (AR) and `docs/v2/evidence/m2-readiness-audit-2026-12-12.md` (M2RA). Paths below are relative to `app/` unless they start with `docs/`. Effort figures are engineering estimates (Inference), not measurements. Nothing in the deliverables was edited.

## Verdict

**Approve the direction, with fixes before the founder reads it.** The product claims about Antra are mostly accurate: every "Fact" I checked holds in code, and the test numbers match the audit. Three things need fixing first:

1. The North Star Metric is presented as measurable today with a provided query. No such query exists, and the source label is wrong. The metric can be measured as a proxy, and the SQL is below.
2. The roadmap's "weeks of bounded engineering" and its "no new large refactors" rule do not match two items placed inside M2 or O5: review-only mode, and durable escalation (#196). Both change the workflow state machine, the same kind of change that the strategy defers for #195.
3. The proposed cross-vendor reviewer default is incompatible with HARD budgets. HARD refuses every Codex turn, so the PDRs must state that PDR-007 depends on PDR-012.

Of the remaining issues, eleven are should-fix and four are nits.

## Facts checked (all hold unless noted)

| Claim (where) | Code evidence at 51554ae5 | Result |
|---|---|---|
| Only the human accepts (SP §1) | Accept is reachable only from the desktop binding `handler/desktop/issues.go:106`; MCP has no accept tool, and its verdict schema says "a verdict is never Director acceptance" (`handler/mcp/server.go:165`) | Holds |
| Antra refuses a changed tree (SP §2 Q3) | Acceptance re-verifies the approved review and the unchanged trees (`service/execution/workflow/accept.go:109,141-144`, `review.go:186-198`); a change fails acceptance as "Acceptance refused" (`accept.go:42-48`). Delivery re-verifies the patch checksum (`service/delivery/engine.go:291-296`, `plan.go:153`) and blocks a PR whose head is not the reviewed commit (`engine.go:404-406`) | Holds; wording nit N3 |
| Only a different *agent* is enforced for review (SP §1, PDR-007) | `service/execution/workflow/start.go:283` compares agent IDs only; harness and model are free | Holds |
| Escalation without burning an attempt (SP §2 Q5) | `start.go:250,264-270` subtract escalated attempts; `worker.go:147-148,173-176`; ADR-016 `docs/v2/decisions.md:198-213` | Holds; the phase stays `FAILED` (`decisions.md:212`) |
| Codex cost unknown (SP §1, §5) | `external/agent/codex_test.go:98` asserts no estimate; `service/execution/workflow/budget.go:79-83` refuses Codex under HARD | Holds |
| PR body carries only the snapshot SHA (PDR-006) | `service/delivery/engine.go:396` (the commit message is the same, `:314`) | Holds |
| Can count accepted and reopened accepted issues (SP §6) | `executions.accepted_at` (057:218) set in `accept.go:56-58`; reopen is DONE→TODO only (`store/sqlite/issues.go:24,117-126`), logged as `STATUS_CHANGED` with `from`/`to` (`issues.go:221-222`); reachable in the UI (`frontend/src/services/issue-runtime.ts:91,143`); test `tests/execution/manual_completion_test.go:222` | Holds in code, but the label "(Fact, audit)" is wrong: the audit never says this (issue 1) |
| Test numbers (SP §1, VI §1) | `audit/test-output/SUMMARY.md`: race 688 pass, 20 fail, 4 skip (20 failures = acpclient 8 and agent 12); integration 253/0/3; coverage 75.4% hand-written | Holds |
| Snapshot integrity with full blob IDs (SP §2 Q5) | `external/workspace/publish.go:49,72` (`--full-index`) | Holds |
| Local evidence includes "who accepted" (SP §1, PDR-006) | No acceptor identity is stored: `executions` has `accepted_at` only (057:218); `delivery_events.actor` is `HUMAN`/`RUNTIME` (057:482) | **Overstated** (issue 9) |
| "Claude $ yes" (SP §6 table) | Claude cost is the CLI's API-price estimate, stored `ESTIMATED` (AR line 72) | **Overstated** (issue 8) |

## Issues

### Blocking

**1. The North Star is not "measured by a provided read-only query (validation kit §6.3)". That query does not exist, the source label is wrong, and the definition lacks a maturity rule.**
- Evidence: `users/validation-kit.md` §6.3 has queries for executions, reviews, tokens, issue counts and requests, but none for reopens or the NSM. The audit says nothing about reopens. A 14-day "not reopened" test means an acceptance only counts as final 14 days later; SP §6 does not say this, so a weekly figure would be inflated by recent acceptances that have had no time to be reopened.
- Measurement traps that the strategy should name (all verified):
  - (a) Times are stored as Go `time.Time.String()` text (`2026-12-15 08:00:00.123456789 +0000 UTC`). modernc's default is `formatTime` → `t.String()` (`modernc.org/sqlite@v1.46.1/conn.go:124-131`), and the DSN sets no `_time_format` (`store/sqlite/storage.go:49-56`). SQLite's `julianday()` returns NULL on these values; I confirmed this on the 057 schema. Every date calculation needs `substr(col,1,19)`.
  - (b) A reopen is not always a defect. It can also be a scope change, which overcounts escapes. Defects found after merge on GitHub never reach Antra unless the user reopens the issue, which undercounts them.
  - (c) An issue can be reopened only from DONE. Under PR delivery, an accepted issue reaches DONE only once the delivery completes (`store/sqlite/executions.go:157-163`, `store/sqlite/delivery.go:258-276`), and a human cannot move it out of IN_REVIEW (`issues.go:127-129,264-266`). While A-02 breaks `gh`, accepted issues cannot be reopened at all.
  - (d) "Fixed as a defect" has no data: there is no defect field and no link between issues (057:158-185).
- Suggested text, SP line 170, replace from "Today Antra can count…" to the end of the paragraph with: "Today Antra's local database supports a proxy (Fact, code: `executions.accepted_at`; reopen = `issue_activities` DONE→TODO, `store/sqlite/issues.go:24,117-126`): accepted changes whose reviewer approved, minus those reopened within 14 days, counted only once 14 days have passed (newer acceptances are reported as provisional). A reopen is not always a defect, and defects found after merge are invisible unless the user reopens the issue; 'fixed as a defect' needs the defect record (Outcome 3). The query is in `reviews/engineering-review-of-strategy.md` and must be added to validation kit §6.3 before the trial."
- PDR-004: add "Measured as a 14-day-lagged proxy until the defect record exists."

**2. Two roadmap items are core workflow changes, which contradicts "weeks of bounded engineering" (SP line 85) and "Stop: new large refactors" (SP line 61).**
- *Review-only mode* (O5, SP line 192). The workflow assumes an assignee:
  - `start.go:283` refuses an issue without one;
  - the snapshot is captured from the assignee's worktree (`review.go:263-318`);
  - duty is a closed CHECK (057:262).
  
  M2RA §2 says the same hardcoding is why #195 "changes the execution internals". So review-only mode is the class of change that SP defers for #195. Estimate: 2-4 weeks with recovery and tests. For the O6 benchmark, a scripted reviewer run on fixed diffs outside the app gives the same data at a fraction of the cost.
- *Durable escalation, #196* (O3, SP line 190). A `WAITING` state needs a migration that rebuilds two tables (phase and status CHECKs, 057:222-223 and 241), plus changes to the restart recovery rules (`workflow/state.go:215-250`) and the UI. M2RA row #196 says "Yes" to changing internals. Estimate: 1-2 weeks. Most of the user value already exists: the cause is persisted (`models/execution.go:103,115`), so a UI state "Waiting for your decision", derived from `Cause == ESCALATION`, needs no migration (estimate: 1-2 days).
- Suggested text:
  - O3 main work: "…durable escalation shown as 'waiting for your decision' in the UI, from the recorded cause (no state-machine change); a `WAITING` phase (#196) only if the trial shows it is needed".
  - O5: replace "review-only mode for benchmarks" with "scripted review-only benchmark runner outside the app (no workflow change)".
  - PDR-003: "Keep #196 in M2 as the UI-only state; the persisted WAITING phase is conditional."

**3. The cross-vendor default (PDR-007) breaks under HARD budgets unless A-06 is resolved first.**
- Evidence: a cross-vendor pair always includes a Codex agent. Under HARD, `budget.go:79-83` refuses every Codex turn (AR A-06). The alpha's own guidance today suggests HARD (`frontend/src/services/readiness.ts:55-56`). With the PDR-007 default and HARD, every execution would fail at the first Codex turn.
- Suggested text, PDR-007: add "**Depends on.** PDR-012: the alpha must recommend WARN, or ship per-harness enforcement, before the cross-vendor default is turned on; the warning must say that HARD stops Codex turns." Add the same dependency to the O3 row.

### Should fix

**4. PDR-006 offers an option that cannot be built with the user's `gh` sign-in, and understates the format work.**
- Evidence:
  - GitHub's Checks API is write-only for GitHub Apps. A user token from `gh` cannot create a check run, though it can set a commit status.
  - Today `gh pr create` receives the body in argv (`external/remote/github.go:135-136`). A full record should go through `--body-file`, and a PR body is capped at 65,536 characters.
  - A new delivery event kind such as "record attached" needs a migration that rebuilds a table (CHECK at 057:487). Writing the record into the body at creation needs no migration.
  - Delivery covers several repositories, so there is one record per repository PR.
  - Estimate: 1-2 weeks including the privacy review. Not a refactor.
- Suggested text, PDR-006 Options: "PR body section (no schema change) · PR comment (new delivery operation; one migration for its event kind) · commit status with a link (no check run: GitHub's Checks API needs a GitHub App) · local export only."

**5. The acceptance summary already partly exists, and "reviewer claims vs commands actually run" cannot be compared automatically.**
- What exists:
  - An "Execution summary" notice (outcome, review rounds, files, approved review, usage) is generated by `workflow/summary.go:165-187` and rendered collapsed at `frontend/src/work/execution.tsx:52`.
  - Test commands are already classified per turn and duty (`workflow/view.go:242-267`, `workflow/evidence.go:18-36`), so "tests the reviewer ran on the reviewed snapshot" can be derived.
- The limit: the reviewer's verification is free text (`execution.tsx:163`), so the summary can show it next to the observed commands but cannot compare them.
- Estimate: 2-4 days, mostly frontend.
- Suggested text, SP line 48: "show, open above Accept: test commands observed on the reviewed snapshot (with exit status), the reviewer's verification text beside the commands actually observed, and scope and cost. Most data is already in the execution view and summary (`summary.go`, `view.go`); this is mainly a layout change."

**6. The defect/reopen record is cheap only in its smallest form. Say which form is meant.**
- Evidence:
  - `IssueActivityMetadata` already has a `Reason` field (`models/issue.go:81-86`), but reopen writes it empty (`issues.go:126`).
  - A reason or category on reopen is a typed JSON field with no migration: 1-3 days.
  - A new activity kind needs a table-rebuild migration (CHECK at 057:206).
  - Linking a follow-up fix issue to the accepted one needs a new column or table, because issues have no relation (057:158-185).
- Suggested text, O3 main work: "defect record: a reason (defect / scope change / other) captured when an accepted issue is reopened (no schema change); linking follow-up fix issues later".

**7. A Codex cost estimate is feasible; "cost per accepted change in plan terms" is not computable from local data.**
- Codex estimate:
  - The schema already allows an `ESTIMATED` cost (057:411-414, constraint 424). It needs a model price table, a bump of `normalization_version`, and a decision on whether HARD still refuses Codex: the refusal reason is that Codex "does not report cost or enforce a native dollar cap" (`budget.go:82`), and an estimate fixes only the first half.
  - Estimate: 3-5 days plus keeping the price table current.
- Plan terms: Antra records no share of plan limit, only a limit-hit error (`external/agent/agent.go:61-80`; AR line 69). SP's own table already says "plan share by diary".
- ADR-006, cited as a principle, is still "Status: proposed" (`docs/v2/decisions.md:35-37`).
- Suggested text, SP line 51: "Codex cost estimate at API list prices, labelled Estimated; cost per accepted change in tokens and estimated dollars. Share of plan limit is self-reported (Antra cannot read it)."

**8. "Claude $ yes" overstates.** Claude's figure is the CLI's API-price estimate, stored `ESTIMATED` (AR line 72). It is not what a subscription user pays.
- Suggested text, SP line 179, last column: "Tokens yes; Claude $ is the CLI's API-price estimate; Codex $ to be estimated; plan share by diary."

**9. The record has no "who accepted" beyond "the local user".** There is no acceptor identity in the schema (`executions` 057:212-224; `delivery_events.actor` is `HUMAN`, 057:482). The acceptance note exists (`accept.go:58`).
- Suggested text, SP §1 line 19 and PDR-006: replace "who accepted" with "when it was accepted and the acceptance note (the acceptor is the app's single local user; adding a git or `gh` identity to the record is part of PDR-006)".

**10. "Request-overhead reduction" is open-ended, and its baseline predates #207.**
- F-006's 2.2-2.5x requests and 1.45-1.81x cost come from Benchmark V1 at `49ce21f`/`ace7ee3` (F-006 line 4; `benchmarks/native-vs-antra/report.md` lines 1-5), one run per configuration, before #207 changed the runtime. Nobody knows how much of that overhead remains on master.
- Reducing requests means changing turn structure and prompts in `service/execution/workflow`, which can turn into the refactor that SP rules out.
- §7 places V1.1 in days 1-30 (SP line 206), but O4 places it in "Next (3-8 weeks)" (SP line 191). VI line 37 follows O4.
- Suggested text:
  - O4: "Benchmark V1.1 on current master (days 1-30), then a reduction target set from its result".
  - SP line 19: add "(measured before #207, one run per configuration)" after "F-006".

**11. The deferral of #193-#195 is consistent with code and M2RA, but the M2RA citation needs a caveat, and "shadow logging" is new work.**
- Consistent:
  - M2RA §2: a Lead can sit above the issue service; #195 and its new verdicts change internals and need migrations.
  - That still holds on 057: reviewer required (`start.go:283`), verdict CHECK (057:360), duty CHECK (057:262), phase CHECK (057:222). A single change subscriber still exists (`workflow/service.go:132,186`).
- But M2RA was written at PR #168 and migration 042, and every path it cites (`service/issues/…`) is gone after #207.
- "Shadow logging" for #194 and #195 means building a risk classifier that nothing consumes. It needs the defect data that F-007 says is missing. It can be stored in execution metadata JSON with no migration.
- With #193 deferred, #197's main missing contract (cost of Lead turns, M2RA row #197) disappears. What remains is the Codex estimate.
- Suggested text, SP line 90: "the M2 readiness audit (written before #207; its conclusions re-checked against migration 057) says…". SP line 58: "except as shadow logging once the defect record exists". O3/O4 "Existing items": "#197 reduces to the Codex cost estimate while #193 is deferred."

**12. Vietnamese summary vs English: labels and the NSM differ.**
- VI lines 19-20 label the market facts "Sự thật" (Fact); SP §1 line 15 labels them Evidence (Empirical). Use "Bằng chứng".
- VI line 40 drops "or fixed as a defect" and the reopen-only caveat. Suggested: "…không bị mở lại trong 14 ngày; hiện chỉ đo được việc mở lại, chưa có ghi nhận lỗi; con số chỉ chốt sau 14 ngày".
- VI line 59 says DQ-01..DQ-08 fold into PDR-015..019, but DQ-07 is in PDR-003 (pdrs.md:26). Suggested: "…vào PDR-003 và PDR-015 đến PDR-019".
- The other VI facts match: the three High findings, test numbers, segment score, interview counts and decisions list.

**13. The Option A cost line understates the roadmap it recommends.** With issues 2, 4 and 10, the M2+O5 engineering totals roughly 5-8 weeks of one engineer, not "weeks" of small items (Inference). These are the itemised estimates: acceptance summary 2-4 days, cross-vendor default and warning 1-2 days, defect reason 1-3 days, Codex estimate 3-5 days, escalation UI 1-2 days, PR record 1-2 weeks, plus the alpha must-haves (AR founder checklist) and V1.1.
- Suggested text, SP line 85: "Cost: about 5-8 engineer-weeks for O1+O3+O4+O5 at the scope above (estimate), plus a validation budget the founder sets."

**14. SP §1 "on Linux 688 of 708 race tests" omits the skips.** Suggested: "688 pass, 20 fail (the two macOS-only packages), 4 skip".

**15. The strategy omits the one in-app cross-vendor data point.** Benchmark V1: "The Codex reviewer… found a real mistake in Claude's code, both in Antra and without it" (`benchmarks/native-vs-antra/report.md`, Conclusions). This is anecdotal (n=1), but it belongs in SP §9 item 2: "(one anecdote in Benchmark V1; no systematic data)".

### Nits

**N1.** SP lines 67 and 188 say "WARN budget by default" and "WARN default". No budget is set by default (`budget_cents` 0; `readiness.ts:55`). The change is the recommendation text. Suggested: "recommend WARN (A-06)".

**N2.** Escalation "without burning an attempt" is accurate, but the attempt still shows as `FAILED` (`decisions.md:212`). Users will read it as a failure until the issue-2 UI state lands.

**N3.** SP line 32: "refuses to deliver a changed tree" → "refuses to accept or deliver a tree that changed after the approved review". The check runs at acceptance and again at delivery.

**N4.** VI line 12: the docs branch `docs/consolidate-2026-12` is local and not merged (its PR needs PDR-018). Add "chưa merge".

## North Star query (read-only, schema 057)

How it was tested: I ran it with Python's sqlite3 (3.45.1) against the 057 DDL (lines 64-491), with synthetic rows written in the app's real time format. The fixture covered:
- a trusted cross-vendor acceptance;
- an acceptance reopened after 3 days;
- one reopened after 20 days, which counts as trusted;
- one from 2 days ago, which counts as provisional;
- one not accepted, which is excluded.

All five came out as expected. It has not been run on a real Antra database.

Run it on a copy, with Antra closed: `sqlite3 -readonly copy-of-collaboration.sqlite < nsm.sql`. The file is `~/Library/Application Support/agentic-engineering/v2/collaboration.sqlite` (`cmd/collaboration.go:63`, `config/config.go:140`).

```sql
-- Trusted accepted changes per ISO week (proxy). Times are Go time.String() text in UTC:
-- julianday() cannot parse them, so substr(x,1,19) gives 'YYYY-MM-DD HH:MM:SS'.
WITH accepted AS (
  SELECT e.id AS execution_id, e.issue_id,
         substr(e.accepted_at, 1, 19) AS accepted_at,
         a.harness AS developer_harness, r.harness AS reviewer_harness
  FROM executions e
  JOIN execution_participants a ON a.execution_id = e.id AND a.duty = 'ASSIGNEE'
  JOIN execution_participants r ON r.execution_id = e.id AND r.duty = 'REVIEWER'
  WHERE e.phase = 'ACCEPTED' AND e.accepted_at IS NOT NULL
    AND a.agent_id <> r.agent_id                     -- independent agent (always true, start.go:283)
    AND EXISTS (SELECT 1 FROM messages m             -- the reviewer approved (accept.go:109,141)
                WHERE m.execution_id = e.id AND m.type = 'REVIEW' AND m.verdict = 'APPROVED')
),
scored AS (
  SELECT ac.*,
         strftime('%Y-W%W', ac.accepted_at) AS week,
         (julianday('now') - julianday(ac.accepted_at)) >= 14 AS matured,
         EXISTS (SELECT 1 FROM issue_activities ia    -- reopened: DONE -> TODO within 14 days
                 WHERE ia.issue_id = ac.issue_id AND ia.kind = 'STATUS_CHANGED'
                   AND json_extract(ia.metadata, '$.from') = 'DONE'
                   AND json_extract(ia.metadata, '$.to') = 'TODO'
                   AND substr(ia.created_at, 1, 19) >= ac.accepted_at
                   AND julianday(substr(ia.created_at, 1, 19)) <= julianday(ac.accepted_at) + 14) AS reopened
  FROM accepted ac
)
SELECT week,
       count(*)                                                    AS accepted,
       sum(reopened)                                               AS reopened_14d,
       sum(matured AND NOT reopened)                               AS trusted_final,
       sum(NOT matured AND NOT reopened)                           AS trusted_provisional,
       sum(developer_harness <> reviewer_harness)                  AS cross_vendor,
       sum(developer_harness <> reviewer_harness AND matured AND NOT reopened) AS trusted_final_cross_vendor
FROM scored GROUP BY week ORDER BY week;
```

What the query measures and what it does not:
- **Per active user.** One database is one user. "Active" in a week means the user started at least one execution that week. That count is `SELECT strftime('%Y-W%W', substr(created_at,1,19)), count(*) FROM executions GROUP BY 1`. The researcher sums across participants.
- **Excluded.** Manual completions ("Done override") never reach phase `ACCEPTED` (`issues.go:158-176`), so the query leaves them out.
- **Reopen attribution.** A reopen is attributed to every acceptance of that issue in the 14 days before it. When one issue had two acceptances in 14 days, both count as reopened (conservative).
- **Missing data:**
  - a defect flag (issue 6);
  - defects that escape after merge;
  - reopens of accepted issues whose PR delivery never completed (issue 1c);
  - the cost per trusted change for Codex (issue 7).
- **Before the trial.** Add this query to validation kit §6.3.
