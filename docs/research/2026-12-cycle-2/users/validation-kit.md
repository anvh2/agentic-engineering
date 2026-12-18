# Validation kit: interviews, survey, recruiting and decision thresholds (Phase 3)

- Written 2026-12-15. Builds on `evidence-review.md` (C-NN claims) and `user-segments.md` (SEG-A to SEG-G).
- Purpose: close the evidence gaps that secondary research cannot close: real behaviour of target users, felt pain, willingness to pay (WTP), and whether Antra's specific answer (independent reviewer + human acceptance + evidence record) changes what they do.
- Nothing here has been sent. Any outreach, public post or survey link goes out only on the founder's approval; posts in communities are public posts.

## 1. Hypotheses, ranked

| ID | Hypothesis | Segment | Why it matters | Current evidence | First test |
|---|---|---|---|---|---|
| **H1** (problem) | Developers who run two or more coding agents spend a large and growing share of their agent time verifying output, and at least weekly they want or build a second, independent check (another model, a script, a colleague) before trusting a non-trivial change. | SEG-A | If false, Antra solves a problem the early adopter does not feel. | Strong in surveys and expert blogs (C-15, C-18, C-20, C-26); no interviews | Interviews (behaviour questions) + survey Q5-Q8 |
| **H2** (solution value) | An independent reviewer agent from another vendor (Antra enforces a different agent; the different vendor is set by configuration) plus Antra's execution view (diff, verdict, observed commands, usage, Claude cost) lets the user decide faster and catches defects they would otherwise merge, enough that they would move that work into Antra rather than a DIY hook or plugin. | SEG-A, SEG-G | Separates Antra from free substitutes (C-26). | Mechanism plausible (C-24); no catch-rate or time data (gap 2). An enforced review loop already exists in OpenAI's Codex plugin (optional gate, U-S34), so the test must be about the human acceptance step and the per-change record, not the loop | Shadow trial on users' own issues (section 6) |
| **H3** (cost and WTP) | Target users accept Antra's added plan usage and would pay a separate fee on top of their Claude/Codex plans. Thresholds below. | SEG-A, SEG-G | BYO users' binding cost is plan limits (C-40); in F-006's small test Antra Claude/Claude used 1.45-1.81x the reported cost (2.2-2.5x the requests) of native Claude, on 3 tasks, one run each, older commit; not measured on plan limits or cross-vendor. | WTP unknown; limit pain documented (U-S31, U-S10) | Survey Q11-Q14 (Van Westendorp) + design-partner offer |
| H4 (accountability pull) | Clients of contractors and agencies ask for, or would value, a per-change record of AI authorship, independent review and human acceptance. | SEG-G, SEG-E | Turns the evidence record into a deliverable. | Only legal/analyst commentary and one press story (U-S39, U-S40, U-S42) | 5 VN agency + 8 contractor interviews |
| H5 (form factor) | A local macOS desktop app is acceptable to the early adopter compared with terminal- or IDE-native flows. | SEG-A | Form constraint (C-07; gap 5). | None | Interview Part E + self-reported use at day 7 and day 14 after the trial |
| H6 (positioning) | Users do not see "a writer plus an independent reviewer" as the multi-agent complexity they say they avoid (C-03). | SEG-A | Positioning and messaging. | None | Interview Part D card sort |

The three to run first: **H1, H2, H3**.

## 2. Interview guide (30-40 minutes, semi-structured)

Principles: ask about specific past events, not opinions about the future; do not describe Antra until Part E; never ask "would you use..." before the past-behaviour sections; let silences run; record only with consent.

### Part A. Consent and context (3 min)
1. Confirm consent to take notes (and to record, if they agree). Explain that notes are anonymised and not shared outside the lab.
2. "What do you work on, and what is your role?" (Capture: company size or freelance, years of experience, OS.)

### Part B. The last time (10 min). Anchor on one real task.
3. "Think of the last non-trivial change you gave to a coding agent. Walk me through it from the moment you decided to hand it off."
4. "Which tool or tools did you use? Why those?"
5. "What did you do when the agent said it was done? What did you look at first?"
6. "How long did checking it take compared with the agent's run?" (Get minutes, not adjectives.)
7. "Did anything get past you, or nearly? What happened?" (Probe: found by whom, when, cost.)
8. "Did anything other than you check that change: another model, a script, tests, a teammate? How did you set that up?" (If yes: when did you last change that setup, and why?)

