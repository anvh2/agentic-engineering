# User segments for Antra (Phase 3, user discovery)

- Written 2026-12-15. Evidence IDs (U-SNN, C-NN) refer to `evidence-review.md` and `sources.csv`.
- Antra as it is today: macOS desktop app; local; single user (the Director); BYO Claude Code and Codex subscriptions; Developer agent plus independent Reviewer agent (cross-model possible: Antra enforces a reviewer agent different from the assignee, and a different vendor is the user's configuration, not enforced); only the human accepts; per-role scoped knowledge; usage, Claude cost (the CLI's own estimate; Codex cost not recorded), commands and traces recorded locally, with no export of the record; delivery optional, at most a draft GitHub PR whose body carries only the reviewed snapshot SHA (the default keeps the worktree). Checked against code at master `51554ae5`. Pre-alpha, one user (the founder).
- No interviews have been done. Every segment profile is built from secondary evidence; pain quotes come from public sources. Willingness to pay (WTP) is **unknown** for every segment unless a figure is cited, and nothing cited measures WTP for a layer like Antra.
- Labels as in `evidence-review.md`: Empirical, Survey, Vendor-funded, Community, Inference, Hypothesis.

## 1. Fit scoring method

Each segment is scored 1 (poor) to 5 (strong) on six criteria. Weights reflect what matters for a pre-alpha, single-user, macOS product looking for design partners in the next 3 to 6 months, not long-term market size.

| # | Criterion | Weight | What 5 means |
|---|---|---|---|
| K1 | Pain intensity at verification, review or agent supervision | 25% | Strong primary or community evidence of frequent, costly pain in Antra's area |
| K2 | Fit with Antra today (macOS, local, single user, BYO Claude/Codex, draft PR) | 25% | Can use Antra this month without features Antra lacks |
| K3 | Reachability and ability to decide alone | 15% | User is the buyer; reachable through open channels or the founder's network |
| K4 | Evidence of ability or willingness to pay | 15% | Evidence they already pay for comparable spend, with headroom |
| K5 | Design-partner value (feedback quality, representativeness of the future market) | 10% | Articulate, frequent use, representative of a larger later segment |
| K6 | Low adoption barriers (security policy, procurement, switching cost, substitutes) | 10% | Nothing blocks a trial; few free substitutes |

Score = sum of weight x score. Scores are the lab's judgement from the evidence cited per segment (Inference); a reader can re-weight. Sensitivity is noted at the end.

## 2. Segment profiles

### SEG-A. Multi-agent power developers (individuals running Claude Code and Codex)

