# Market landscape for Antra: AI coding agents, orchestration and AI review (as of 15 Dec 2026)

Cycle 2, Phase 3, market workstream. Author: product research role (market landscape). Evidence ids in brackets (for example [S12]) point to `sources.csv` in this folder and to the source list at the end.

## 1. Executive summary

1. Running Claude Code and Codex natively, in parallel worktrees, from a desktop app is now a commodity. Each big vendor ships its own version (Claude Code agent view, the Codex app, the GitHub Copilot app, the Cursor / Grok Build Agents Window), and at least five free open-source apps run third-party CLIs as they are (Paradev, formerly Superset; Emdash; Vibe Kanban; Sculptor; Conductor) [S05, S14, S17, S30, S40–S43]. Empirical (the products exist); "commodity" is Inference [I01].
2. Selling an orchestrator on its own has been a poor business. Terragon shut down in January 2026, Vibe Kanban shut down in April 2026 ("most users on free plans"), and Meta acquired Conductor in November 2026, closing its cloud on 20 November [S36, S38, S39]. Empirical and press report.
3. AI pull-request review is crowded and has moved to usage pricing. Bugbot averages about $1 to $1.50 per run [S12]. Greptile charges $1 to $10 per review in credits [S47]. Claude Code Review bills tokens with no flat price [S03]. Copilot review uses AI credits plus Actions minutes [S20]. CodeRabbit reports $100M ARR and 3M+ PRs reviewed per week [S45].
4. Cross-model review is already available. OpenAI's own Codex plugin for Claude Code adds `/codex:review`, `/codex:adversarial-review` and an optional review gate: once switched on, a Stop hook runs a Codex review of Claude's work and blocks Claude from stopping until the findings are addressed, which is an enforced writer-reviewer loop (no round limit; the README warns it can drain usage limits) [S50]. GitHub Agent HQ lets you assign Copilot, Claude and Codex to one issue and compare the results [S22]. Copilot code review's "balanced" level runs three reviewer models, with a fourth combining them [S21]. Augment Intent pairs bring-your-own Claude Code or Codex with Verify and Critique agents [S51].
5. Governed acceptance is arriving on GitHub itself. Anthropic's Claude Ship (Code Review is GA; PR Steward and Claude Approvals are in public beta) lets a team write a policy file that sets how many people must approve each path and whether Claude may approve [S02, S04]. GitHub's agent control plane (GA 26 Feb 2026) logs agent actors and sessions [S23].
6. The gap that is still open is narrow. We found no product that keeps one record per change, across vendors, tying together the developer handoff, an independent reviewer's verdict, the commands actually run, cost, and the named human's acceptance, made before the PR exists. Inference: "none found" is not proof that none exists.
7. Platform risk is real. After SpaceX bought Cursor ($60B, June 2026) and renamed it Grok Build (30 Nov 2026), OpenAI said Cursor would get no future OpenAI models [S08, S10, S11]. Anthropic's terms allow an end user to sign in to the unmodified Claude Code binary with their own subscription, but attach conditions: preinstalling or running Claude Code in a product "requires agreeing to our Commercial Terms of Service"; third parties may not route Free, Pro, Max or Ultra credentials; and developers building products, "including those using the Agent SDK, should use API key authentication" [S53]. Inference, limited to issue turns: Antra's issue turns launch the user's own unmodified `claude -p` (and `codex exec`, whose terms we did not review) under the user's own sign-in, which is the pattern Anthropic's terms describe, subject to the Commercial Terms condition [A01]. Antra's Director chat is different: it runs `claude-agent-acp`, an adapter whose binary embeds the Claude Agent SDK, on the user's subscription sign-in, which the terms steer to API keys; Antra's own code marks the adapter's licence as pending with the note "Legal confirmation is open" [A01]. Neither path is settled in writing (Q7), and neither is a moat.
8. The vendors are large and growing fast (vendor-reported): Claude Code above $2.5B run-rate (Feb 2026), Codex above 5M weekly active users (Jun 2026), Cursor about $2.6B annualised (Jun 2026), Cognition above $1.4B run-rate (Dec 2026) [S06, S16, S08, S29].
9. Verdict: two of Antra's three claims are commodity. Native-harness-first is commodity. Cross-model review is commodity as a feature, but a measured, enforced default would still be rare. Governed human acceptance with evidence is partly offered (GitHub-side policy gates), but not as a cross-vendor, pre-PR evidence record. Inference. Note that Antra itself enforces only a reviewer agent different from the assignee; a different vendor is the user's configuration [A01].
10. What differentiates Antra, if anything, is proof, not features. That means a published, honest record of whether independent cross-vendor review catches defects that same-vendor review and Claude Approvals-style gates miss, and what each accepted change costs. Inference.