### Part C. Pattern and cost (8 min)
9. "In the last two weeks, roughly how many agent-made changes did you accept? How many did you throw away or redo?"
10. "Have you hit a plan or usage limit in the last month? What did you do then?"
11. "What do you currently pay for AI coding tools each month, and who pays?" (Personal vs company; plans held at the same time.)
12. "If you stopped checking agent output tomorrow, what would break first?"

### Part D. Mental model (5 min)
13. Card sort (read aloud or show): "single agent", "agent plus reviewer agent", "several agents in parallel", "a team of agents with a lead". "Which of these describes what you do today? Which feel like more complexity than they're worth?" (Tests H6.)
14. "When an agent-made change causes a problem later, who is responsible?" (Compare with C-46.)

### Part E. Concept reaction (6 min). Only now describe Antra in two neutral sentences.
15. "Antra is a Mac app where you write an issue, one agent (Claude or Codex) implements it, a different agent reviews it, and nothing goes further until you accept; it can end at a draft PR and records what ran and, for Claude, an estimate of what it cost." Then: "What, if anything, would this replace in what you described?"
16. "What would make you stop using it after a week?" (Probe limits, speed, desktop app, trust.)
17. "Would you be willing to run it on two or three of your real issues with us watching the results next week?" (Behavioural commitment; record yes/no and any conditions.)
18. "Who else do you know who works like you?" (Referral.)

### Part F. Close (1 min)
19. Thank, confirm incentive, confirm anonymisation.

### Segment variants (swap or add)

| Segment | Replace or add |
|---|---|
| SEG-B Solo founders | Before Q3 ask: "What took most of your time last week?" (do not prompt engineering). Add to Part C: "When did you last wish someone had checked a technical decision before you shipped it?" |
| SEG-C TL / Staff / EM | Q3 becomes "the last AI-heavy PR someone else asked you to review". Add: "How many PRs waited on you last week? What did you do to cope?"; "What do you report upward about AI impact, and from what data?" |
| SEG-D Startup CTO | Add: "How do you control AI spend per engineer today?"; "Has a usage cap stopped work? What did it cost?" |
| SEG-E Agency / outsourcing (incl. VN) | Add: "Do any clients restrict or ask about AI use? Show me the clause or the email, if you can." "What do you hand a client to prove a change was reviewed?" "How are you priced on that client: hours or outcomes?" (Tests H4.) Conduct in Vietnamese where preferred. |
| SEG-G Contractors | Add: "Has a client ever asked how you used AI, or who reviewed your code? What did you say?" "Do you work in the client's repo or your own?" |
| SEG-F Enterprise | Add: "Which tools are approved for AI coding? Who approves new ones and how long does it take?" "Are personal subscriptions allowed on company code?" |

### Interview coding scheme (after each call)
Tag each interview with: verification minutes per change (number); DIY second check (yes/no; type); defects escaped in last month (count); hit limits last month (yes/no); monthly spend and payer; card-sort choice; trial commitment (yes/no); client evidence ask (yes/no/NA). These are the inputs to the thresholds in section 5.

## 3. Survey (14 questions, about 6 minutes)

Use a neutral title ("How developers check AI-written code") and do not name Antra before Q11. Randomise option order where marked (R).

**Screening**
- S1. In the last 30 days, how often did you use an AI coding agent that edits files or runs commands (not only autocomplete or chat)? Daily / weekly / less than weekly / never. *(Never or less than weekly: end, thank.)*
- S2. Which best describes your work? Employee at a company of 1-20 / 21-500 / 501-5,000 / 5,000+ engineers' company size; freelancer or contractor; agency or outsourcing firm; founder of my own product; student; other.
- S3. Which coding agents have you used in the last 30 days? (multi-select, R) Claude Code; Codex (CLI, app or cloud); Cursor agent; GitHub Copilot agent; Gemini CLI; other; none. *(Attention check option: "Retrofit Agent 9" (fictional): selecting it flags the response.)*
- S4. Main OS for coding: macOS / Windows / Linux / other.

