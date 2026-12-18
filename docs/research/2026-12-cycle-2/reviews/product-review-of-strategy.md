# Product review of the strategy deliverables (cycle 2, Phase 4)

Reviewer: Product Research role (independent, skeptical cross-review). Date: 2026-12-15. Base: Antra master `51554ae5`.

Reviewed: `strategy/strategy-proposal.md`, `strategy/pdrs.md`, `executive-summary-vi.md`.
Checked against: `market/market-landscape.md` + `market/sources.csv`; `users/evidence-review.md`, `users/user-segments.md`, `users/validation-kit.md` + `users/sources.csv`; spot checks in `audit/audit-report.md`, `docs-pr/discrepancies.md` and the code at `/home/user/w/ae` (read only).

Severity: **blocking** = fix before the founder approves PDR-001/PDR-005 or reads the Vietnamese summary as final. **Should fix** = fix in this revision if cheap. **Nit** = optional. Labels in this review: **Observed** (read at the cited place), **Inference** (my reasoning).

---

## Verdict

**Approve direction, revise before decision.** Option A (acceptance and evidence layer) with C as its proof engine is the best-supported choice in the evidence, and the strategy is unusually honest about what it does not know. Figures are mostly cited correctly, with source IDs and vendor-funded labels (I found no wrong number among the 20+ headline figures; the errors are in grouping and wording, issues 5-7).

Four things must change before the founder decides:
1. The "pre-registered" kill criteria in §7 drop half of the thresholds the validation kit actually pre-registered, including the one that tests the cross-vendor claim itself and the only willingness-to-pay kill (issue 1).
2. The 30/60/90 plan departs from the kit's sample sizes and drops the interviews that are supposed to trigger Option D (issue 2).
3. The Vietnamese summary has no stop criteria, leaves out the validation-plan decision (PDR-005), and states two inferences as facts (issue 3).
4. The personas are not marked hypothetical, and one of them rests on a premise the evidence contradicts (issue 4).

The steelman (end of file) does not overturn A. It does show that the **form factor** (desktop app vs plugin/headless + GitHub check) is a separate, open decision that the strategy treats as settled. It also shows that the plan has no tripwire for the biggest risk, vendors closing the gap (issues 10-11).

---

## Issues

### Blocking

**1. Kill/pivot criteria are incomplete and do not match `validation-kit.md` §5** (strategy §7; PDR-005 asks the founder to approve them)
- Observed. The strategy's kill text covers only: H1 "≤ 4 of 15"; H2 "< 10% rated real"; H3 "≥ 60% dealbreaker". The kit's kill column also has:
  - H1: "or median check time < 3 min".
  - H2: "**or no difference from the same-vendor arm**, or 0-1 of 8 report further use". The same-vendor comparison is the only test of the cross-vendor claim, which is Antra's remaining thesis (market I2, Q1).
  - H3: "Acceptable range tops out below $8/month". This is the only WTP kill, and WTP is the lab's #1 unknown (strategy §9.1).
  - H5: "Desktop form is the top stop reason for ≥ 50%".
- Also: the strategy says "request reduction becomes the **only** roadmap item"; the kit says "the **gating** roadmap item before any launch".
- Change: replace the §7 "Kill / pivot criteria" paragraph with:
  > **Kill / pivot criteria (pre-registered in `users/validation-kit.md` §5; quoted, not changed).** H1 fails if ≤ 4 of 15 SEG-A name verification a top-2 pain, or the median check time is < 3 min. H2 fails if the cross-vendor reviewer's findings are rated real in < 10% of issues, or show no difference from the same-vendor arm, or only 0-1 of 8 participants report further use. If H1 or H2 fails, stop Option A and either move to Option C only (publish the research) or reassess the company direction. H3: if the Van Westendorp acceptable range tops out below $8/month, or ≥ 60% of SEG-A call the added usage a dealbreaker, request reduction becomes the gating roadmap item before any launch. H5: if the desktop form is the top stop reason for ≥ 50% of trial participants, test the headless/plugin surface (see Option E). *Lab proposal, not in the kit:* if H1 and H2 hold but the H3 price range tops out below $8, treat Antra as a research asset or open-source tool, not a paid product.
- Apply the same text in PDR-005 by reference.