## 2. Method and date

- Live web research on 15 Dec 2026 using WebSearch and WebFetch. We preferred primary sources: vendor docs, pricing pages, changelogs and launch posts. Reputable press was used for deals and revenue. The fetch tool sometimes served a stored copy, and where it showed that copy's date we recorded it in `sources.csv`. Nothing was used hands-on.
- Starting point: lab notes F-008 (13 Dec), F-016 (14 Dec), F-007 and the roadmap proposal. Two F-008 statements are now out of date. Agent HQ's "one premium request per session" was replaced by GitHub AI Credits on 1 Jun 2026 [S20]. Claude Code Review's "$15 to $25 per review" figure from Anthropic's March 2026 blog is not repeated in today's docs, which give no flat price [S03].
- Labels: **Empirical** (official docs, pricing or changelog), **Vendor claim** (vendor-stated numbers or capabilities not independently checked), **Press report**, **Community feedback**, **Inference**, **Hypothesis**.
- Label mapping to the users workstream (`../users/`), which uses Empirical / Survey / Vendor-funded / Community / Inference / Hypothesis: Vendor claim here = Vendor-funded there, applied to a capability or number; Community feedback = Community; Press report has no users-side equivalent (it marks a third party relaying a claim). Source ids differ between the two files: this file's S-ids are not the users file's S-ids.
- Claims about Antra itself are checked against its code at master `51554ae5` and cited as [A01] (see `sources.csv`).
- Name checks:
  - **Mastra Factory** exists. It is an open-source "software factory" from Mastra, announced or updated on 18 Nov 2026 [S31]. Do not confuse it with **Factory** (factory.ai, now factory.com, maker of Droids) [S34] or with Warp's "Factories" credits [S49].
  - **OpenClaw** exists, but it is not a coding-agent orchestrator. It is a self-hosted, general-purpose personal agent (formerly Clawdbot, then Moltbot) by Peter Steinberger, now run by a foundation, with more than 250k GitHub stars [S33]. It matters here only as a sign of the agent-security and subscription-terms climate.
  - **Cursor** is now **Grok Build** (SpaceX/xAI).
- Not verified: Qodo pricing, CodeRabbit list prices, Jules prices, Kiro's current prices (the page found is from Aug 2025), OpenHands Cloud prices (page undated), Paradev prices, Warp Oz prices, the Claude Code Review cost per PR, and whether GitHub Agent HQ runs Claude and Codex in their native harnesses.
- Out of scope (covered by the other researcher): developer surveys and academic evidence.

## 3. Competitor profiles

### 3.1 Summary table