**Behaviour and pain**
5. For your last agent-made change of more than ~50 lines, roughly how many minutes did you spend checking it before accepting or rejecting? 0-2 / 3-10 / 11-30 / 31-60 / 60+ / I didn't check it.
6. In the last month, how many agent-made changes that you accepted later needed a fix? 0 / 1-2 / 3-5 / 6+ / don't know.
7. Does anything other than you check agent output before you accept it? (multi-select, R) Tests/CI; a second AI model I run myself; an AI review bot on the PR; the same agent re-checking its own work; a teammate; nothing else.
8. Rank the three biggest problems in your agent workflow (R): reviewing output takes too long; output is almost right but not quite; hitting plan or usage limits; agent loses context; cost; not knowing which result to trust; coordinating several agents; proving to others what was checked; none of these.
9. In the last month, did you hit a usage or plan limit that stopped your work? Yes, more than once / once / no.
10. What do you pay per month for AI coding tools in total, and who pays? Ranges: $0 / 1-20 / 21-100 / 101-200 / 201-500 / 500+; payer: me / employer / client / split.

**Concept and WTP** (show the two-sentence description from interview Q15)
11. At what monthly price, on top of your existing AI subscriptions, would this be so expensive that you would not consider it? (open numeric, USD)
12. At what price would it be expensive, but you would still consider it? (open numeric)
13. At what price would it be a bargain? And at what price so cheap you'd doubt it works? (two open numerics)
14. If it used more of your plan than one agent alone (about 1.5-2x in a small test), would that be: a dealbreaker / acceptable if it catches real problems / no concern. And: "Leave your email if you want to try it on real issues" (optional; consent text; stored separately from answers).

Q11-Q13 together form the Van Westendorp price sensitivity meter (too expensive, expensive, bargain, too cheap). For respondents in Viet Nam, also show local-currency anchors and analyse separately.

## 4. Recruiting

| Segment | Channels (public posts require founder approval) | Incentive | Target |
|---|---|---|---|
| SEG-A | Authors of public posts and repositories that wire one coding agent to review another (found via GitHub and blog search; contact through their published channels); Hacker News "Ask HN"/"Show HN"; Reddit communities for Claude and coding agents; X/Bluesky developers posting about Claude Code and Codex; founder's network | $50-75 gift card or 3 months free | 12-15 interviews |
| SEG-G | Freelance developer communities and marketplaces' forums; Indie Hackers; Stack Overflow 2026 shows the group is growing (U-S07); referrals from SEG-A (Q18) | $50 | 8 interviews |
| SEG-C | LeadDev and engineering-management communities; staff+ engineers reached through SEG-A referrals; founder's network | $75-100 or donation | 6 interviews |
| SEG-B | Indie Hackers; build-in-public posters | $40 | 5 interviews |
| SEG-E (Viet Nam) | Founder's network of Ho Chi Minh City and Hanoi agencies; local developer meetups and community groups; outsourcing firms' engineering leads | Coffee or meal; report of results | 5 interviews |
| Survey | Same channels plus newsletter sponsors if budget allows | Draw for 5 x $100 | 150 qualified (S1 daily/weekly); at least 60 SEG-A (2+ agents in S3) |

Bias controls: recruit SEG-A not only from cross-review authors (they already believe H1); at least half from general agent-user channels. Track source per participant and report results by source.

## 5. Decision thresholds (set before data collection)

Every measure below can be captured today by the founder with no change to Antra (code at master `51554ae5`). Where Antra does not record something (share of plan limit used, whether the user agrees a finding is real, an explicit "reject", any usage after the trial), the measure comes from a researcher form, a diary or a check-in instead. Product changes that would make these measures automatic are listed separately in section 6.4, for the founder to decide on.

