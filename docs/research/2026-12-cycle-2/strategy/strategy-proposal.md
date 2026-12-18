# Antra product strategy proposal (cycle 2, Phase 4)

Status: **proposal for the founder to decide.** Nothing here changes Antra's direction, roadmap or code until the founder approves the Product Decision Records in `pdrs.md`. Written 15-16 Dec 2026 from Antra master `51554ae5` and the cycle-2 reports, then revised after two independent cross-reviews (`reviews/engineering-review-of-strategy.md`, `reviews/product-review-of-strategy.md`; resolution in `reviews/strategy-response.md`). It does not replace the Engineering Lead's (Alex's) plans; engineering items here would go to him as proposals.

Inputs (all in `aerl/cycle-2/`): engineering audit `audit/audit-report.md` (A-NN), market landscape `market/market-landscape.md` (S-NN, A01 = Antra code), evidence review and segments `users/evidence-review.md`, `users/user-segments.md` (U-SNN, C-NN), validation kit `users/validation-kit.md` (H1-H6). Earlier lab findings F-001..F-017 in `aerl/findings/`. Code citations are paths under `app/` at `51554ae5`.

Labels: **Fact** (verified in code at `51554ae5`, an official source, or a test run here), **Evidence** (third-party data, with its source label: Empirical, Survey, Vendor-funded, Community), **Inference** (the lab's reasoning), **Hypothesis** (to be tested), **Recommendation** (what the lab proposes).

---

## 1. The situation in one page

**Where Antra is (Fact, audit).** A single-user macOS desktop app that runs Claude Code and Codex in their own harnesses on a Director-written issue: a Developer agent works, a different Reviewer agent gives a verdict, only the human accepts, and delivery ends at a draft GitHub PR. The core is well engineered: module layering is enforced by a test, migrations are transactional with a verified backup, delivery is idempotent, crash recovery is tested, and Antra refuses to accept or deliver a tree that changed after the approved review (`service/execution/workflow/accept.go:109,141-144`; `service/delivery/engine.go:291-296,404-406`). On Linux the race suite gave 688 pass, 20 fail (all in the two macOS-only packages), 4 skip; all 253 integration tests pass; lint is clean; hand-written coverage is 75.4%.

The alpha is **not shippable yet**: first launch empties any older database (A-01), delivery probably cannot find `gh` when the app is opened from Finder (A-02, needs a 5-minute Mac check), the DMG is unsigned with an invalid bundle id (A-03), the Get started checklist ticks before Execute can work (A-20), failures are invisible (A-05), and the app's budget guidance suggests HARD, which stops every Codex turn (A-06). No user other than the founder has used it. Native evidence is one run per task, and none since #207 merged.

**What the market did in 2026 (Evidence, market report).** Parallel agents in worktrees from a desktop app are now standard: each large vendor ships one for its own agent (Claude Code agent view, the Codex app, the GitHub Copilot app, the Grok Build Agents Window) [S14, S17, S18, S30], and running Claude Code and Codex together, as they are, is free in open-source apps such as Paradev and Emdash, in Vibe Kanban (now community-maintained) and in Conductor (now Meta's) [S37, S38, S40, S42, S43] (products: Empirical; "commodity": Inference, I01). Standalone orchestrators did not survive as businesses: Terragon shut down (Jan 2026), Vibe Kanban shut down citing "most users on free plans" (Apr 2026), Meta bought Conductor and closed its cloud (Nov 2026) [S36, S38, S39] (Empirical / press). Cross-model review is now a feature: OpenAI's own Codex plugin for Claude Code adds `/codex:review` and an optional gate that blocks Claude until Codex's findings are fixed [S50]; GitHub Agent HQ assigns Copilot, Claude and Codex to one issue [S22]; Copilot review's balanced level uses three models plus a combiner [S21] (Empirical). Governance is arriving on GitHub: Anthropic's Claude Approvals (public beta) sets human approval seats per path and whether Claude may approve [S04]; GitHub's agent control plane logs agent sessions [S23] (Empirical). The closest products in shape are Augment Intent (bring-your-own Claude Code or Codex with Verify and Critique agents) [S51] and Entire (agent session provenance in the repository) [S52].

**What users need (Evidence, users report).** Verification, not generation, is the bottleneck. High-AI teams merged 98% more PRs while review time rose 91% (U-S12, telemetry, Vendor-funded). 53% of developers now spend more time reviewing than creating and 76% say they cannot verify as fast as AI generates (U-S18, Survey, Vendor-funded). 46% distrust AI accuracy (U-S06, Survey). 47% say their organisation relies on the same agent that wrote the code to review it (U-S21, Survey, Vendor-funded), while LLM judges are shown to favour their own output (U-S27, Empirical, on summarisation tasks). Self-reported speed is unreliable: in METR's 2025 trial experienced developers were 19% slower with AI while believing they were 20% faster (U-S01, Empirical, n=16). Most agent users in a 1,100-person pulse survey run a single agent (69%) and 68% prefer predictable single-agent setups (U-S08, Survey; method not described); a writer plus a reviewer may not count as "multi-agent" to them (H6, untested). Plan usage limits are the cost that bites: about 30% have hit limits (U-S10, Survey) and some Max users exhaust weekly limits in one to two days (U-S31, Community).

**What this means (Inference).** Antra's two founding bets, native-harness-first and cross-model review, are now table stakes, not differentiators. What remains open is narrow: **a human acceptance decision bound to an independently reviewed snapshot, with one durable record per change across vendors (handoff, reviewer verdict, commands observed, cost, when and with what note it was accepted), made before the PR exists.** The market report found no product that does all of this; "none found" is not proof that none exists [market §6]. Antra already captures most of that record locally; it cannot yet export it, records no Codex cost, stores no acceptor identity beyond "the local user", and does not enforce a different vendor for review (Fact: `service/execution/workflow/start.go:283`, `service/delivery/engine.go:396`; audit product limitations).

The current M2 plan (Lead agent, delegation, Director Desk, risk routing) moves Antra toward agent organisations: crowded, with users saying they prefer simplicity, and on top of a measured overhead. Through Antra, Claude used 1.1-2.9x the developer-turn tokens (Benchmark V1, `ace7ee3`) and 1.45-1.81x the reported cost (F-006, `49ce21f`) of native Claude, one run per task, Claude/Claude only, measured before #207; plan-limit share and cross-vendor runs were not measured (Evidence, lab).

---

## 2. Answers to the founder's ten questions

**1. What problem should Antra exist to solve?** (Recommendation, from Evidence + Inference)
"I can't trust or keep up with checking what my coding agents produce." More precisely: when a developer hands work to an agent, they need an independent check and a clear, evidenced decision point before the change reaches their team or client, without reading every line and without burning their plan limits on rework. This is the verification bottleneck in U-S12, U-S18 and U-S21 and community reports (U-S32, U-S36). It is not "run more agents in parallel" (commodity) and not "build an AI engineering organisation" (no user pull found, U-S08).

**2. Who are the best early adopters?** (Recommendation; scoring in `users/user-segments.md`)
SEG-A: experienced developers who already run Claude Code and Codex side by side on macOS, with staff+ engineers and tech leads using Antra on their own delegated work as the core (score 4.25 of 5). They run several agents already (U-S09, U-S32), some wire a second model to review the first by hand (U-S33, n=1; U-S34 shows a vendor plugin for it) (Community → Inference for the segment), they decide alone, and they match Antra's form today. Counter-evidence: they are a minority (17% run multiple specialised agents and 16% coordinated agents; the shares sum to 102% and the method is not published, U-S08); free DIY and plugin substitutes exist (U-S34); macOS is about a third of developers (U-S43); and Antra's measured overhead (§1) may cost them plan limits, which is unmeasured on plan limits. Second, to test before building for them: independent contractors delivering client work (3.60, the most inference-heavy score), Vietnamese delivery leads for discovery interviews only (H4), and tech leads and EMs (SEG-C, 3.75) interviewed because they are the trigger for team features.

**3. Why would they need Antra instead of Claude Code, Codex, Cursor or existing tools?** (Hypothesis, to be validated as H2)
Not for running agents: the vendors do that well and free. A plausible reason is the three things DIY setups and vendor features do not combine today: (a) a different reviewer agent and (proposed, PDR-007) a different vendor by default, with round limits and escalation; (b) a human decision bound to the exact reviewed snapshot (Fact: Antra refuses to accept or deliver a changed tree); (c) a per-change evidence record across vendors, including cost, that the user can keep or hand over (not exportable yet). The Codex plugin gate gives (a) without (b) or (c) [S50]; Claude Approvals gives a policy gate on GitHub, Claude-only, Team/Enterprise [S04]; Augment Intent gives verifier roles locally [S51]. If interviews and the shadow trial show users don't value (b) and (c), Antra has no reason to exist as a product (kill criteria in §7).

**4. Standalone application, engineering control plane, verification layer, or something else?** (Recommendation)
A **verification and acceptance layer**: an acceptance engine plus a portable record. For now it ships as the existing desktop app, and its output should land where teams already work (the PR) rather than asking anyone to move their workflow into Antra. Not a control plane: GitHub, Anthropic, OpenHands and Factory are building those with distribution Antra cannot match [S22, S23, S26, S34]. The surface (desktop app vs plugin/headless + GitHub) is a separate open decision, tested in the trial (Option E, PDR-020).

**5. Which current capabilities create real differentiation?** (Inference, from audit + market)
- Snapshot-bound acceptance and delivery integrity (approved review plus unchanged tree, full blob IDs, idempotent delivery): already built and tested (Fact); rare in the market (Inference, "none found").
- Independent reviewer with round limits, escalation without using up an attempt (ADR-016), and Director-only acceptance: partly offered elsewhere (Codex gate loop; Intent Verify/Critique); the combination with a human gate before the PR is uncommon (Inference).
- Local per-change evidence (turns, usage, observed commands, Claude's own API-price cost estimate, traces): unusual across vendors, but not exportable and missing Codex cost (Fact).
- Native harnesses, parallel worktrees, scoped knowledge, Director chat: table stakes or weaker than vendor offerings (Evidence).

**6. Keep, improve, simplify, defer or remove** (Recommendation; each item is a proposal for the founder and Alex; estimates are the engineering reviewer's, Inference)

| Decision | Capability | Reason |
|---|---|---|
| Keep | Issue → Developer → independent Reviewer → human acceptance loop; native harness launch; snapshot integrity; idempotent delivery to draft PR; crash recovery; escalation (ADR-016) | The core of the remaining claim; solid engineering |
| Improve | Acceptance summary (A-17, F-013): shown open above Accept: test commands observed on the reviewed snapshot (with exit status), the reviewer's verification text beside the commands actually observed, scope and cost. Most data already exists (`workflow/summary.go`, `workflow/view.go`); mainly layout, 2-4 days | The product's moment of truth; today the decisive evidence is collapsed. The reviewer's text is free text, so it can be shown beside the commands, not compared automatically |
| Improve | First run (A-20, A-01, A-02, A-05): one path from install to first accepted change, with knowledge pack and `gh` checked, logs visible | No one gets value if the first Execute fails |
| Improve | Evidence record export (new, PDR-006): a portable per-change record in the draft PR body or a PR comment, 1-2 weeks incl. privacy review | Turns local evidence into something a reviewer, lead or client sees |
| Improve | Codex cost estimate at API list prices, labelled Estimated; cost per accepted change in tokens and estimated dollars, 3-5 days. Plan share stays self-reported (Antra cannot read it) | Plan limits are the binding cost (U-S10, U-S31) |
| Improve | Reviewer default: suggest a different vendor, warn when both share one, 1-2 days; only after the budget guidance is fixed (PDR-012), because HARD stops every Codex turn | Makes the claim real without removing user choice |
| Improve | Defect record, smallest form: a reason (defect / scope change / other) captured when an accepted issue is reopened, no schema change, 1-3 days | Needed to judge "trusted" acceptance |
| Improve | Request overhead per accepted issue: measure on current master in Benchmark V1.1 (with F-002 fixes), then set a reduction target | The baseline predates #207; Antra must not cost users their week |
| Improve | Knowledge discovery (F-005, F-015) and integrity at import (A-07, F-009) | Go developers get none of the needed guides; a bad pack breaks launches |
| Simplify | Insights (Sessions, Usage, Tracer): per-issue evidence first; global views secondary, no new features in M2 | Users judge one change at a time |
| Simplify | Director chat (ACP side channel): no new features until Anthropic answers on Agent SDK use with subscription sign-in (Q7) | Licence pending (#132); terms steer SDK products to API keys [S53]; not core |
| Defer | Lead agent and delegation (#193), Director Desk, live multi-agent coordination | No user pull (U-S08), crowded market, multiplies overhead; revisit on the triggers in §3 |
| Defer | Risk classification (#194) and selective review (#195), except shadow logging once the defect record exists | Need defect data that doesn't exist yet (F-007); #195 changes execution internals |
| Defer | Multi-user / team features | Needed for SEG-C, after single-user value is proven |
| Stop | Describing native-harness-first or cross-model review as differentiators | Commodity in 2026 (market §6); keep them as "done correctly" |
| Stop | New large refactors, including workflow state-machine changes, before the alpha must-haves and validation | Audit; founder's own rule |

**7. Do native-first and cross-model independent review create real competitive advantage?** (Inference)
Not by themselves. Native-first appears to match the pattern Anthropic's terms describe for issue turns, where each user runs their own unmodified `claude -p` (Inference; the Commercial Terms condition and Q7 are open [S53]), and it hedges against model withdrawal, a real risk (OpenAI's models leaving Cursor, S11). Cross-model review is available from OpenAI itself. Advantage can only come from **proof**: published, repeatable evidence that an independent cross-vendor reviewer plus a snapshot-bound human decision catches defects that same-vendor review and policy gates miss, at a known cost per accepted change. The only in-app data point so far is one anecdote: in Benchmark V1 the Codex reviewer found a real mistake in Claude's code, both in Antra and without it (`benchmarks/native-vs-antra/report.md`). Antra is well placed to produce systematic evidence because it records the loop; that asset still has to be built.

**8. What must happen so a user gets value in the first session?** (Recommendation)
A new user should reach a first accepted change on their own repository within 30 minutes, with the reviewer's findings shown clearly. Concretely: no data surprise (A-01), harnesses and `gh` detected from a Finder launch (A-02), a working default knowledge pack (A-07), a checklist that only ticks when Execute can work (A-20), a sample issue template, budget guidance that recommends WARN and says HARD stops Codex (A-06), visible logs (A-05), and the acceptance summary (A-17). The "aha" to aim for: "the reviewer caught something I would have merged, and I can see exactly what was checked." (Hypothesis.)

**9. How to validate product-market fit cheaply?** (Recommendation; full kit in `users/validation-kit.md`)
Three steps the founder can run with no product change beyond the alpha must-haves: (1) problem interviews: 12-15 SEG-A, 8 contractors, 5 Vietnamese delivery leads, 6 tech leads / EMs (H1, H4, H5, H6); (2) a 14-question survey with Van Westendorp pricing, target 150 qualified responses with at least 60 SEG-A (H3); (3) an 8-person, two-week shadow trial on participants' own issues on the current build, each issue run with a cross-vendor and a same-vendor reviewer where budget allows (up to 48 paid executions), measuring findings rated real on a blind form, checking time, and unprompted reuse (H2, H5). Thresholds are pre-registered in the kit (§7 below quotes them). In parallel, a small pre-registered benchmark of review catch rate (market Q1), run by a script outside the app, gives a first public proof point. Paid inference needs the founder's approval and a cap.

**10. What should M2 focus on?** (Recommendation)
**M2 objective: prove trusted acceptance.** "A developer using Antra accepts agent changes faster and with fewer escaped defects than without it, at a cost they accept, and can show the evidence." Not "add a Lead and delegation." Details in §6.

---

## 3. Strategic options

All options assume the alpha must-haves are fixed first (audit, Release readiness); that work is needed in every option.

### Option A: Acceptance and evidence layer (recommended, as a bounded 90-day bet)
Antra becomes the place where an agent's change gets an independent, preferably cross-vendor review and a snapshot-bound human decision, and it produces a portable evidence record that lands on the PR. Single-user first, SEG-A first; PR attachment next; team features only after validation.
- For: matches the documented bottleneck (verification); uses what is already built and tested (acceptance, snapshot integrity, recorded evidence); bounded scope; produces evidence that compounds; avoids head-on competition with vendor agent apps.
- Against: the gap is narrow and vendors could close it (Claude Approvals could accept other reviewers; Agent HQ could add a recorded gate; Agent HQ already lets you "assign agents to existing pull requests" [S22]) (Inference); willingness to pay for a layer on top of subscriptions is unknown (users gap 1), so A has the weakest revenue path of the four; a desktop app limits reach to macOS developers (~33%, U-S43); depends on vendors tolerating CLI wrappers on subscription sign-in (Q3, Q7).
- Cost: about 5-8 engineer-weeks for O1 + O3 + O4 + O5 at the scope in §6 (engineering estimate), plus a validation budget the founder sets. Risk: medium. Cheap to be wrong about; not defensible as a business if the gap closes.

### Option B: Agent organisation / control plane (the current M2 direction)
Lead agent and delegation (#193), risk classification (#194), selective review (#195), durable escalation (#196), total cost (#197), Director Desk: an AI engineering organisation run from the desktop.
- For: agent use is rising fast (59% at work, 37% daily, U-S08); a Lead that writes well-specified issues (specified work is cheaper to review, U-S32) feeding a checked loop could be the scaling story; #196 and #197 are useful in any option; the M2 readiness audit (written before #207, conclusions re-checked against migration 057) says a Lead can sit above the execution without changing it.
- Against: no user pull found (U-S08); multi-agent failures are well documented (MAST, U-S26) and vendor reports put multi-agent systems at about 15x chat tokens (U-S44); Antra's measured overhead (§1) would likely grow (Inference); crowded with GitHub Agent HQ, Mastra Factory, Factory, Augment Intent and Devin, several with large funding (Factory, S34; Cognition, S29); standalone orchestrators failed as businesses (S36, S38, S39); Director Desk's own simulator showed no time saved at its defaults (F-004).
- Cost: months. Risk: high. B is A's possible later market, not its opposite.

### Option C: Open measurement instrument first ("evidence lab")
Treat Antra primarily as a research harness: run and publish pre-registered benchmarks of cross-vendor review, cost per accepted change and knowledge delivery; build product only where evidence points; consider open-sourcing the runtime.
- For: cheapest; builds credibility; directly answers the biggest unknown (Q1); fits the lab charter; reproducible benchmarks are more credible with open code.
- Against: not a product, no revenue path by itself; paid inference; open-sourcing is hard to reverse, needs licence review (#132), and OSS orchestration alone has not been a business (S38).
- Cost: low engineering, some paid inference. Risk: low, but slow.

### Option D: Team governance on GitHub
The acceptance and evidence idea as a GitHub-side service for teams: cross-vendor review policy, acceptance records, audit export for leads, agencies and regulated teams (SEG-C, D, E, F).
- For: the money and strongest pain are in teams (SEG-C pain 5 of 5); teams already pay for AI review (CodeRabbit reports $100M ARR, S45, vendor claim); governance lags adoption (30% fully governed, U-S19, Vendor-funded); large Vietnamese outsourcers face accountability pressure (U-S39, U-S40, Community).
- Against: head-on with Claude Approvals, GitHub's control plane and AI review vendors; needs multi-user, cloud, security reviews and procurement; no evidence that teams want cross-vendor evidence over vendor-native gates. A full cloud rebuild discards much of the runtime; a first step (a record on the PR, O5) does not.
- Cost: months for the full version. Risk: high. D is the more likely *business* (Inference), which is why SEG-C interviews are scheduled.

### Option E: Surface-agnostic acceptance engine (headless CLI + agent plugin + PR record), desktop optional
- For: users live in the terminal and IDE, and there is no evidence they want a desktop app for this job (H5, users gap 5); the plugin pattern already exists (Codex plugin, S50; DIY hooks, U-S33); plugin marketplaces offer distribution; it removes the macOS cap (U-S43).
- Against: a hook inside one vendor's harness can be changed or closed by that vendor; snapshot binding and a durable record are harder (feasible with tree hashes and a record file); it sets aside the desktop UI investment.
- Cost: weeks to months. Risk: medium. Not a pivot now; a tested decision (PDR-020).

### Comparison

| | A Acceptance layer | B Agent org | C Evidence lab | D Team governance | E Headless/plugin |
|---|---|---|---|---|---|
| Fits documented pain | Strong (verification) | Weak (users prefer simplicity) | Indirect | Strong (teams) | Strong |
| Uses what is built | High | Medium | High | Low to medium | Medium (engine yes, UI no) |
| Competitive pressure | Medium, gap narrow | Very high | Low | Very high | High (vendor plugins) |
| Engineering cost | 5-8 engineer-weeks | Months | Low | Months | Weeks to months |
| Time to first user value | Short | Long | n/a | Long | Medium |
| Revenue path | Weakest (WTP unknown) | Unproven | None directly | Clearer buyers, harder sale | Unproven |
| Reversibility | High | Medium | High (except open source) | Low | Medium |

### Recommendation
**A as a bounded 90-day bet, with C as its proof engine; B and D conditional; E tested.** Build the acceptance layer for SEG-A and publish one pre-registered measurement of review catch rate and cost. Pre-registered triggers to change course:
- **To D:** H4 passes in SEG-E/G, or at least 3 of 6 SEG-C interviewees describe a team review-evidence need they would pay for. Then move O5 (record on the PR) to days 31-60 and recruit 3 team design partners.
- **To B:** design partners run at least 3 accepted issues a day in Antra, or at least 2 ask for delegation unprompted.
- **To E:** the desktop form is the top stop reason for at least 50% of trial participants (H5).
- **Tripwire on vendors:** see §8.
This is the lab's judgement from the evidence; the founder decides (PDR-001).

---

## 4. Positioning, ICP, personas, JTBD, value proposition

**Positioning statement (proposal).** For developers who already run Claude Code and Codex and can't keep up with checking their output, Antra is the acceptance desk for agent work: every change gets an independent review by a different agent, a decision bound to exactly what was reviewed, and a record of what was checked and what it cost. Unlike running agents in parallel or asking the same agent to review itself, Antra makes "accepted" mean something you can show.

**Ideal Customer Profile (first 6 months, Hypothesis to validate).**
- Senior, staff or lead developer (seniority threshold to be set from interviews); writes and reviews code daily.
- Pays for both a Claude plan and a Codex/ChatGPT plan (how many developers do is unknown, users gap 3; measure in the survey). Claude-only users are a later segment with same-vendor review.
- Uses macOS.
- Already delegates multi-file changes to agents several times a week and has been burned by an agent change that looked right.
- Works on code that others depend on (team repo, client deliverable, open source with users).
- Can install a desktop app where they work (no blocking employer policy).
- Disqualifiers: uses agents only for autocomplete; employer forbids third-party tools on company code; Windows/Linux only.

**Hypothetical personas** (Hypothesis: fictional composites with invented names, built from secondary evidence; no interviews yet; replace after the first 15 interviews).
1. *Minh, staff engineer at a product startup (SEG-A).* Runs Claude Code for features and sometimes asks Codex to review diffs. Pain: reviews pile up; doesn't trust self-review. Wants: "only show me diffs worth my attention, and show what was tested." Success (illustrative target, not evidence): half the time from handoff to decision; no reverted agent change in a month.
2. *Lan, independent contractor for overseas clients (SEG-G).* Delivers features with agents. Pain (to test, H4): may be asked by clients how AI work was checked. Wants: a clean record per change she can attach to a PR. Success (illustrative): a client accepts the record; fewer review rounds with the client.
3. *Tuấn, tech lead of a 6-person team (SEG-C, later).* Teammates submit agent PRs; he is the review bottleneck. Uses Antra first on his own delegated work. Wants: a standard of evidence he can ask teammates for. Success (illustrative): brings Antra to the team (a trigger for Option D).

**Jobs to be Done (Hypothesis).**
- Core: *When I hand a non-trivial change to an agent, I want an independent check and a clear decision point before it reaches my team or client, so that I only spend attention where it matters and can stand behind what I accept.*
- Related: *When I accept agent work, I want evidence of what was actually run and what it cost, so that I can defend the decision and manage my plan limits.* *When agents disagree, I want the dispute escalated to me with both sides, so that I decide once instead of babysitting rounds.*

**Value proposition (Hypothesis, H2).**
- Gain: decide faster on agent changes, with the reviewer's real findings first.
- Pain relieved: fewer "almost right, but not quite" changes merged (66% report this experience, U-S06); less self-review bias when the reviewer is another vendor (U-S27; mechanism shown on summarisation, not code).
- Proof: a record per change (handoff, verdict, commands observed, cost, acceptance time and note) that travels with the PR.
- Honesty: cost per accepted change shown in tokens and estimated dollars; unknowns shown as unknown.

**Competitive differentiation (Inference; to be proven).** Antra competes on the *decision*, not on the agents.
- Against vendor agent apps: cross-vendor by design, with a gate bound to a snapshot.
- Against the Codex plugin gate: a human decision and a durable record, round limits and escalation.
- Against Claude Approvals: works before the PR, any vendor, individuals included.
- Against Augment Intent: snapshot-bound human acceptance and a portable record (to verify hands-on, market Q6).
- Against Entire: an acceptance decision and an independent verdict, not session provenance; a possible integration rather than a competitor.
- Against OSS orchestrators: evidence and acceptance, not parallelism.

---

## 5. Product principles (proposal)

1. **The decision is the product.** Every feature must make the human's accept / change / stop decision faster or better founded; otherwise it waits.
2. **Independent by default.** The reviewer is a different agent and, by default, a different vendor; the app says when it is not.
3. **Evidence over claims.** Show what was run, not what an agent says it ran; unknown stays unknown (the intent of ADR-006, whose status is still "proposed").
4. **Cost is a feature.** Show cost per accepted change; never spend more than the user agreed.
5. **Native and unmodified.** Run the user's own Claude Code and Codex as they are; never route credentials (ADR-005; S53).
6. **Land where work already lives.** Antra's output reaches the PR and the team's tools; no one should have to move their workflow into Antra. (This principle is why the surface is an open question, Option E.)
7. **First-session value.** A new user reaches a first accepted change in 30 minutes, or whatever blocks it is the top bug.
8. **Fewer agents, better checked.** Add agents or automation only when evidence shows the checked single-issue loop works.

These extend the lab's Handbook v0.1 (`aerl/handbook/principles.md`) for product decisions.

---

## 6. North Star Metric, success metrics, outcome roadmap

**North Star Metric (proposal): trusted accepted changes per active user per week.** A change counts when an independent reviewer approved, the user accepted, and the issue was not reopened within 14 days; a week's figure is final only 14 days later (newer acceptances are provisional). It is paired with **the share of accepted changes not reopened**, so the metric does not reward volume alone.

Measurable today as a proxy (Fact, code: `executions.accepted_at` set in `service/execution/workflow/accept.go:56-58`; reopen is DONE→TODO in `issue_activities`, `store/sqlite/issues.go:24,117-126`). Limits: a reopen is not always a defect (scope changes overcount); defects found after merge are invisible unless the user reopens the issue (undercount); an accepted issue under PR delivery reaches DONE only when delivery completes, so it cannot be reopened while delivery is broken (A-02); "fixed as a defect" needs the defect record (O3); a 14-day window cannot be fully observed inside a 14-day trial. The read-only query is in `users/validation-kit.md` §6.3 (from the engineering review; tested on the 057 schema with synthetic rows, not on a real Antra database).

**Supporting metrics.**
| Metric | Why | Measurable today? |
|---|---|---|
| Time from install to first accepted change | First-session value | Self-report / screen-share during trial |
| Time from handoff to decision | Core speed claim | Partly (timestamps in DB, stored as text; see the query notes); diary in trial |
| Share of issues where the reviewer raised a finding the user rated real | Core quality claim | Blind rating form in trial (no product change) |
| Reopened accepted changes; escaped defects later | Trust | Reopens yes; defect reason after O3 |
| Cost per accepted change | Binding cost | Tokens yes; Claude $ is the CLI's API-price estimate; Codex $ to be estimated; plan share by diary |
| Requests and tokens per accepted issue vs native | Overhead | Benchmark V1.1 on current master |
| Week-2 reuse in trial | Retention | Day-14 check-in |
| Willingness to pay | Viability | Survey + paid design-partner offer |

**Outcome roadmap (proposal; replaces a feature list).** Engineering estimates are the engineering reviewer's (Inference).

| Horizon | Outcome | Evidence it is done | Main work (to Alex as proposals) | Existing items |
|---|---|---|---|---|
| Now (weeks 1-3) | **O1. A new user can safely reach a first accepted change.** | 3 internal testers reach a first accepted change in < 30 min on a Finder-launched, ad-hoc-signed build, with no data surprise | Alpha must-haves: A-01 decision, A-02 check, A-03 minimum, CI on tag, knowledge pack check (A-07), budget guidance (A-06), logs (A-05), checklist fix (A-20); one recorded native acceptance run (paid, founder approves) | Audit founder checklist |
| Now, in parallel | **O2. We know whether the problem is real, who has it, and what Antra costs.** | H1 and H4 decided against kit thresholds; V1.1 measured on current master | Interviews and survey (kit); Benchmark V1.1 with F-002 fixes (paid, capped); market Q4 and Q6 checks | Validation kit; V1.1 |
| Next (weeks 4-8) | **O3. The acceptance decision is clearly better informed.** | H2 confirm conditions met (kit §5): cross-vendor reviewer findings rated real in ≥ 30% of non-trivial issues, more real findings than the same-vendor arm, checking time lower for ≥ 5 of 8, ≥ 3 of 8 reuse on their own | Built in parallel with the trial, shipped after it: acceptance summary; cross-vendor default + warning (after PDR-012); defect reason on reopen; Codex cost estimate; escalation shown as "waiting for your decision" from the recorded cause (no state-machine change) | #196 (UI-only form); #197 reduces to the Codex estimate while #193 is deferred |
| Next | **O4. Antra costs users an acceptable share of their plan.** | Reduction target set from V1.1 and met; H3 not killed (kit §5) | Request-overhead reduction scoped from V1.1; knowledge index fix (F-005) | V1.1, #197 |
| Later (months 2-4) | **O5. Evidence leaves the laptop.** | (new, not in the kit; pre-register before day 61) ≥ 3 design partners attach the record to a PR someone else reviews | Record in the draft PR body or a comment (PDR-006) | new |
| Later | **O6. Antra has one public proof point.** | A pre-registered benchmark of cross-vendor vs same-vendor review published with data | Scripted review-only benchmark runner outside the app (no workflow change); 20-40 PRs | new |
| Conditional | **O7. Teams or delegation pull Antra forward** (Option D or B) | (new; pre-register before day 61) the triggers in §3 | Multi-user scope, or Lead (#193); persisted WAITING phase (#196 full) only if the trial shows it is needed | #193-#195 |

**M2 recommendation.** M2 = O3 + O4 (+ O5 if time allows), entered after O1. Keep #196 (as the UI-only state) and #197 (as the Codex estimate) in M2. Move #193 (Lead), #194 and #195 (risk and selective review; shadow logging only once the defect record exists) and Director Desk to conditional. This supersedes the cycle-1 roadmap proposal's M2 order (DQ-07).

---

## 7. 30 / 60 / 90-day validation plan

All outreach and posts need the founder's approval; paid inference needs the founder's approval and a cap. The trial runs on the current build (alpha must-haves only), so the kit's measures stay valid; O3 features are built in parallel and shipped after the trial.

| Days | Goal | Activities | Decision at the end |
|---|---|---|---|
| 1-30 | Problem, segment, cost | Fix alpha must-haves (O1). Recruit and run 12-15 SEG-A interviews (at least half from general agent-user channels), 8 contractor (SEG-G), 5 Vietnamese delivery-lead (SEG-E) and 6 tech-lead/EM (SEG-C) interviews (H1, H4, H5, H6). Field the survey (target 150 qualified, ≥ 60 SEG-A; kit §4). Run Benchmark V1.1 with F-002 fixes on current master (paid, capped). Answer market Q4 on a Copilot Pro+ trial and do a one-hour hands-on of Augment Intent (Q6); if Q4 is "yes, with a recorded gate", re-run the A vs C decision before day 31. Ask Anthropic in writing about Q7. | H1 confirmed or killed; segment order; V1.1 cost numbers; D trigger checked |
| 31-60 | Solution value | Run the shadow trial as in kit §6: 8 participants × 3 issues, each issue in a cross-vendor and a same-vendor reviewer arm where budget allows (up to 48 executions; paid, capped). Offer 3-5 paid design-partner slots (H3). Build O3 features in parallel. Pre-register the O5 and O7 thresholds. | H2, H3, H5 decided; go / pivot on Option A; E trigger checked |
| 61-90 | Proof and reach | Ship O3 features. Record on the PR (O5) for design partners. Run and publish the scripted review benchmark (O6) if H2 held. Decide multi-user scope (D) or delegation (B) only on their triggers. Set open-source criteria (PDR-020). | M3 direction; whether to raise money, open-source, or stop |

**Kill / pivot criteria (pre-registered in `users/validation-kit.md` §5; quoted, not changed).** H1 fails if ≤ 4 of 15 SEG-A name verification a top-2 pain, or the median check time is < 3 min. H2 fails if the cross-vendor reviewer's findings are rated real in < 10% of issues, or show no difference from the same-vendor arm, or only 0-1 of 8 participants report further use. If H1 or H2 fails, stop Option A and either move to Option C only (publish the research) or reassess the company direction. H3: if the Van Westendorp acceptable range tops out below $8/month, or ≥ 60% of SEG-A call the added usage a dealbreaker, request reduction becomes the gating roadmap item before any launch. H5: if the desktop form is the top stop reason for ≥ 50% of trial participants, test the headless/plugin surface (Option E). *Lab proposal, not in the kit:* if H1 and H2 hold but the H3 range tops out below $8, treat Antra as a research asset or open-source tool, not a paid product.

Instruments: `users/validation-kit.md` (35-minute interview guide with segment variants including a Vietnamese option for SEG-E, 14-question survey, recruiting channels, sample targets, shadow-trial protocol, read-only SQL for measures including the North Star proxy, thresholds).

---

## 8. Risks to this proposal

- **Vendors close the gap** (Inference). **Tripwire (pre-registered):** if Claude Approvals accepts a non-Claude reviewer, or Agent HQ / Copilot adds a pre-merge gate in which one vendor's agent reviews another's and the verdict is recorded, then within two weeks the lab re-scores Option A, and the default response is (1) ship Antra's record as an open format that works alongside those gates and (2) shift weight to Option C. Vendor neutrality alone is not protection: OpenAI already ships a cross-vendor reviewer inside Claude Code (S50).
- **Terms risk** (Fact + Inference): Anthropic steers Agent SDK products to API keys and asks products running Claude Code to accept its Commercial Terms [S53]; plan limits assume ordinary individual use. Mitigation: Q7 in writing; API-key mode as fallback (PDR-008).
- **Willingness to pay unknown** (gap): a free substitute (Codex plugin) may be good enough. Mitigation: H3 and paid design-partner offers before more building.
- **Plan-limit cost** (Hypothesis): Antra's overhead could make it a non-starter. Mitigation: V1.1 in the first 30 days and O4 before any public launch.
- **Evidence quality**: much of the review-bottleneck data is vendor-funded (Faros, Sonar, LeadDev/CodeRabbit, Qodo, and DORA by Google Cloud); independent data is thin (METR, academic mining studies). The founder should weigh vendor-funded figures accordingly.
- **Scope creep**: durable escalation (#196) and review-only mode both touch the workflow state machine; this proposal keeps both out of the app (UI-only state, scripted benchmark) unless the trial shows a need.

---

## 9. What the lab does not know

1. Whether anyone will pay for an acceptance layer on top of their subscriptions (no evidence for any segment).
2. Whether a cross-vendor reviewer catches materially more real defects than same-vendor review in real work (one anecdote in Benchmark V1; no systematic data).
3. How many developers hold paid Claude and Codex plans at once.
4. Whether developers accept a desktop app for this job rather than terminal or IDE tools.
5. How Antra behaves natively, and what it costs, on current master (no native run since #207 merged).

Product Decision Records: `pdrs.md`. Executive summary in Vietnamese: `../executive-summary-vi.md`.