| Product (owner) | Positioning | Where it runs | Human oversight model | Multi-agent / cross-model | Review / verification | Antra relevance |
|---|---|---|---|---|---|---|
| Claude Code + Claude Ship (Anthropic) | First-party agent, terminal, desktop, web, plus PR agents | Local CLI/desktop; cloud sessions; reviews on Anthropic infra | Permission modes; agent view "Needs input"; Approvals policy (seats per path; Claude approves or only comments) | Subagents; agent teams (experimental); Claude models only. Codex reachable through OpenAI's plugin | Code Review: multi-agent find, verify, rank; no approve by itself. PR Steward fixes. Approvals gates merge if required | Closest to Antra's governance claim; Claude-only reviewer, Team/Enterprise, GitHub-side |
| OpenAI Codex (OpenAI) | First-party agent: app, CLI, IDE, cloud | Local app/CLI; cloud tasks | Review queue in app; PR review comments | Multi-thread app with worktrees; OpenAI models only; Codex plugin runs inside Claude Code | `@codex review`, automatic review, flags P0/P1 only; Security Review (research preview) | Codex is both an Antra harness and a reviewer competitor |
| GitHub Copilot + Agent HQ + Copilot app (GitHub/Microsoft) | The PR platform as agent hub | Cloud agent; desktop app with local or cloud sandboxes | Interactive / Plan / Autopilot modes; branch rules; enterprise AI Controls and audit logs | Agent HQ: Copilot, Claude, Codex on one issue to compare (Claude and Codex preview as of Feb 2026); app supports many LLMs and BYOK | Copilot code review (agentic; balanced = 3 models + combiner); Code Quality | Owns the PR surface where Antra delivers; strongest platform threat |
| Grok Build, formerly Cursor (SpaceX/xAI) | Agent-first IDE + cloud agents | Local IDE; cloud agents | Diffs view; team service accounts | Composer and Grok models; Anthropic and Google third-party; OpenAI access winding down | Bugbot (usage-based, effort levels); Graphite acquired Dec 2025 | Shows model-access risk when a tool depends on a rival lab |
| Devin (Cognition) | Autonomous cloud engineer; Windsurf IDE | Cloud | Async sessions; PR review | Own agent | Devin Review (usage-based after a 2-week trial; free for OSS) | Autonomy pole of the market |
| OpenHands (All Hands AI) | Open-source agent + "Agent Control Plane" | Self-host or cloud | Least-privilege policies, audit log per action, cost per workflow | Model-agnostic | Not specific | Governance plus cost attribution overlaps Antra's evidence idea |
| Mastra Factory (Mastra) | OSS "software factory": kanban stages | Cloud sandboxes / microVMs; self-host or hosted | Approvals configurable per stage (can be off); Slack approvals | Any model provider; Mastra Code harness (Claude Code/Codex not named) | Review stage is configurable | Same "issue → stages → PR" shape as Antra, team/cloud oriented |
| Factory (Droids) | Enterprise autonomous agents; Missions; Factory Desktop | Cloud + desktop | Governance "next phase", not shipped per vendor | "Any model, any interface" | Not specific | Enterprise competitor with funding |
| Augment Intent | macOS orchestrator, spec-driven | Local | Coordinator writes spec; user can edit; Verify gate | Auggie + BYOA Claude Code, Codex, OpenCode | Verify, Critique, Code Review roles | **Closest shape to Antra** (native harnesses + verifier roles) |
| Conductor (Meta since Nov 2026) | Parallel first-party agents on Mac | Local; cloud closed 20 Nov 2026 | Developer reviews diffs | Claude Code, Codex, Cursor, OpenCode and others | Diff review | Acquired; core app works until early 2027 per TechCrunch [S39], unclear after that |
| Paradev (formerly Superset), Emdash, Sculptor, Vibe Kanban, Orca etc. | Free OSS parallel-agent workspaces | Local; some remote/cloud tiers | Developer reviews diffs, comments back | 9 to 20+ CLI agents as they are | Diff/PR/CI views | Proof that native multi-harness is free |
| Warp + Oz | Terminal ADE + cloud agent orchestration | Cloud (or self-hosted for enterprise) | Audit trail and shareable link per run | Not stated which harnesses | Not specific | Audit-trail-per-run overlaps |
| Amp | Coding agent, team features | Local + hosted "orbs" | Enterprise audit logs, spend limits | Multi-provider | Not specific | Low relevance |
| CodeRabbit, Greptile, Qodo, Graphite | Specialist AI review | SaaS | Comments; CodeRabbit Triage routes by risk | Model-agnostic (CodeRabbit) | Core product | Reviewers Antra would compete with or plug in |
| Entire (Dohmke) | Agent provenance: session checkpoints in the repo, Entire Review | Git network (preview) | Reasoning attached to changes | Claude Code, Codex, Cursor, Factory, Copilot | Entire Review | **Overlaps "evidence of what the agent did"** |

### 3.2 Short profiles (claims labelled)

**Claude Code / Claude Ship (Anthropic).**
- Plans: Claude Code is included in every paid plan. Pro is $20/mo (or $17/mo billed annually). Max is $100, Ultra $200. Team is $20/$25 per standard seat and $100/$125 per premium seat. Enterprise is $20/seat plus API-rate usage, with a 20-seat minimum [S01]. Empirical; page undated, seen 15 Dec 2026.
- Code Review: several agents search in parallel, a verification step drops false positives, and findings are ranked. A review doesn't approve or block by itself. It reads code and does not run it. Team and Enterprise only, GitHub only, and not available with ZDR, HIPAA or CMEK. Billed by tokens through usage credits, with an org spend limit and an analytics dashboard [S02, S03]. Empirical.
- Claude Approvals (public beta): `.claude/approvals.yml` sets `seats` per path, `claude: approves|comments`, an observe mode, and classifier conditions such as risk. Its check blocks a merge only if made a required check [S04]. PR Steward pushes fixes and is "designed not to approve or merge" [S02]. Empirical.
- Multi-agent: agent teams are experimental. Teammates use Claude models picked per teammate, and permission prompts bubble up to the lead [S05]. Agent view (research preview) runs background sessions in their own worktrees, opens draft PRs, and never pushes to main [S14]. Empirical.
- Adoption: run-rate above $2.5B, and business subscriptions 4x since 1 Jan (12 Feb 2026) [S06]. Vendor claim via press.
- Differentiation vs Antra: Anthropic's governance layer is built for orgs on GitHub with Claude as the only reviewer.