| Hypothesis | Confirm if | Kill or pivot if | Evidence source | How each measure is captured (no product change) |
|---|---|---|---|---|
| **H1** | In >= 9 of 15 SEG-A interviews, verification is a top-2 pain AND the last change took >= 10 min to check; AND >= 40% of SEG-A survey respondents select a second model, AI bot or teammate in Q7 or rank "reviewing takes too long" or "which result to trust" in Q8's top 3 | <= 4 of 15 name verification as top-2 pain, or median check time < 3 min | Interviews Q5-Q8, Q12; survey Q5, Q7, Q8 | Interview notes coded with the scheme in section 2; survey export |
| **H2** | In the shadow trial (section 6), the cross-vendor reviewer raises at least one finding the participant rates as real in >= 30% of non-trivial issues, AND it raises more participant-rated real findings than the same-vendor reviewer arm where both arms ran, AND checking time is lower with the execution view than with the diff alone for >= 5 of 8 participants, AND >= 3 of 8 report running Antra on a further issue on their own within two weeks | Cross-vendor reviewer's findings rated real in < 10% of issues, or no difference from the same-vendor arm, or 0-1 of 8 report further use | Antra's recorded review messages; researcher rating form; diary; day-14 check-in | Findings: founder reads each `REVIEW` message (verdict and text) for the issue and lists the findings by hand. "Real": participant rates each listed finding (real / not real / unsure) on a researcher form that hides which reviewer raised it. Checking time: self-timed in the diary, or timed by the founder during a screen-share session. Further use: self-report at the day-14 check-in, optionally confirmed by the participant running the issue-count query in 6.3 and sharing the number |
| **H3** | Van Westendorp acceptable range (point of marginal cheapness to point of marginal expensiveness) includes >= $15/month for SEG-A; AND < 40% of SEG-A pick "dealbreaker" in Q14; AND >= 3 design partners accept a paid or pre-paid offer | Acceptable range tops out below $8/month, or >= 60% pick "dealbreaker" in Q14 (then request reduction becomes the gating roadmap item before any launch) | Survey Q11-Q14; offer acceptance; trial cost per issue | Survey export; written offer replies. Trial cost per issue: tokens per turn and Claude cost estimate from Antra's local database (6.3); Codex turns record tokens but no cost, so convert at list prices and label Estimated. Plan usage: participant reads the usage or limit display their CLI or account page shows, before and after each issue, and writes both readings in the diary (approximate; other use in the same window confounds it) |
| H4 | >= 3 of 8 contractors or >= 2 of 5 agencies describe a real client request (email, clause, call) about AI use or review evidence in the last 6 months | 0-1 across both groups | Interviews (SEG-E/G variants) | Interview notes; participant shows the clause or email where willing |
| H5 | >= 60% of trial participants report still using Antra in week 2; desktop form not among top-2 stop reasons | Desktop form is the top stop reason for >= 50% | Day-7 and day-14 check-ins; Q16 | Self-report at short check-ins (message or 10-minute call). Antra sends nothing off the machine, so there is no telemetry; a participant may optionally run the issue-count query in 6.3 and share the number |
| H6 | >= 60% place "agent plus reviewer agent" outside the "too complex" group | >= 50% call it too complex | Interview Q13 | Interview notes |

Survey sample guidance: with 60 SEG-A respondents, a 40% observed share has a margin of error of roughly +/-12 percentage points at 95% confidence; treat results near a threshold as inconclusive and rely on interviews and trial behaviour.

## 6. Shadow trial (tests H2, H5, and H3's cost question)

### 6.1 Design