**2. The 30/60/90 plan and outcome thresholds depart from the kit** (strategy §6 O3/O5/O7, §7; PDR-005)
- Survey: strategy "target ≥ 100 SEG-A responses"; kit §4 "150 qualified … at least 60 SEG-A". Use the kit's numbers, or state why they changed (100 SEG-A is probably unreachable in 30 days without paid panels; Inference).
- Interviews: the kit plans 6 SEG-C (TL/Staff/EM) interviews. The strategy drops them, yet §3 says "Move toward D only if the validation shows a team or client pull (H4, **SEG-C interviews**)". As written, the D trigger can never fire. Market Q2 (8-10 interviews with EMs/compliance leads) is also unscheduled.
- O3's done-evidence leaves out two of H2's four confirm conditions: "more participant-rated real findings than the same-vendor reviewer arm" and "≥ 3 of 8 report running Antra on a further issue". The trial row in §7 also never mentions the two reviewer arms or their cost (up to 8 × 3 × 2 = 48 paid executions).
- O5 ("≥ 3 design partners attach the record…") and O7 ("≥ 2 design partners ask for teammates…") are new thresholds, yet the plan says all criteria come "from the validation kit".
- Changes:
  - Day 1-30 activities: "Recruit and run 12-15 SEG-A interviews (≥ half from general agent-user channels), 8 contractor (SEG-G), 5 Vietnamese delivery-lead (SEG-E) and 6 tech-lead/EM (SEG-C) interviews (H1, H4, H5, H6). Field the survey (target 150 qualified, ≥ 60 SEG-A; kit §4)."
  - Day 31-60: "Run the shadow trial as in kit §6: 8 participants × 3 issues, each issue in a cross-vendor and a same-vendor reviewer arm where budget allows (up to 48 executions; paid, capped, founder approves)."
  - O3 evidence: the H2 confirm text verbatim from kit §5.
  - Mark O5 and O7 thresholds "(new, not in the kit; pre-register before day 61)".
  - PDR-005 "Founder inputs": "about 34 interviews (15 + 8 + 5 + 6); interview incentives about $1.6-2.2k at the kit's rates plus a $500 survey draw (reviewer's estimate); an inference cap for up to 48 trial executions."

**3. The Vietnamese summary misses decision content and states inference as fact** (`executive-summary-vi.md`)
- It answers all 7 questions under matching headings, and the English and Vietnamese agree on direction, segment, M2 and the stop list. Gaps:
  - (a) No stop criteria anywhere. The founder sees "tiêu chí dừng đặt trước" mentioned but never stated.
  - (b) §7 "Cần chốt gì" omits PDR-005: approving the plan that costs the founder's own time (~28-34 interviews) and an incentive budget. That is the decision with the biggest personal cost.
  - (c) §4 "Antra tốn hạn mức gói hơn chạy native" is stated flat, while the English says "unmeasured on plan limits".
  - (d) §4 "Họ đã tự nối Codex để review Claude bằng tay" turns two n=1 blogs into a segment-wide fact.
  - (e) §2 labels "Chạy nhiều agent song song đã thành hàng miễn phí" as **Sự thật**. The market file labels "commodity" as Inference [I01].
  - (f) "Faros AI (nhà cung cấp tự tài trợ)" and "Sonar (tự tài trợ)" read as "self-funded". The intended label is vendor-funded (a vendor with an interest in the result).
- Changes:
  - Add to §6, after the bullets:
    > **Tiêu chí dừng (đặt trước, theo `users/validation-kit.md`).** Dừng hướng A nếu ≤ 4/15 developer nhóm ưu tiên xếp việc kiểm tra code của agent vào hai nỗi đau lớn nhất, hoặc thời gian kiểm tra trung vị dưới 3 phút (H1); hoặc trong thử nghiệm 8 người, reviewer khác nhà cung cấp chỉ có phát hiện được đánh giá là thật ở dưới 10% issue, không hơn reviewer cùng nhà cung cấp, hoặc chỉ 0-1/8 người tự dùng tiếp (H2). Nếu mức giá chấp nhận được dưới 8 USD/tháng, hoặc từ 60% trở lên coi phần hạn mức dùng thêm là không chấp nhận được (H3), thì giảm request là việc phải làm xong trước khi ra mắt.
  - Add to §7: "8. **Duyệt kế hoạch kiểm chứng (PDR-005):** khoảng 30-34 buổi phỏng vấn do bạn thực hiện trong 30 ngày đầu, ngân sách quà cảm ơn khoảng 2.000 USD (ước tính), và duyệt từng bài đăng hoặc tin nhắn tuyển người."
  - (c) → "trong một thử nghiệm nhỏ (3 task, chỉ Claude, bản code cũ), Antra tốn 1,45-1,81 lần chi phí so với chạy Claude trực tiếp; chưa đo trên bản mới và chưa đo khi dùng hai nhà cung cấp."
  - (d) → "Một số người trong nhóm này đã tự nối Codex để review Claude (theo vài bài blog; chưa phỏng vấn ai)."
  - (e) → "**Chạy nhiều agent song song đã phổ biến** (sản phẩm có thật: Sự thật; 'phổ biến, gần như miễn phí' là Suy luận)." Then apply the correction from issue 5.
  - (f) → "Faros AI (do nhà cung cấp công cụ thực hiện, có lợi ích liên quan)"; same for Sonar. Change the label line to "**Bằng chứng** (số liệu bên thứ ba; ghi rõ khi nguồn do nhà cung cấp có lợi ích tài trợ)".