**OpenAI Codex.**
- Plans: Free $0; Go $8; Plus $20 (web, CLI, IDE, iOS, automatic code review, Slack); Pro from $100 ($100/$200/$500); Business $20/user/mo billed annually or $25 monthly; Enterprise/Edu contact sales. API-key use has no cloud features such as GitHub code review [S07]. Empirical; stored copy dated 15 Dec 2026.
- Review: `@codex review` or automatic review. Flags only P0/P1. Reads review rules from `AGENTS.md`. Separate Security Review in research preview [S15]. Empirical.
- Codex app: macOS (2 Feb 2026), Windows (4 Mar 2026), multiple agents, built-in worktrees, review queue [S17]. Empirical.
- Adoption: "more than a million developers have used Codex" in the past month (Feb 2026) [S17]; above 5M weekly active users (2 Jun 2026) [S16]. Vendor claims.

**GitHub Copilot / Agent HQ / Copilot app.**
- Plans (AI credits): Free $0; Pro $10 (1,500 credits); Pro+ $39 (7,000); Max $100 (20,000); Business $19/seat (1,900, pooled); Enterprise $39/seat (3,900, pooled); overage $0.01/credit [S19]. Empirical; the page's feature checkmarks did not render, so per-plan inclusion of code review and third-party agents is not verified.
- Billing change: usage-based from 1 Jun 2026. Code review also uses Actions minutes [S20]. Empirical.
- Agent HQ (4 Feb 2026): assign an issue to Copilot, Claude, Codex or all three and compare. Output arrives as draft PRs. Admins choose the allowed agents and models. Sessions are logged. Required Pro+ or Enterprise at launch [S22]. Empirical as of that date; current status not re-verified.
- Agent control plane (GA 26 Feb 2026): audit log `actor_is_agent`, `agent_session.task` events, a 24h session view filterable by third-party agent [S23]. Empirical.
- Copilot code review (6 Nov 2026): API-managed settings, attribution fields, the balanced effort level uses three reviewer models plus a combiner [S21]. Empirical.
- Copilot app (GA June/July 2026): macOS, Linux and Windows; worktree per session; local or cloud sandbox; Interactive, Plan and Autopilot modes [S18]. Empirical. The doc page does not name Claude or Codex as harnesses inside the app.

**Grok Build, formerly Cursor (SpaceX).**
- Deal: SpaceX agreed to buy Anysphere for $60B in stock (8-K, 16 Jun 2026). Cursor had about $2.6B annualised revenue per Reuters [S08]. Press report.
- Renamed Grok Build on 30 Nov 2026. Agents Window rewritten. Migration commands from Claude Code and Codex exist [S10]. Press report.
- OpenAI: Cursor gets no future OpenAI models [S11]. Press report citing an OpenAI post. Grok Build plans: Free; Plus $8; Premium $30; Super $100; Ultra $200. Cloud agents start at Premium. Third-party models are billed separately [S09]. Empirical.
- Legacy Cursor docs list Teams at $40/user and Cloud Agents at API price, with "VM compute… priced in the future" [S13]. The page is undated and may be stale. Bugbot moved from $40/seat to usage pricing at about $1 to $1.50 per run, effective at renewals after 8 Jun 2026 [S12]. Empirical.
- Cursor acquired Graphite (Diamond review) in Dec 2025 [S48]. Press report.

**Devin (Cognition).**
- Plans (14 Apr 2026): Free; Pro $20; Max $200; Teams usage-based with an $80/mo minimum; Enterprise custom. Devin Review is usage-based after a 2-week trial and free for OSS [S27]. Empirical.
- Funding: $2B+ at $48B with run-rate near $900M (Sep 2026) [S28]. More than $3B at $78B with run-rate above $1.4B (4 Dec 2026) [S29]. Company figures via press.

**OpenHands (All Hands AI).**
- Agent Control Plane (6 May 2026): parallel workflows, sandboxing, least-privilege policies, an audit trail per action, spend per workflow. 70k+ stars [S26]. Vendor claim.
- Cloud plans: pay-as-you-go, or Pro $20/mo with BYOK and no markup [S25]. Empirical but undated; the default model shown (Claude Sonnet 4) suggests the page may be old.

**Mastra Factory.** Open-source; work comes in from GitHub, GitLab, Linear, Jira or Incident.io and moves through stages (Triage, Plan, Review, Done). Approvals can be set per stage and turned off. Runs in cloud sandboxes. Any model provider. Pricing not stated [S31]. Empirical. Reported use: "238 PRs alongside 630 merged PRs from humans" in a week [S32]. Community feedback (HN-cited); weak.

**Factory (Droids).** $150M Series C at $1.5B (16 Apr 2026). A later $200M at $5B is mentioned but not detailed. "Hundreds of thousands of developers" daily. Governance is listed as the next phase, not shipped [S34]. Vendor claim.

**Augment Intent.** BYOA Claude Code, Codex and OpenCode. Coordinator plus Verify, Critique and Code Review specialists. Indie $20, Standard $60/dev, Max $200/dev [S51]. Vendor claim (Augment-authored comparison, Mar–Jun 2026).