- 8 SEG-A or SEG-G participants who said yes at Q17; each brings 3 real, non-trivial issues from a repository they control.
- Before starting, define "non-trivial" (more than ~50 changed lines or touching auth, data, money or migrations, consistent with practitioner gating in U-S33).
- Where to run: on the founder's machine with the participant's repository (preferred, since the founder can then query Antra's local database directly), or on the participant's machine with a screen-share session per issue. The participant chooses; the code stays theirs and they can withdraw it.
- Reviewer arms (comparison, so catches can be attributed to cross-vendor review): where budget allows, run each issue twice, once with a reviewer from the other vendor (for example Claude assignee, Codex reviewer) and once with a same-vendor reviewer (a second Claude agent as reviewer when the assignee is Claude). Alternate which arm runs first across issues and participants. Antra can do this today by assigning a different reviewer agent; it enforces only that the reviewer differs from the assignee. Limitation: the two arms review different assignee outputs, and one run per arm is noisy (U-S29: ~2x run-to-run variance), so report per-arm counts and ranges, not a single catch rate.
- Checking-time arms: the same person cannot check the same change twice without learning, so alternate issues between "diff only" and "Antra's execution view (diff, verdict, observed commands, usage, Claude cost)", in the order ABA for half the participants and BAB for the other half.
- Report as a lab finding with the same honesty rules as F-006: report ranges, not single numbers.

### 6.2 What is recorded per issue and how

| Measure | Source | How captured today |
|---|---|---|
| Turns, verdicts, review rounds | Antra's local SQLite database | Founder query (6.3): turns per execution; `REVIEW` messages with verdict `APPROVED` or `CHANGES_REQUESTED` |
| Reviewer findings | Antra's recorded `REVIEW` messages | Founder reads each review message and tallies findings by hand into the rating form |
| Findings rated real | Participant | Researcher rating form, reviewer identity hidden; real / not real / unsure |
| Commands the agents ran | Antra's recorded `COMMAND` observations | Founder query (6.3). Codex commands may be marked partial or unavailable; record that as is |
| Tokens and requests | Antra's local databases | Tokens per turn from SQLite `usage`; requests per attempt by counting per-request rows in the DuckDB trace database (6.3) |
| Cost | Antra's local SQLite `usage` | Claude turns: the CLI's own estimate (`cost_kind` ESTIMATED). Codex turns: no cost recorded (UNKNOWN); founder converts tokens at list prices and labels the result Estimated |
| Plan usage | Participant | Diary: the usage or limit reading their CLI or account page shows, before and after each issue. Approximate |
| Checking time | Participant or founder | Self-timed in the diary, or timed by the founder during the screen-share |
| Outcome | Antra's local SQLite database plus diary | Accepted: the issue has an execution with `accepted_at` set. Not accepted: no execution of the issue was accepted by trial end (stopped, restarted, cancelled, or left in review), with the participant's reason from the diary. Antra has no explicit reject action, so "rejected" means not accepted within the trial |
| Further use and retention | Participant | Day-7 and day-14 check-ins (self-report); optional issue-count query run by the participant |

The diary is a one-page form per issue: start and end time of checking, which arm, usage readings before and after, decision and reason, anything that surprised them.

### 6.3 Local queries the founder runs (read-only)

On macOS, Antra keeps its data in `~/Library/Application Support/agentic-engineering/v2/`: `collaboration.sqlite` (issues, executions, turns, events, messages, usage) and `observability.duckdb` (traces with one `usage` row per provider request). Quit Antra and query a copy, so the app's own files are never touched. On a participant's machine, the participant runs the same queries and shares only the numeric output after reading it; no repository content or prompts leave their machine. Table and column names are from the schema at master `51554ae5` (migration 057 and DuckDB migration 001); re-check them if the app is upgraded during the trial.

```sql
-- SQLite: per issue, executions, acceptance, turns, review verdicts
SELECT i.key, e.id AS execution, e.phase, e.accepted_at,
  (SELECT count(*) FROM execution_turns t JOIN execution_attempts a ON a.id = t.attempt_id
     WHERE a.execution_id = e.id) AS turns,
  (SELECT group_concat(m.verdict, ',') FROM messages m
     WHERE m.execution_id = e.id AND m.type = 'REVIEW') AS verdicts
FROM issues i JOIN executions e ON e.issue_id = i.id ORDER BY i.key, e.id;

-- SQLite: review text, for the manual findings tally
SELECT e.issue_id, m.id, m.sender, m.verdict, m.content
FROM messages m JOIN executions e ON e.id = m.execution_id
WHERE m.type = 'REVIEW' ORDER BY e.issue_id, m.id;

-- SQLite: tokens and cost per execution and harness
SELECT a.execution_id, u.harness, sum(u.uncached_input) AS uncached_in, sum(u.cache_read) AS cache_read,
  sum(u.cache_write) AS cache_write, sum(u.output) AS output,
  sum(u.cost_micro_usd) / 1e6 AS cost_usd, group_concat(DISTINCT u.cost_kind) AS cost_kind
FROM usage u JOIN execution_turns t ON t.id = u.turn_id JOIN execution_attempts a ON a.id = t.attempt_id
GROUP BY a.execution_id, u.harness;

-- SQLite: issues created since a date (optional further-use check)
SELECT count(*) FROM issues WHERE created_at >= '2027-01-15';

-- DuckDB: requests per attempt (one usage row per provider request)
SELECT t.issue_id, t.attempt_id, u.harness, count(*) AS requests
FROM traces t JOIN usage u ON u.trace_id = t.id
GROUP BY t.issue_id, t.attempt_id, u.harness ORDER BY t.issue_id;
```

North Star proxy (from the engineering review of the strategy; tested on the migration-057 schema with synthetic rows only, not on a real Antra database). Timestamps are stored as Go text, so they are cut to 19 characters before date arithmetic. An acceptance counts as trusted when a different agent approved it and the issue was not moved DONE→TODO within 14 days; weeks younger than 14 days are provisional. A reopen is not always a defect, and defects found after merge are invisible unless the user reopens the issue.

```sql
WITH accepted AS (
  SELECT e.id AS execution_id, e.issue_id, substr(e.accepted_at, 1, 19) AS accepted_at,
         a.harness AS developer_harness, r.harness AS reviewer_harness
  FROM executions e
  JOIN execution_participants a ON a.execution_id = e.id AND a.duty = 'ASSIGNEE'
  JOIN execution_participants r ON r.execution_id = e.id AND r.duty = 'REVIEWER'
  WHERE e.phase = 'ACCEPTED' AND e.accepted_at IS NOT NULL AND a.agent_id <> r.agent_id
    AND EXISTS (SELECT 1 FROM messages m WHERE m.execution_id = e.id AND m.type = 'REVIEW' AND m.verdict = 'APPROVED')
),
scored AS (
  SELECT ac.*, strftime('%Y-W%W', ac.accepted_at) AS week,
         (julianday('now') - julianday(ac.accepted_at)) >= 14 AS matured,
         EXISTS (SELECT 1 FROM issue_activities ia WHERE ia.issue_id = ac.issue_id AND ia.kind = 'STATUS_CHANGED'
                 AND json_extract(ia.metadata, '$.from') = 'DONE' AND json_extract(ia.metadata, '$.to') = 'TODO'
                 AND substr(ia.created_at, 1, 19) >= ac.accepted_at
                 AND julianday(substr(ia.created_at, 1, 19)) <= julianday(ac.accepted_at) + 14) AS reopened
  FROM accepted ac
)
SELECT week, count(*) AS accepted, sum(reopened) AS reopened_14d, sum(matured AND NOT reopened) AS trusted_final,
       sum(NOT matured AND NOT reopened) AS trusted_provisional, sum(developer_harness <> reviewer_harness) AS cross_vendor,
       sum(developer_harness <> reviewer_harness AND matured AND NOT reopened) AS trusted_final_cross_vendor
FROM scored GROUP BY week ORDER BY week;
```

Run it on a copy with `sqlite3 -readonly`.

Commands run are in `execution_events.payload` as JSON observations with `kind` `COMMAND`; the founder can read them per turn with SQLite's JSON functions or from the execution view during the screen-share. The date in the further-use query is a placeholder for the trial end date.

### 6.4 Instrumentation Antra would need (optional product work, founder decides)

None of this is required to run the kit above. Each item would replace a manual or self-reported measure with a recorded one.

| Item | Replaces | Note |
|---|---|---|
| Per-issue export (verdicts, findings, commands, usage, cost, decision) the user can review and share | Founder running SQL on a copy, or the participant sharing query output | Also the "record a contractor can hand to a client" in `user-segments.md` (SEG-E, SEG-G) |
| A way for the Director to mark each review finding as real or not | Researcher rating form | Would let catch rates be computed per reviewer and vendor |
| An explicit reject action with a reason | "Not accepted within the trial" plus the diary reason | Today the Director can stop, restart, comment or override, but not reject |
| Plan usage or share of plan limit per issue | Diary readings before and after | Today Antra detects only a limit-hit error |
| Cost estimate for Codex turns | Manual list-price conversion | Codex turns record tokens but no cost (`UNKNOWN`) |
| Automatic comparison of the reviewer's claims with observed commands | Founder reading both | Both are shown today; the reviewer's verification is free text |
| Review-only start (review an existing patch without an assignee turn) | Running the assignee to apply a historical patch | Needed for the benchmark in market Q1 |
| Opt-in, local-first usage summary the user can send | Day-7 and day-14 self-report | Antra sends nothing off the machine today; any telemetry needs consent and a privacy note |

## 7. Ethics and data handling

- Written or recorded verbal consent; anonymise names and companies in notes; store emails separately from survey answers; delete recordings after coding.
- Never ask participants for credentials or proprietary code in the survey; in trials, participants choose repositories and can withdraw them.
- No claims about Antra's results in recruiting posts.
- Trial data: participants share only numeric query output or diary entries they have read first; the founder deletes database copies made from a participant's repository at the end of the trial.