**4. Personas are not marked hypothetical, and one contradicts the evidence** (strategy §4)
- Observed. They are labelled "Inference from segment evidence; no interviews yet". They carry Vietnamese first names and invented success targets ("half the time from handoff to decision", "no reverted agent change in a month"), so a reader can take them for real contacts.
- Lan's premise, "clients ask whether AI was used and how it was checked", is the open hypothesis H4. `user-segments.md` SEG-G says "No direct evidence that freelancers are asked for review evidence".
- Change:
  - Retitle as "**Hypothetical personas** (Hypothesis: fictional composites with invented names, built from secondary evidence; no interviews yet; replace after the first 15 interviews)".
  - Lan: "Pain (to test, H4): may be asked by clients how AI work was checked."
  - Mark each "Success" line "(illustrative target, not evidence)".

### Should fix

**5. "Every large vendor ships" native Claude Code + Codex running; "at least five open-source apps"** (strategy §1; VI §2)
- Observed. Vendor apps run their own agent:
  - The Copilot app "does not name Claude or Codex as harnesses" (market §3.2; S18).
  - Running both CLIs as they are is done by the free OSS apps plus Conductor, Intent and Agent HQ (market §6).
- Of the cited S40-S43, Conductor (S40) is not shown to be open source. Sculptor (S41) runs Claude models and Pi, not Codex. Vibe Kanban's source is S37/S38, not in the cited range. S30 (Cursor/Grok Build Agents Window) is missing.
- Change: "Parallel agents in worktrees from a desktop app are now standard: each large vendor ships one for its own agent (Claude Code agent view, Codex app, GitHub Copilot app, Grok Build Agents Window) [S14, S17, S18, S30], and running Claude Code and Codex together, as they are, is free in at least four open-source apps (Paradev, Emdash, Vibe Kanban, now community-maintained) and in Conductor, now Meta's [S37, S38, S40, S42, S43] (products: Empirical; 'commodity': Inference, I01)." Mirror this in VI §2.

**6. U-S08 figures regrouped and stripped of caveats** (strategy §1, §2 Q2; also `user-segments.md` §4)
- "16-17% run coordinated multi-agent setups" merges two answers. The source says 17% multiple specialised and 16% coordinated, summing to 102%.
- "most developers avoid agent teams: 69% run a single agent" has the wrong base: 69% of agent users in a pulse survey whose method is not described.
- Change Q2: "they are a minority (17% run multiple specialised agents and 16% coordinated agents; shares sum to 102%, method not published; U-S08)".
- Change §1: "most agent users in a 1,100-person pulse survey run a single agent (69%) and 68% prefer predictable single-agent setups (U-S08, Survey; method not described)". Add C-03's caveat that writer + reviewer may not count as "multi-agent" (H6).

**7. Inference written as fact** (strategy §1-§4)
- Q2 "They already show the target behaviour, including wiring Codex to review Claude by hand (U-S32, U-S33)". U-S32 runs both agents but does not wire review; U-S33 is n=1. → "Some already do this by hand (U-S33, n=1; U-S34 shows a vendor plugin for it) (Community → Inference for the segment)".
- Q3 "(a) the reviewer is a different agent and, by default, a different vendor". Today a different vendor is user configuration (A01); the default is proposed in PDR-007. → "(a) a different reviewer agent, and (proposed, PDR-007) a different vendor by default".
- Q5 "Snapshot-bound acceptance … rare, already built, tested (Fact)". "Rare" is Inference (market "none found"). → "already built and tested (Fact); rare in the market (Inference, 'none found')".
- Q7 "Native-first is the compliant and expected way". Market F5/I4 and Q7: not settled in writing. → "appears to match the pattern Anthropic's terms describe for issue turns (Inference; Commercial Terms condition and Q7 open)".
- §4 value proposition "Gain: decide faster…" and "no self-review blind spot (U-S27)". These are untested (H2), and U-S27 is on summarisation, not code. Also, PDR-007 still allows same-vendor review. → prefix the block with "(Hypothesis, H2)"; change to "less self-review bias when the reviewer is another vendor (U-S27, mechanism shown on summarisation, not code)".

