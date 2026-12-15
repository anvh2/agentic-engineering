# Product Decision Records — Proposed (cycle 2)

Status of every record: **Proposed.** None is in effect until the founder marks it Accepted, Changed or Rejected. Each record names the evidence it rests on (files in `aerl/cycle-2/` and `aerl/findings/`). Engineering changes that follow from an accepted record go to the Engineering Lead (Alex) as proposals. Open decisions from cycle 1 (DQ-01 to DQ-08, the F-002 benchmark fix) are folded in here so there is one list.

Fields used where they apply: Context · Decision proposed · Options · Consequences · Evidence · Reversibility. Records were revised after the two strategy cross-reviews (`reviews/strategy-response.md`).

---

## Strategy

### PDR-001 — Antra's direction is an acceptance and evidence layer (Option A, a bounded 90-day bet), with published measurement as its proof (Option C)
- **Context.** Native multi-harness running and cross-model review became commodity in 2026; verification is the documented bottleneck; the narrow open gap is snapshot-bound human acceptance with a per-change cross-vendor record.
- **Decision proposed.** Adopt Option A for 90 days with Option C as its proof engine; defer Option B (agent organisation); keep Option D (team governance on GitHub) conditional; test Option E's surface (PDR-020). Re-decide at day 90 or earlier on the pre-registered triggers and the vendor tripwire (strategy §3, §8).
- **Options.** A, B, C, D, E as in `strategy/strategy-proposal.md` §3.
- **Consequences.** Docs and pitches stop calling native-first and cross-model review differentiators; M2 reshaped (PDR-003); Lead and Director Desk wait.
- **Evidence.** market §1, §6; users T3-T5, U-S08; audit capabilities; F-006, F-007.
- **Reversibility.** High: nothing is deleted; deferred items keep their issues.

### PDR-002 — First users are multi-agent power developers on macOS (SEG-A), with staff+ and tech leads at the core
- **Decision proposed.** Recruit design partners from SEG-A (who pay for both Claude and Codex plans); test contractors (SEG-G), run Vietnamese delivery-lead (SEG-E) and tech-lead/EM (SEG-C) interviews for discovery only; do not build for teams or enterprise yet.
- **Options.** SEG-A first (recommended) · SEG-C tech leads first (strongest pain, needs multi-user) · SEG-G contractors first (accountability pull, unproven).
- **Evidence.** `users/user-segments.md` §3-4 (scores 4.25 / 3.75 / 3.60).
- **Reversibility.** High.