**Free orchestrators.**
- Paradev (formerly Superset), MIT: 20-odd CLI agents as they are; local free; remote, cloud and mobile on paid tiers (prices not stated) [S42].
- Emdash, Apache-2.0: 9+ agents, SSH remotes [S43].
- Sculptor, MIT: Claude, plus Pi experimentally [S41].
- Vibe Kanban, Apache-2.0: 10+ agents, 28.1k stars, now community-maintained after the shutdown [S37, S38].
- Conductor: runs "first-party" Claude Code, Codex, Cursor, OpenCode and others; acquired by Meta; cloud closed [S39, S40].
- All Empirical except the deal, which is a press report.

**Warp Oz.** Cloud orchestration for hundreds of agents, with an audit trail per run and a self-host option. Warp says 700k+ developers use it [S49]. Vendor claim.

**AI review specialists.**
- CodeRabbit: $100M ARR, 20k+ customers, 400k+ MAU, 3M+ PRs per week (12 Nov 2026) [S45]; $143M Series C plus "Agentic Change Management" (Triage by risk, Change Stack) (Aug 2026) [S46]. Vendor claim / press.
- Greptile: Pro seat fee dropped in Oct 2026; $1 credits; 1, 3 or 10 credits per review level [S47]. Third-party tracker citing the pricing page.
- Qodo: not verified.

**Agent provenance.** Entire stores agent session checkpoints in the repo, plus Entire Blame and Entire Review. Works with Claude Code, Codex, Cursor, Factory and Copilot. $60M seed (Feb 2026) [S52]. Press/analyst report.

**Jules (Google), Kiro (AWS).**
- Jules limits: 15, 100 or 300 tasks per day by plan, with prices tied to Google AI plans, not stated [S54]. Empirical; the page looks dated.
- Kiro: $0/$20/$40/$200 as of Aug 2025 [S55]. Possibly stale.
- Both low relevance to Antra.

## 4. Pricing table (seen 15 Dec 2026 unless noted)

| Product | Tiers (USD) | Review pricing | Source / label |
|---|---|---|---|
| Claude (Code included) | Pro $20 ($17 annual); Max $100; Ultra $200; Team std $20 ann / $25 mo, premium $100 / $125; Enterprise $20/seat + API usage, 20-seat min | Code Review: tokens via usage credits, no flat price; org spend cap | S01, S03 Empirical |
| OpenAI Codex | Free; Go $8; Plus $20; Pro $100/$200/$500; Business $20 ann / $25 mo per user; Enterprise contact | Included in plan limits (Plus and above); API key: no cloud review | S07 Empirical |
| GitHub Copilot | Free; Pro $10; Pro+ $39; Max $100; Business $19/seat; Enterprise $39/seat; credits $0.01 | AI credits + Actions minutes | S19, S20 Empirical |
| Grok Build (formerly Cursor) | Free; Plus $8; Premium $30; Super $100; Ultra $200; legacy Cursor Teams $40/user (undated) | Bugbot about $1–1.50/run usage-based (from Jun 2026 renewals) | S09, S12, S13 Empirical |
| Devin | Free; Pro $20; Max $200; Teams usage, $80 min; Enterprise custom | Devin Review usage-based; OSS free | S27 Empirical (Apr 2026) |
| OpenHands Cloud | PAYG (LLM up to 2x markup); Pro $20/mo (BYOK, 1x) | n/a | S25 Empirical, undated |
| Amp | Hobby free; Individual $20; Megawatt $50/$100; Teams no plan fee; Enterprise custom | n/a | S56 Empirical (page modified 17 Nov 2026) |
| Augment Intent | Indie $20; Standard $60/dev; Max $200/dev; Enterprise custom | Verify agent in credits | S51 Vendor claim |
| Greptile | Credits $1; Base/Plus/Apex review = 1/3/10 credits; no seat fee since Oct 2026 | Core product | S47 Third-party tracker |
| CodeRabbit, Qodo, Jules, Warp Oz, Paradev paid tiers, Mastra Factory hosted | **Not verified** | — | Verify on vendor pricing pages |
| Conductor, Sculptor, Emdash, Vibe Kanban, Paradev Free | Free software; pay your own model plans | — | S40–S43 Empirical |

Inference: per-seat prices for agents cluster at $20 (entry) and $100–$200 (heavy use). Review has gone to metered use at roughly $1 to $10 per review for the specialists. A free desktop orchestrator is the price anchor Antra would face.

## 5. Positioning map

Axis A runs from autonomy (agent finishes and merges or opens PRs with little gating) to governance (explicit gates, policy, evidence). Axis B is where agents run: local or cloud. Axis C is single-vendor vs multi-vendor agents.