**8. The plan-cost evidence is one-sided and self-contradictory** (strategy §1, §2 Q2, §3 B)
- The strategy uses only F-006: requests and reported cost, Claude/Claude, 3 tasks, one run each, older commit `49ce21f`. The audit (line 69) cites Benchmark V1 at `ace7ee3`: Claude used 1.1-2.9x the developer-turn tokens of native, and "Codex used none extra".
- Q2 says "Antra spends their plan limits faster (F-006, unmeasured on plan limits)", which asserts and retracts in one breath.
- Change Q2: "Through Antra, Claude used 1.1-2.9x the developer-turn tokens (Benchmark V1, `ace7ee3`) and 1.45-1.81x the reported cost (F-006, `49ce21f`) of native Claude, one run per task, Claude/Claude only; plan-limit share and cross-vendor runs not measured (Evidence, lab)". Use the same wording in §1 and Option B, and drop "would multiply" or mark it Inference.

**9. ICP criteria are partly invented or inconsistent with the value proposition** (strategy §4)
- "8+ years experience" has no source. The nearest is U-S09's median of 11-15 years, a skewed newsletter audience.
- "Pays for Claude Code and Codex (or Max-class Claude)": a Claude-only user cannot get the cross-vendor review the positioning promises. How many hold both plans is unknown (users gap 3).
- Change:
  - "Senior, staff or lead developer (seniority threshold to set from interviews)".
  - "Pays for both a Claude plan and a Codex/ChatGPT plan (share unknown, gap 3; measure with survey S3/Q10). Claude-only users are a later, same-vendor-review segment."

**10. Competitive section skips the two closest competitors and a cheap thesis-killing check** (strategy §4, §7)
- Market §3.1 marks Augment Intent as the "**Closest shape to Antra**" (BYOA Claude Code/Codex + Verify/Critique) and Entire as overlapping "evidence of what the agent did". The differentiation paragraph names neither.
- Market Q4 (can Agent HQ assign a third-party agent to review another agent's PR, and in which harness) is "If yes, GitHub already offers Antra's loop at platform scale". It is not scheduled.
- Change:
  - Add to the differentiation paragraph: "Against Augment Intent: snapshot-bound human acceptance and a portable record (to verify hands-on, Q6). Against Entire: decision and independent verdict, not session provenance; possible integration rather than competition."
  - Add to days 1-30: "Answer market Q4 on a Copilot Pro+ trial and do a one-hour hands-on of Intent (Q6); if Q4 is 'yes, with a gate', re-run the Option A vs C decision before day 31."

**11. The biggest risk has no tripwire** (strategy §8; PDR-001)
- "Move fast on proof and landing in GitHub; stay vendor-neutral" is not a plan. OpenAI already ships a cross-vendor reviewer inside Claude Code (S50), so vendor-neutrality alone is not protection.
- Change: add to §8:
  > **Tripwire (pre-registered).** If Claude Approvals accepts a non-Claude reviewer, or Agent HQ / Copilot adds a pre-merge gate in which one vendor's agent reviews another's and the verdict is recorded, then within two weeks the lab re-scores Option A and the default response is (1) ship Antra's record as an open format or GitHub check that works alongside those gates, and (2) shift weight to Option C. Robustness note (Inference): A is cheap to be wrong about (weeks of work, reusable core, and C's evidence keeps value), but it is not robust as a business if the gap closes. The founder should approve A on that basis.

**12. The form-factor decision is treated as settled; plugin/headless and open-source are missing options** (strategy §3, §5 principle 6; PDRs)
- Principle 6 ("Land where work already lives … no one has to move their workflow into Antra") argues against a desktop app as the main surface. H5 and users gap 5 say there is no evidence users accept a desktop app for this job. Open-sourcing appears only as a clause inside Option C and as a day-90 question, with no criteria.
- Change:
  - Add "Option E: surface-agnostic acceptance engine (headless CLI + Claude Code/Codex plugin + GitHub check), desktop optional" to §3 and the comparison table, using the steelman below.
  - Add PDR-020: "Form factor is decided by H5 and the day-60 trial, not assumed; open-source decision criteria are set before day 61 (licence #132 resolved; Option C chosen or H3 range < $8)."