### PDR-003 — M2 objective is "prove trusted acceptance"
- **Decision proposed.** M2 = outcomes O3 (better-informed acceptance) and O4 (acceptable plan cost), entered only after O1 (safe first run). Keep #196 as a UI-only "waiting for your decision" state derived from the recorded escalation cause (a persisted WAITING phase only if the trial shows it is needed) and #197 as the Codex cost estimate. Cross-vendor default depends on PDR-012. Move #193 (Lead and delegation), #194 (risk classification), #195 (selective review) and Director Desk to conditional; allow shadow logging only once the defect record exists. Supersedes cycle-1 DQ-07 (M2 order).
- **Options.** As proposed · M2 as currently planned (#193-#197) · M2 = alpha hardening only.
- **Evidence.** strategy §6; U-S08, U-S26, U-S44; F-004, F-006, F-007.
- **Reversibility.** High.

### PDR-004 — North Star Metric: trusted accepted changes per active user per week
- **Decision proposed.** Adopt the metric and the supporting set in strategy §6. Measured as a 14-day-lagged proxy until the defect record exists (query in `users/validation-kit.md` §6.3: accepted after an approved review by a different agent, not reopened DONE→TODO within 14 days). Add the minimum instrumentation (reopen reason, Codex cost estimate) to M2.
- **Options.** As proposed · accepted changes per week (simpler, ignores quality) · time saved per change (hard to measure honestly, U-S01).
- **Reversibility.** High.

### PDR-005 — Run the validation plan before building further features
- **Decision proposed.** Approve the 30/60/90 plan (strategy §7) and the kill criteria pre-registered in `users/validation-kit.md` §5; the founder runs interviews, the survey and the shadow trial with that kit. Benchmark V1.1 (PDR-015) runs in days 1-30.
- **Founder inputs needed.** Time for about 34 interviews (12-15 SEG-A, 8 SEG-G, 5 SEG-E, 6 SEG-C); recruiting channels; an incentive budget the kit estimates at about $1.6-2.2k plus a $500 survey draw; a spending cap for up to 48 paid trial executions and for V1.1; approval of every public post or outreach message.
- **Reversibility.** High.

## Product

### PDR-006 — The evidence record leaves the laptop (exportable, attached to the draft PR)
- **Decision proposed.** Add a portable per-change record (handoff, reviewer verdict and findings, commands observed, usage and cost, when it was accepted and the acceptance note, snapshot IDs) on the draft PR, with the user able to review it before it is attached. Antra stores no acceptor identity beyond the local user. Format to be agreed with Alex.
- **Options.** PR body section (no schema change) · PR comment (new delivery operation; one migration for its event kind) · commit status with a link (no check run: GitHub's Checks API needs a GitHub App) · local export only.
- **Consequences.** Data leaves the machine only on the user's delivery action; a privacy review of what is included is needed.
- **Evidence.** market §6, I3; users §4.2; A01 (today the PR body carries only the snapshot SHA).
- **Reversibility.** Medium (a published format is hard to change later).

### PDR-007 — Cross-vendor reviewer by default
- **Decision proposed.** Suggest a reviewer from a different vendor than the developer by default and show a warning when both share a vendor; do not hard-block same-vendor review. Depends on PDR-012: while the budget guidance recommends HARD, every Codex turn is refused.
- **Options.** Suggest + warn (recommended) · enforce different vendor · leave as today (different agent only).
- **Evidence.** A01 / audit limitation (start.go only requires a different agent); U-S27, U-S33.
- **Reversibility.** High.

### PDR-008 — Terms and the Director chat
- **Decision proposed.** The founder asks Anthropic in writing (Q7) whether (a) a desktop app launching each user's own `claude -p` on their subscription sign-in at multi-session volume is permitted and whether Antra must accept the Commercial Terms, and (b) the Director chat's Agent SDK adapter may use subscription sign-in. Until answered: no new chat features; scope an API-key mode; keep the adapter licence item (#132) open.
- **Options.** Ask and wait (recommended) · switch chat to API keys now · remove Director chat from the alpha.
- **Evidence.** market item 7, F5, Q7 [S53]; audit limitations (#132).
- **Reversibility.** High.

### PDR-009 — Simplify Insights into per-issue evidence first
- **Decision proposed.** Make the per-issue evidence (acceptance summary, cost per change) the primary view; keep Sessions, Usage and Tracer as secondary pages without new features in M2.
- **Reversibility.** High.

## Alpha release (from the audit)

### PDR-010 — Existing data at first launch (A-01)
- **Options.** (a) new data directory for the alpha (recommended) · (b) blocking notice then reset · (c) silent reset (not acceptable) · (d) carry setup through migration 057 · (e) (a) plus one-time setup export and import.
- **Evidence.** audit A-01, decision 1.
- **Reversibility.** (a), (b), (e) high; (d) medium.

### PDR-011 — Alpha audience and signing (A-03)
- **Options.** Internal only with ad-hoc signature and written Gatekeeper steps now (recommended) · enrol Apple Developer ID and notarize before any external tester.
- **Founder input.** Developer ID enrolment is a paid account; needs the founder's decision.

### PDR-012 — Budget default (A-06)
- **Options.** Recommend WARN, with a note that HARD stops every Codex turn, for the alpha (recommended), then per-harness enforcement · recommend HARD for Claude-only teams.

### PDR-013 — Release gate (A-03, A-08)
- **Decision proposed.** A tag requires green CI on its SHA and one recorded native acceptance run (paid, approved each time).
- **Related.** Run CI on push to master again (F-010).

### PDR-014 — Agent isolation (A-10, F-011)
- **Options.** Disclose which user MCP servers, hooks and SSH agent reach agents (alpha, recommended) · opt-in isolated profile next.

## Carried over from cycle 1

### PDR-015 — Benchmark V1.1 plan fix before approving its budget (F-002, DQ-04)
- **Decision proposed.** Move token limits to the benchmark watcher, use a dollar HARD budget on Claude runs only, lead reports with cost and non-cache-read tokens; then approve the V1.1 budget. Without this, both Codex core runs fail at once.

### PDR-016 — Knowledge delivery fixes (F-005, F-015, DQ-08, DQ-06)
- **Decision proposed.** Apply the Engineering Knowledge tag-and-checksum patch (drafted, not pushed) together with the Antra index fix; optionally approve a small paid native A/B to check that agents read the guides once listed.

### PDR-017 — Knowledge integrity (F-001, F-009, A-07, DQ-03)
- **Decision proposed.** Verify checksums at import and sync, pin a commit or tag, restore and protect Engineering Knowledge main; file the Antra-side item for Alex.

### PDR-018 — Where research artifacts live and GitHub access (DQ-01, DQ-02)
- **Options.** Keep reports in the lab workspace · commit under `docs/research/` in Antra (the research PR in `cycle-2/research-pr/` proposes this) · a separate research repo. GitHub push access was connected on 16 Dec and the lab opened draft PRs #214 (docs) and #215 (this research); each merge stays on the founder's yes. Remaining choice: keep, change or reject `docs/research/` as the home.

### PDR-019 — Director Desk comments (DQ-05)
- **Decision proposed.** Post the six drafted comments on the Director Desk page, or close the item since Director Desk is deferred under PDR-003. Recommendation: close, and keep the evaluation (F-004) as a record.

## Added after cross-review

### PDR-020 — Surface and open-source criteria (Option E)
- **Context.** No evidence yet that developers want a desktop app for this job (H5, users gap 5); plugin and hook patterns exist (Codex plugin S50; DIY hooks U-S33); the desktop app limits reach to macOS (~33%, U-S43).
- **Decision proposed.** Keep the desktop app through the trial; record the surface question in every interview and trial check-in; if the desktop form is the top stop reason for at least 50% of trial participants, scope a headless CLI or agent-plugin surface with the record on the PR. Set written criteria for open-sourcing the runtime by day 90 (licence review #132 first).
- **Options.** Desktop only · desktop plus headless/plugin · headless/plugin only.
- **Reversibility.** High for the test; open-sourcing is hard to reverse.