| | Local-first | Cloud-first |
|---|---|---|
| **Autonomy, single-vendor** | Codex app; Claude Code agent view; Grok Build IDE | Devin; Codex cloud; Claude Code cloud sessions; Grok Build cloud agents; Jules |
| **Autonomy, multi-vendor** | Conductor, Paradev, Emdash, Sculptor, Vibe Kanban (free) | Warp Oz; Factory; Mastra Factory (approvals optional); Terragon (closed) |
| **Governance, single-vendor** | (none found) | Claude Ship (Code Review + Approvals + Steward); Copilot code review + AI Controls |
| **Governance, multi-vendor** | Augment Intent (verifier roles, BYOA); **Antra (target)** | GitHub Agent HQ + agent control plane; OpenHands Agent Control Plane; Entire (provenance); CodeRabbit (model-agnostic review + Triage) |

Inference: the "governance, multi-vendor, local" cell is thin, with Augment Intent and Antra. The cloud/GitHub version of that cell is held by GitHub, the platform where Antra's PRs end up.

## 6. Convergence vs gaps

**Converged (commodity, Empirical across vendors):**
- Parallel agents in isolated worktrees, with a desktop or terminal dashboard [S05, S14, S17, S18, S30, S40–S43].
- Background and cloud agents that open draft PRs [S14, S22, S30].
- Running third-party CLIs as they are (Conductor, Paradev, Emdash, Vibe Kanban, Intent BYOA, Agent HQ).
- AI PR review with severity ranking and verification passes, often multi-agent or multi-model inside one vendor [S02, S21, S12].
- Repo-level guidance files for agents and reviewers (CLAUDE.md, REVIEW.md, AGENTS.md "Code Review Rules", Copilot custom agents) [S02, S15, S23]. Inference: Antra's per-role knowledge delivery uses the same mechanism; its packaging is what differs.
- Spend caps and usage dashboards per vendor [S03, S20].
- Agent audit logs on the platform side [S23, S26, S49].