**13. Roadmap timing and PDR-005 contradict each other** (strategy §6 vs §7; PDR-005)
- O4 (Benchmark V1.1) is "Next (3-8 weeks)", but §7 runs V1.1 in days 1-30.
- PDR-005 is titled "Run the validation plan before building further features", yet §7 ships the acceptance summary, cross-vendor default and Codex estimate in days 31-60, before H2 is decided.
- Kit §5 says every measure "can be captured today … with no change to Antra". Shipping first also changes the thing under test and risks the trial slipping past day 60 (Inference).
- Change:
  - Move V1.1 to "Now" in the roadmap table.
  - Either run the trial on the current build per the kit and ship O3 features after H2, or retitle PDR-005 "Validate the problem before building beyond the acceptance summary" and say the trial tests the updated build.

**14. PDR format promise not met; one broken cross-reference** (`pdrs.md`; strategy §2 Q3)
- `pdrs.md` promises "Context · Decision proposed · Options · Consequences · Evidence · Reversibility" for each record. Missing:
  - Context: PDR-002, 004, 005.
  - Evidence: PDR-004, 005, 009, 011, 012, 014-019.
  - Consequences: most records.
- Strategy Q3 says "see the kill criteria in §9", but they are in §7.
- Change:
  - Add at least a one-line Evidence to each strategy and product PDR (001-009), for example PDR-004: "strategy §6; audit (accepted/reopened countable); U-S01 on why time-saved is unreliable".
  - Otherwise change the format line to "Fields shown where they apply".
  - Fix "§9" → "§7".

**15. Option B and D arguments use unsupported or unlabelled claims** (strategy §3)
- B: "Mastra Factory, Factory, Augment Intent, Devin, **all better funded**". Mastra's and Augment's funding are not in the sources. → "several with large funding (Factory $1.5B valuation, S34; Cognition $78B, S29)".
- D: "agencies face accountability pressure (U-S39, U-S40)" has no label. These are Community sources about large Vietnamese outsourcers, not agencies generally. → "(U-S39, U-S40, Community; about large outsourcers)".
- D: "discards much of the desktop runtime" is overstated. A GitHub check that receives Antra's record (O5) is the first step of D and reuses the runtime. → "a full cloud rebuild discards much of the runtime; a GitHub-check first step does not".

**16. Vietnamese language and plain wording** (`executive-summary-vi.md`)
- Readable and mostly natural. Fixes:
  - Title "Tóm tắt cho Owner" → "Tóm tắt cho nhà sáng lập".
  - "Ba lỗi High" → "Ba lỗi mức nghiêm trọng (High)".
  - "đã thành hàng miễn phí" → "đã thành tính năng phổ biến, nhiều nơi miễn phí".
  - Use one term for acceptance: the summary mixes "chấp nhận" and "nghiệm thu". Since the positioning is "bàn nghiệm thu", use "nghiệm thu" throughout ("lần nghiệm thu đầu tiên").
  - Explain or translate jargon the founder does not need in English: "delivery idempotent" → "giao PR nhiều lần không bị trùng"; "crash recovery" → "khôi phục sau sự cố"; "verdict" → "kết luận của reviewer"; "snapshot" → "đúng bản code đã được review"; "shadow" → "chỉ ghi log, không tác động".
  - Add the label **Đề xuất** to the label line and to §3 (định vị), §4, §5 and §6, which are recommendations with no label today.
  - "21 chỗ tài liệu sai so với code": `docs-pr/discrepancies.md` lists 24 numbered doc-side rows (Observed). Re-count or say "hơn 20".

### Nits

**17.** §1 "47% let the agent that wrote the code also review it" → "47% say their organisation relies on the same agent that wrote the code to review it (U-S21, Survey, Vendor-funded)".

**18.** §2 Q1 cites U-S01 for "the verification bottleneck". U-S01 shows perceived vs measured speed, not review load. Cite U-S12, U-S18 and U-S21 there, and keep U-S01 for "self-report is unreliable".