- **Who.** Experienced developers (often senior or staff+) who use two or more coding agents daily, often on Max-class plans, frequently on macOS. Includes those who already script a second model to review the first.
- **Current workflow.** Several terminals or worktrees with Claude Code and Codex in parallel; review diffs by hand; some wire a second model as reviewer through hooks or plugins (U-S32, U-S33, U-S34). 70% of senior-skewed engineers use 2-4 AI tools (U-S09). Staff+ have the highest agent use (63.5%) (U-S09).
- **Pain evidence.**
  - Review is the bottleneck: "the natural bottleneck on all of this is how fast I can review the results" and "I can only focus on reviewing and landing one significant change at a time" (U-S32, Simon Willison, https://simonwillison.net/2025/Oct/5/parallel-coding-agents/). **Community.**
  - Self-review distrust: "the model that wrote the code is the worst possible judge of it" (U-S33, https://zackproser.com/blog/codex-reviews-claudes-diffs). **Community.**
  - Usage limits break flow: "Being cut off mid-week means: Losing momentum on active projects" and Max users exhausting weekly limits in 1-2 days, with parallel subagents named as a driver (U-S31, https://github.com/anthropics/claude-code/issues/9424). **Community.**
  - "Almost right, but not quite" 66% and debugging AI code takes longer 45% (U-S06). **Survey.**
- **Jobs to be done.** (1) When I hand a task to an agent, I want an independent check before I spend my attention, so that I only read diffs worth reading. (2) When I run several agents, I want to know which result to trust and what it cost, so that I don't burn my plan limit on rework. (3) When I accept a change, I want evidence of what was run, so that I can stand behind it.
- **Frequency and severity.** Daily use (U-S07: 73% of agent users daily). Severity medium-high: costs attention and plan limits; rarely a production incident for individuals. **Inference.**
- **Tools used today.** Claude Code, Codex CLI/app, Cursor; git worktrees or fresh checkouts; DIY hooks; GitHub PRs (U-S09, U-S32, U-S33).
- **Switching cost.** Low to adopt alongside (Antra drives the same harnesses), but moderate behavioural cost: leaving terminal-native flow for a desktop app; DIY setups are already "good enough" for some. **Inference.**
- **WTP.** Unknown for an orchestration layer. Evidence of spend on the underlying tools: companies commonly pay $100-200/month per engineer for top plans; individuals on $20 plans hit limits (U-S10). **Survey.** No evidence of spend on tools on top of subscriptions. Test: Van Westendorp plus a pre-order or paid design-partner offer (`validation-kit.md`).
- **Adoption barriers.** Usage-limit cost: in a small test Antra Claude/Claude made 2.2-2.5x the requests and 1.45-1.81x the reported cost of native Claude (3 tasks, one run each, older commit; F-006 = C-39b), and users already hit limits (C-40); the effect on plan limits is a hypothesis to measure (H3), and a cross-vendor team spreads it over two plans; preference for single-agent predictability (C-03, 68%); free substitutes (DIY hooks; OpenAI's Codex plugin, whose optional gate already enforces a review loop) (C-26); macOS only (~33% of developers, C-07); company policy if used on employer code (C-48).
- **Fit today.** Strong on form (macOS, local, BYO subscriptions, single user, draft PR). Weakest point is usage-limit cost, unmeasured on plan limits (hypothesis H3).

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 4 | 5 | 5 | 3 | 5 | 3 | **4.25** |

### SEG-B. Indie hackers and solo founders

- **Who.** One-person (or tiny) product builders shipping SaaS with agents.
- **Current workflow.** Agents for implementation; founder makes all product and architecture calls; little or no formal review (U-S37). Claude Code usage skews toward startup work (32.9% vs 23.8% enterprise) (U-S30).
- **Pain evidence.** The stated top pain is not engineering: "Distribution. Full stop. I can build anything." Secondary: "No one to gut-check decisions with" and "you just make the bad call and find out two weeks later" (U-S37, https://www.indiehackers.com/post/im-a-solo-founder-competing-with-products-that-have-200-person-teams-here-s-what-that-actually-looks-like-5795d414d9). **Community (n=1).**
- **JTBD.** When I ship alone, I want a second opinion that catches what I would miss, so that I don't lose two weeks to a bad call; and I want to spend less of my plan on rework. **Inference.**
- **Frequency and severity.** Daily agent use; severity of review pain low to medium (they do not experience review as a queue). **Inference.**
- **Tools used today.** Claude Code, Cursor, VS Code; hosted platforms. (U-S37 names Claude and VS Code.)
- **Switching cost.** Low.
- **WTP.** Unknown; cost-sensitive by situation; ~30% of all surveyed engineers hit plan limits (U-S10). Test as in SEG-A, with lower anchors.
- **Adoption barriers.** Not feeling the pain; time spent on distribution; usage limits.
- **Fit today.** Strong on form, weak on felt pain.

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 2 | 5 | 4 | 2 | 3 | 4 | **3.35** |

### SEG-C. Tech Leads, Staff Engineers and Engineering Managers (inside teams)

- **Who.** People accountable for what merges: they review others' AI-heavy PRs and also delegate their own work to agents.
- **Current workflow.** Review queues swelled (PRs merged +98%, review time +91%, U-S12); 82% still review most or all AI code manually (U-S21); some teams let the same agent review its own code (47%, U-S21).
- **Pain evidence.**
  - 45% name review capacity the biggest delivery bottleneck; 18% say reviewers have enough context for blast radius; 14% have consistent standards (U-S21). **Survey; Vendor-funded.**
  - "PR review has become the main bottleneck instead of coding" (U-S36, https://hn.nuxt.dev/item/48329446). **Community.**
  - "the other six people on the team were spending the majority of the time reviewing her code"; "If I mess up this review, I was the gatekeeper of this code" (U-S35, https://stackoverflow.blog/2026/05/21/coding-agents-are-giving-everyone-decision-fatigue). **Community.**
  - Only 31% of leaders measure AI productivity gains; 58% find token metrics ineffective (U-S22). **Survey.**
- **JTBD.** (1) When AI-generated changes reach me, I want them pre-checked independently with evidence of what ran, so that I review intent and risk instead of reverse-engineering the diff. (2) When I report to management, I want cost and outcome per change, so that I can show real effect.
- **Frequency and severity.** Daily; severity high (gatekeeper accountability, burnout narrative in U-S35, U-S23). **Survey; Community.**
- **Tools used today.** GitHub/GitLab PRs, AI review bots, Copilot in large companies, Claude Code in smaller ones (U-S09, U-S19).
- **Switching cost.** High for team process; low for the TL's own delegation.
- **WTP.** Company budget exists ($100-200/month per engineer for top plans, U-S10); TL is usually not the buyer. Unknown for Antra.
- **Adoption barriers.** Antra is single user (no shared queue, no team review); employer approval for local agents on company code; personal-account policy (C-48); Windows/Linux team members excluded.
- **Fit today.** Partial: works for the TL's own delegated work and evidence; does not touch the team review queue, which is the main pain.

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 5 | 3 | 3 | 4 | 5 | 2 | **3.75** |

### SEG-D. Startup engineering teams (2-20 engineers)

- **Who.** Small product teams, CTO as buyer, heavy Claude Code use (75% in the smallest companies, U-S09).
- **Current workflow.** Agents everywhere, light process, PR review by peers; budget pressure ("devs really blowing through budget, so we may start instituting caps", U-S10).
- **Pain evidence.** Cost and limits (U-S10 quotes: "the loss of value when people hit daily limits: having to stop work immediately!"); review load as in SEG-C. **Survey; Community.**
- **JTBD.** Ship faster without losing control of quality or spend; show the board AI is paying off. **Inference.**
- **Frequency and severity.** Daily; medium-high.
- **WTP.** Team budgets exist; unknown for Antra.
- **Barriers.** Single-user Antra; mixed OS; no shared knowledge or team dashboard.
- **Fit today.** Low-medium until multi-user exists; the CTO could pilot personally (overlaps SEG-A/C).

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 4 | 2 | 3 | 4 | 4 | 3 | **3.25** |

### SEG-E. Software agencies and outsourcing teams (incl. Viet Nam)

- **Who.** Service firms delivering code to clients: from boutique agencies to large Vietnamese outsourcers serving Japan, the US and Europe.
- **Current workflow and context.** Moving from time-and-materials to outcome-based contracts: SotaTek's outcome-based share rose from 30% to 65% in two years (U-S39); FPT is moving toward story-point and outcome pricing, with Japan 44% of IT services revenue (U-S40). Some of TMA's biggest customers will not let it use AI to write code (U-S39). Vietnamese developers report large time savings (63% save 7+ h/week) and 86% (all APAC markets) validate AI output (U-S38).
- **Pain evidence.**
  - "Many of its biggest customers will not let them use it to write code" (U-S39, https://e27.co/a-vietnamese-outsourcer-is-hiring-for-ai-skills-its-biggest-clients-wont-let-it-use-20261207/). **Community.**
  - Analysis of FPT: buyers should demand baselines, measured defects, traceable approvals and kept evidence; "Buyers should judge it on accountability, not on hours" (U-S40, https://btw.media/en/after-the-man-month-fpt-softwares-ai-accountability-test). **Community (analysis).**
  - Buyers push for governance and audit rights in AI contracts (U-S42). **Community (legal).**
  - Cost is the top adoption barrier in APAC (28%); 4 in 5 work under quotas (U-S38). **Survey; Vendor-funded.**
- **JTBD.** (1) When a client restricts or questions AI use, I want a per-change record of who (human or agent) wrote, reviewed and accepted what, so that I can win and keep AI-assisted contracts. (2) Under outcome pricing, I want more accepted work per engineer-hour without more defects. **Inference** from U-S39, U-S40, U-S42.
- **Frequency and severity.** Continuous; severity high at contract level, but the evidence of a felt "need for a record" is analyst and legal commentary, not practitioner quotes.
- **Tools used today.** Not established for Vietnamese firms in the sources read; FPT has its own tools (CodeVista, Flezi) (U-S40); Copilot rollouts at FPT reported earlier (not read in detail).
- **WTP.** Unknown; cost sensitivity high (U-S38); only 7% of Vietnamese companies plan to invest in AI governance (U-S41).
- **Barriers.** Single user; macOS share among Vietnamese outsourcing engineers unknown; per-engineer BYO subscriptions conflict with company procurement and client data rules; clients that bar AI entirely.
- **Fit today.** Low-medium now; strategically interesting because an evidence record would be the product's natural deliverable to a client. K2 note: no export or shareable record exists today (code at `51554ae5`); a hand-over would need an export or a PR attachment, which is a product item. Founder proximity raises reachability.

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 4 | 2 | 4 | 2 | 4 | 2 | **3.00** |

### SEG-F. Enterprise engineering teams

- **Who.** 1,000+ engineer organisations, platform and security teams as gatekeepers.
- **Pain evidence.** Governance far behind adoption: 30% fully governed (U-S19); 3.7% of leaders say processes suffice (U-S20); 89% report an AI-related incident (U-S20); 68% want automated tracking of AI code (U-S19). **Survey; Vendor-funded.**
- **JTBD.** Govern AI-written code at scale with audit trails, policy, and measurable outcomes.
- **Tools used today.** Copilot dominant in 10,000+ employee firms (56%, U-S09); vendor review and AppSec tools.
- **WTP.** Budgets exist; procurement cycles long.
- **Barriers.** Needs SSO, multi-user, central policy, Windows/Linux, data residency, procurement; personal subscriptions forbidden in many firms (C-48 suggests 35% personal-account use, which governance teams try to stop).
- **Fit today.** Poor. Strong long-term pull for the evidence record.

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 5 | 1 | 1 | 4 | 2 | 1 | **2.55** |

### SEG-G (suggested by the evidence). Independent contractors and freelance developers delivering client work with agents

- **Why this segment.** Freelancers and sole proprietors grew from 4% to 11% of Stack Overflow respondents in a year (U-S07). They combine SEG-A's tool profile (BYO subscriptions, decide alone) with SEG-E's accountability need (client contracts with governance and audit expectations, U-S42; clients restricting AI, U-S39). A professional freelance developer is among the U-S31 complainants about limits.
- **Current workflow.** Assumed similar to SEG-A, delivering PRs into client repos. **Inference, not evidenced.**
- **Pain evidence.** Indirect only: client-side restrictions and audit demands (U-S39, U-S42); limits interrupting paid work: "Essentially paying for a service I can only use 1-2 days per week" (U-S31, stephanecoder, professional freelance developer). **Community.** No direct evidence that freelancers are asked for review evidence.
- **JTBD.** When I deliver AI-assisted work to a client, I want an independent review and a record I can hand over, so that the client trusts work they did not watch me do. **Hypothesis.**
- **WTP.** Unknown; plausible if the record helps win or bill work (Hypothesis H4).
- **Barriers.** Client repo access rules; macOS; usage limits.
- **Fit today.** Strong on form; pain unproven. K2 = 4, not 5: their job needs a record they can hand to a client, and no export or shareable record exists today (code at `51554ae5`); a hand-over would need an export or a PR attachment, which is a product item.

| K1 | K2 | K3 | K4 | K5 | K6 | Score |
|---|---|---|---|---|---|---|
| 3 | 4 | 4 | 3 | 4 | 4 | **3.60** |

Other segments considered and set aside: open-source maintainers flooded with AI PRs (strong pain, U-S36 and press, but they receive PRs; Antra serves the sender, so poor fit); learners and students (Claude Code augmentation/learning use is lower, U-S30; no WTP).

## 3. Summary table

| Segment | K1 Pain | K2 Fit today | K3 Reach | K4 WTP evidence | K5 Partner value | K6 Barriers | Score |
|---|---|---|---|---|---|---|---|
| SEG-A Multi-agent power developers | 4 | 5 | 5 | 3 | 5 | 3 | **4.25** |
| SEG-C Tech Leads / Staff / EMs | 5 | 3 | 3 | 4 | 5 | 2 | **3.75** |
| SEG-G Contractors / freelancers | 3 | 4 | 4 | 3 | 4 | 4 | **3.60** |
| SEG-B Indie hackers / solo founders | 2 | 5 | 4 | 2 | 3 | 4 | **3.35** |
| SEG-D Startup teams | 4 | 2 | 3 | 4 | 4 | 3 | **3.25** |
| SEG-E Agencies / outsourcing (incl. VN) | 4 | 2 | 4 | 2 | 4 | 2 | **3.00** |
| SEG-F Enterprise | 5 | 1 | 1 | 4 | 2 | 1 | **2.55** |

Sensitivity (Inference): with a 12+ month view (after multi-user) of K1 40%, K2 10%, K3 10%, K4 20%, K5 10%, K6 10%, SEG-C moves first (4.10 vs SEG-A 4.00), SEG-D rises to 3.60 and SEG-F to 3.30, while SEG-G falls to 3.40. With K2 = 4 (no exportable record today), SEG-G now scores below SEG-C on the default weights too (3.60 vs 3.75); its pain score is the most inference-heavy in the table, and it should be tested before resources are committed to it.

## 4. Recommended early adopters

### First: SEG-A, multi-agent power developers who already supervise two agents (with staff+ engineers using Antra on their own delegated work as the core)

Evidence for:
- They already exhibit the target behaviour without Antra: running Claude Code and Codex side by side (U-S32, U-S09), and building cross-model review by hand (U-S33, U-S34). Behaviour beats stated preference as evidence.
- Their binding constraint is the one Antra is built around: review attention (U-S32, U-S12, U-S18).
- They match Antra's form exactly (macOS-heavy practitioner community, BYO subscriptions, decide alone) and are reachable in open communities.
- Staff+ engineers have the highest agent use (63.5%, U-S09), feel review accountability, and are tomorrow's champions inside SEG-C/SEG-D.

Counter-evidence:
- 68% prefer predictable single-agent setups; only 16-17% run multiple coordinated or specialised agents (U-S08). The segment is a minority.
- DIY hooks and OpenAI's official Codex plugin give cross-model review inside the terminal at near-zero switching cost, and the plugin's optional gate already enforces a review-and-fix loop (U-S33, U-S34). What they lack is a human acceptance step bound to a reviewed snapshot, and a durable per-change record. Antra must win on those, not on the review call or the loop; its record is local only today (no export) and has no Codex cost.
- Usage limits: Max users already exhaust weekly limits (U-S31). In F-006's small test (3 tasks, Claude assignee and Claude reviewer, one run each, older commit) Antra made 2.2-2.5x the requests and 1.45-1.81x the reported cost of native Claude; plan limits follow tokens and compute, so the cost ratio is the better proxy, and a cross-vendor team spreads it over two plans. Not yet measured on current code or cross-vendor. This remains the weakest point, as a hypothesis to measure (H3).
- Self-reported productivity is unreliable (U-S01): enthusiasm in interviews may not survive real use.
- macOS is ~33% of developers (U-S43).

### Second: SEG-G, independent contractors delivering client work with agents (test before committing)

SEG-G now scores below SEG-C (3.60 vs 3.75) after the K2 correction. It stays second as a segment to test because SEG-C's main pain needs multi-user review (see below), and TLs and staff+ are recruited inside SEG-A anyway.

Evidence for:
- Fastest-growing employment category in the 2026 Stack Overflow sample (4% to 11%, U-S07); same form fit as SEG-A; decide and pay alone.
- Their clients are moving toward governance, audit rights and, in some cases, AI restrictions (U-S39, U-S42), which could turn an evidence record from a nice-to-have into something they can hand over. Antra cannot export its record today (code at `51554ae5`), so this needs a product item first.
- A natural bridge to SEG-E (agencies, including Vietnamese firms reachable through the founder) once multi-user exists.

Counter-evidence:
- No direct evidence that freelance clients ask for review evidence; the accountability pull is documented for large outsourcers and enterprise buyers, not individuals (U-S39, U-S40, U-S42).
- Freelancers are cost-sensitive and among the most exposed to plan limits (U-S31 quote).
- Clients that bar AI outright cannot be served by any evidence record (U-S39).

### Why not SEG-C first, despite the strongest pain

The strongest pain (team review queues, U-S21, U-S12, U-S35) sits in a workflow Antra does not yet touch: Antra is single-user and ends at a draft PR the team then reviews. A TL can trial Antra on their own work (counted inside SEG-A), but the team problem needs multi-user review and shared evidence. Recommendation: recruit staff+ and TLs within SEG-A interviews, and use their answers to scope multi-user, rather than targeting SEG-C as a segment now.

### Note on Viet Nam

The founder's location makes SEG-E reachable for interviews (K3 = 4), and the shift to outcome-based contracts (U-S39, U-S40) is a strong structural reason the evidence record could matter. But the evidence also shows client bans on AI code, high cost sensitivity, and almost no planned governance spend (U-S38, U-S41). Recommendation: run 5 discovery interviews with Vietnamese agency or delivery leads in the first round (cheap, local) to test the "client asks for evidence" hypothesis (H4), without building for them yet.