**Rare or partial (Inference unless cited):**
- Cross-vendor review as an enforced default rather than an opt-in. The Codex plugin's review gate is an enforced loop once switched on (a Stop hook blocks Claude until Codex's findings are addressed), but it is opt-in, has no round limit and keeps no durable verdict record [S50]. Agent HQ's "compare" is ad hoc [S22]. None found that requires a different vendor's reviewer by policy and records its verdict as a gate. Antra does not require one either: it enforces a reviewer agent different from the assignee, with a 3-round limit and escalation, and a different vendor is the user's configuration [A01].
- A structured developer-to-reviewer loop with recorded verdicts and round limits before a PR exists. Intent's Verify/Critique roles are the nearest [S51]. Claude Ship loops Review and Steward on the PR, Claude only [S02].
- One record per change across vendors: handoff, reviewer verdict, commands run, cost, and human decision. Pieces exist separately (Entire's checkpoints [S52], OpenHands' cost per workflow [S26], Claude review analytics [S03], GitHub audit [S23]). None found that combines them. Antra records these locally today, with two gaps: no cost for Codex turns (recorded as unknown; Claude cost is the CLI's own API-price estimate) and no export or PR attachment of the record (the draft PR body carries only the reviewed snapshot SHA) [A01].
- Cost per accepted change across Claude and Codex. None found.

**Real gaps that may not be worth filling (Hypothesis):** local, single-developer governance. The buyers who need governance (regulated orgs) want it on GitHub, in the cloud and in their audit systems. Desktop users mostly want speed.

## 7. Implications for Antra

**Facts (from sources above):**
- F1. Native multi-harness running is free and widespread, and includes products from labs and platforms [S14, S17, S18, S40–S43].
- F2. Standalone orchestrator companies have shut down or been acquired [S36, S38, S39].
- F3. Cross-model review exists as an official OpenAI plugin for Claude Code, with an optional gate that, once switched on, enforces a review-and-fix loop [S50], and as multi-agent compare on GitHub [S22].
- F4. Anthropic sells a policy-gated approval layer (Claude Approvals) with per-path human seats and AI-approve-or-comment rules, in public beta [S04].
- F5. Anthropic's terms allow products that run the unmodified Claude Code binary with each end user's own credentials. They forbid routing subscription credentials or intermediating usage, and note that advertised plan limits assume "ordinary, individual usage" [S53]. Two conditions apply to products: preinstalling or running Claude Code in a product requires agreeing to Anthropic's Commercial Terms, and developers building products, including on the Agent SDK, "should use API key authentication" [S53]. As of Oct 2026, Agent SDK and `claude -p` usage draws on subscription limits [S57].
- F6. Model access can be withdrawn when ownership changes (OpenAI → Cursor) [S11].

**Inferences (lab judgement):**
- I1. Stop describing native-harness-first or cross-model review as differentiators in themselves. Present them as table stakes Antra does correctly. Updates F-008, which called cross-harness pairing a "differentiator."
- I2. The only defensible claim is evidence: whether an independent reviewer agent (Antra enforces a different agent; a different vendor is the user's configuration today [A01]) from another vendor, plus a named human acceptance catches defects that same-vendor review and gates miss, at what cost. This is the experiment F-007 and F-016 already point to. The market now gives cheap baselines to compare against: the Codex plugin review gate, Claude Code Review, Copilot review, and Bugbot at about $1 to $1.50 per run.
- I3. Distribution: a pre-alpha macOS app competes with free OSS apps and with vendor apps on the user's own machine. A plausible path is to position Antra's acceptance record as something that lands on GitHub (a check or PR artifact alongside Claude Approvals or GitHub branch rules), not as a separate workflow to switch to. Not built: today the draft PR body carries one line with the reviewed snapshot SHA, and no record is exported [A01]. Hypothesis, needs user evidence from the other workstream.
- I4. Native-harness-first lowers terms risk for issue turns compared with tools that reuse subscription tokens (the Director chat's Agent SDK path is not covered by this; see item 7 and Q7), but heavy parallel use on consumer plans may run into "ordinary, individual usage" limits. Hypothesis; design an API-key mode.
- I5. Being multi-vendor is a hedge against model withdrawal (F6). That is a real buyer argument for the multi-vendor cell, but GitHub Agent HQ makes the same argument with more reach.

## 8. Open questions and how to check them

| # | Question | Why it matters | How to check |
|---|---|---|---|
| Q1 | Does a different vendor's reviewer catch materially more real defects than same-vendor multi-agent review (Claude Code Review, Copilot balanced) or the Codex plugin gate? | It is the core of Antra's remaining claim | Pre-registered run on 20 to 40 PRs with seeded and historical defects: Antra cross-review vs Claude Code Review vs Copilot review vs `/codex:review`. Measure defects caught, false positives, and cost per review. Antra has no review-only mode (every execution starts with an assignee turn) [A01], so either (a) give the assignee the historical patch to apply unchanged and score only the reviewer turn, noting contamination, or (b) add a review-only start as a small engineering item first. Compare cost in tokens per review turn; Codex turns record tokens but no cost, so convert with list prices and label the result Estimated |
| Q2 | Will anyone pay for a local, cross-vendor acceptance record when GitHub and Anthropic offer policy gates in the cloud? | Decides product vs research asset | 8 to 10 interviews with engineering managers or compliance leads (coordinate with the users workstream); check whether Claude Approvals plus GitHub audit already satisfies them |
| Q3 | How long will vendors allow third-party desktop wrappers of their CLIs on subscription auth at multi-session volume? | Platform risk to Antra's core runtime | Ask Anthropic and OpenAI sales in writing; watch the legal-and-compliance and plan-usage pages monthly; build API-key fallback |
| Q4 | Does GitHub Agent HQ run Claude and Codex in their own harnesses, and can a third-party agent be assigned as reviewer of another agent's PR? | If yes, GitHub already offers Antra's loop at platform scale | Partly answered: GitHub's launch post says you can "assign agents to existing pull requests to request changes or further analysis" [S22]. Read current Agent HQ docs; trial on a Pro+ account to check whether that covers reviewing another agent's PR and which harness runs |
| Q5 | What does a Claude Code Review cost per PR today, and what do Copilot review and Codex review cost on the same PRs? | Baseline for Antra's cost-per-accepted-change claim | Small paid pilot with spend caps; read the analytics "Avg $/run" |
| Q6 | Where is Augment Intent heading (Verify gate, BYOA, adoption)? | Nearest feature competitor | Hands-on trial; watch its changelog |
| Q7 | Does Anthropic confirm in writing that (a) a desktop app launching each user's own unmodified `claude -p` on their subscription sign-in, at multi-session volume, is permitted, and whether Antra must accept the Commercial Terms; and (b) the Director chat's `claude-agent-acp` / Agent SDK path on subscription sign-in is permitted, or must use API keys? | The terms steer Agent SDK products to API keys, and Antra's code marks the adapter's legal confirmation as open [S53, A01] | Founder asks Anthropic in writing (the legal page points to sales for authentication questions); until answered, treat (b) as unconfirmed and scope an API-key option for chat |

## 9. Source list

Full rows with claim, publisher, date and label are in `sources.csv`. URLs:

- S01 https://claude.com/pricing
- S02 https://code.claude.com/docs/en/code-review.md ; https://code.claude.com/docs/en/claude-ship.md
- S03 https://code.claude.com/docs/en/code-review-costs.md
- S04 https://code.claude.com/docs/en/approvals.md
- S05 https://code.claude.com/docs/en/agent-teams.md
- S06 https://constellationr.com/insights/news/anthropics-claude-code-revenue-doubled-jan-1
- S07 https://learn.chatgpt.com/docs/pricing
- S08 https://thenextweb.com/news/spacex-cursor-acquisition-official-60-billion
- S09 https://grok.com/pricing
- S10 https://thenewstack.io/spacex-cursor-grok-build/
- S11 https://letsdatascience.com/blog/cursor-is-now-grok-build-openai-models-on-a-countdown
- S12 https://cursor.com/blog/may-2026-bugbot-changes
- S13 https://cursor.com/docs/account/pricing.md
- S14 https://code.claude.com/docs/en/agent-view.md
- S15 https://learn.chatgpt.com/docs/third-party/github.md
- S16 https://constellationr.com/insights/news/openai-touts-broadening-codex-usage-5-million-weekly-active-users
- S17 https://openai.com/index/introducing-the-codex-app/
- S18 https://docs.github.com/en/copilot/concepts/agents/github-copilot-app
- S19 https://docs.github.com/en/copilot/get-started/plans
- S20 https://blog.github.com/news-insights/company-news/github-copilot-is-moving-to-usage-based-billing/
- S21 https://github.blog/changelog/2026-11-06-copilot-code-review-api-management-and-review-overview-updates
- S22 https://blog.github.com/news-insights/company-news/pick-your-agent-use-claude-and-codex-on-agent-hq/
- S23 https://blog.github.com/changelog/2026-02-26-enterprise-ai-controls-agent-control-plane-now-generally-available/
- S25 https://docs.all-hands.dev/usage/cloud/pro-subscription
- S26 https://www.financialcontent.com/article/bizwire-2026-5-6-openhands-launches-an-agent-control-plane-to-manage-software-agents
- S27 https://cognition.com/blog/new-self-serve-plans-for-devin
- S28 https://siliconangle.com/2026/09/08/ai-coding-startup-cognition-raises-2b-at-48b-valuation-as-revenue-nears-900m/
- S29 https://verdict.co.uk/news/cognition-78bn-valuation-devin-ai
- S30 https://cursor.com/blog/cursor-3 ; https://www.cursor.com/changelog
- S31 https://mastra.ai/blog/announcing-new-capabilities-in-mastra-factory
- S32 https://zeli.app/story/50548660
- S33 https://techradar.com/pro/what-is-openclaw
- S34 https://factory.com/news/series-c
- S36 https://raw.githubusercontent.com/terragon-labs/terragon-oss/main/README.md
- S37 https://github.com/BloopAI/vibe-kanban
- S38 https://vibekanban.com/blog/shutdown
- S39 https://techcrunch.com/2026/11/04/meta-acquires-ai-coding-startup-conductor/
- S40 https://www.conductor.build/pricing
- S41 https://imbue.com/product/sculptor
- S42 https://raw.githubusercontent.com/superset-sh/superset/main/README.md
- S43 https://raw.githubusercontent.com/generalaction/emdash/main/README.md
- S45 https://coderabbit.ai/blog/coderabbit-100-million-arr
- S46 https://app.dealroom.co/news/feed/coderabbit-raises-143m-to-manage-ai-code-explosion-with-new-governance-platform
- S47 https://www.usagepricing.com/blueprint/activity/greptile-2026-10-23-pro-seat-fee-dropped
- S48 https://techcrunch.com/2025/12/19/cursor-continues-acquisition-spree-with-graphite-deal (search result title only; not fetched)
- S49 https://www.warp.dev/newsroom/2026/2/10/warp-launches-oz-the-orchestration-platform-for-cloud-coding-agents
- S50 https://raw.githubusercontent.com/openai/codex-plugin-cc/HEAD/README.md
- S51 https://www.augmentcode.com/tools/intent-vs-conductor-macos-agent-orchestrators
- S52 https://futurumgroup.com/?p=92609
- S53 https://code.claude.com/docs/en/legal-and-compliance.md
- S54 https://jules.google/docs/usage-limits/
- S55 https://kiro.dev/blog/pricing-plans-are-live/
- S56 https://ampcode.com/docs/pricing
- S57 https://support.claude.com/en/articles/15036540-use-the-agent-sdk-with-your-claude-plan
- A01 Antra code, `anvh2/agentic-engineering` master `51554ae5` (read-only checkout; file references in `sources.csv`)

(S24, S35 and S44 are unused ids.)

## Limits

- Feature claims come from vendor docs and posts as of the fetch date. Several fetches were stored copies, with the dates recorded in the CSV.
- No product was used hands-on.
- Revenue and user figures are company-reported, often relayed by press.
- "None found" means not found in these sources, not proven absent.
- Prices change monthly, and several are unverified (listed in §2).