**19.** §6 North Star:
- "reopened accepted issues … (Fact, audit)": the audit does not say this. The reopen logic is in code (`app/internal/service/execution/workflow/start.go:134`). Cite the code.
- Kit §6.3 has no reopen query. Add one (issues with an accepted execution followed by a later execution).
- A 14-day "not reopened" window cannot be fully observed inside a 14-day trial; say so.
- The metric also rewards volume, which sits uneasily with principle 8. Consider pairing it with "share of accepted changes not reopened".

**20.** PDR-002 lists "SEG-G contractors first" as an option. The segments file now ranks SEG-G below SEG-C (3.60 vs 3.75) and calls its pain "the most inference-heavy". Say so in the option line, so the score order is not read as preference order.

---

## Steelman of rejected and missing options

**B. Agent organisation (strongest form).**
- The case: agent use is rising fast (59% at work, 37% daily; U-S08), and every vendor is shipping agent teams. More agent output means more to verify, so a Lead that writes well-specified issues (specified work is cheaper to review, U-S32) feeding Antra's checked loop could be *the* scaling story. #196 and #197 are already kept.
- Why A still wins: B builds supply that vendors give away free. A addresses the bottleneck that B makes worse.
- B is not the opposite of A; it is A's later market. Keep it conditional, but say in §3 that the trigger for B is "users run ≥ 3 accepted issues per day in Antra", not only an unprompted ask.

**D. Team governance (strongest form).**
- The money and the strongest pain are in teams: SEG-C pain is K1 = 5; CodeRabbit shows teams pay for review ($100M ARR, S45); governance lags adoption (U-S19, U-S20).
- Individuals, by contrast, have shown no WTP and have free DIY options. A's revenue path is the weakest in the comparison table.
- Cheapest test: D's first step is O5, a GitHub check carrying the record. It reuses the runtime, and could move to days 31-60 if H4 or the SEG-C interviews show pull.
- Verdict: A remains right for learning in the next 90 days. D is the more likely *business*, which is why the SEG-C interviews must be scheduled (issue 2).

**E (missing). Plugin/headless acceptance engine instead of a desktop app.**
- The case:
  - Users live in the terminal and IDE (no evidence for desktop, H5, gap 5).
  - The vendor pattern already exists (Codex plugin in Claude Code, S50; DIY Stop hooks, U-S33).
  - Plugin marketplaces give distribution a pre-alpha Mac app cannot get.
  - It removes the macOS ~33% cap (U-S43) and much of the extra harness overhead behind F-006.
  - A review-only start (already needed for market Q1) is the core of it.
- Against:
  - A hook inside one vendor's harness can be changed or closed by that vendor.
  - Snapshot binding and a durable record are harder, though feasible (tree hash plus a record file or GitHub check).
  - It discards the desktop UI investment.
- Verdict: do not pivot now, but make the surface a tested decision (issue 12). The acceptance engine plus record is the product, and the desktop app is one surface.

**Open-source the runtime.**
- The case: OSS is the norm (Paradev, Emdash, OpenHands, Mastra Factory), and the price anchor is a free desktop orchestrator (market §4). Reproducible benchmarks (C) are more credible with open code. Open core (free runtime, paid team/evidence layer) fits D.
- Against: Vibe Kanban shows OSS orchestration alone is not a business (S38); licence #132 must be resolved first; it is hard to reverse.
- Verdict: a credible day-90 branch, but it needs criteria (issue 12).

**Sell to Vietnamese outsourcing firms.**
- The case:
  - Founder proximity.
  - Outcome-based contracts are rising (SotaTek 30% to 65%, U-S39), and FPT's buyers want traceable approvals (U-S40, Community).
  - Contracts push audit rights (U-S42).
  - Firms buy tools per seat, and a per-change record is a natural client deliverable.
- Against:
  - Some big clients ban AI code (U-S39), and only 7% plan governance spend (U-S41).
  - Cost sensitivity is high (U-S38).
  - Antra is single-user, Mac-only, with no export (SEG-E K2 = 2).
- Verdict: the strategy's "5 discovery interviews, don't build" is right. Add what an H4 pass changes: "if H4 passes in SEG-E, move O5 (record on PR) to days 31-60 and add 3 SEG-E design partners".

**Is A robust to vendors closing the gap?** Only partly.
- It is cheap to be wrong about: weeks of work, a reusable core, and C's evidence keeps value.
- It has no moat if Anthropic or GitHub add cross-vendor gated review with a record. Market Q4 may already be half-answered by Agent HQ's "assign agents to existing pull requests" [S22].
- So the founder should approve A as a **bounded 90-day bet with a tripwire** (issue 11), not as a settled product direction.
