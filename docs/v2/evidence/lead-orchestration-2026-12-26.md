# Lead orchestration: overnight mission evidence (2026-12-25 to 2026-12-26)

Plan AEP-PLAN-2 (revisions 1 and 2, awaiting Owner approval). Audit AEP-DESIGN-1. Code: `proto/lead-orchestration`, from `2de58621` (the base of `hardening/m1-alpha3`). Status words: **PASS** (ran, with evidence), **FAIL**, **NOT RUN**.

## Evidence classes

| Class | What ran |
|---|---|
| Unit / mock | Go tests beside the code; frontend `node --test` with mocked bindings |
| Integration | Go race suites with SQLite and AgentMock (`tests/cli`, `tests/execution`) |
| Rendered UI | `wails dev` from the prototype on an isolated data directory, driven by headless Chrome over the DevTools protocol (no browser extension was available) |
| Authenticated native E2E | The same isolated instance; real Claude Code (Lead, developers, reviewers) and Codex agents on the Owner's subscription; a scratch repository |

## Isolation

- The Owner's Antra (built from the canonical checkout, PID 34220, running since 23:47) and its database were never written. The QA database is a read-only `sqlite3 .backup` copy in `/tmp/antra-qa/data`. In the copy, active executions were marked stopped so the copy could never touch a live worktree, and AEP-PLAN-1 was stopped.
- The E2E used a scratch repository, `/tmp/antra-lab/shop` (Go HTTP service, baseline `e509f2c`), linked to a seeded project `LAB` in the copy only. The ACP adapters were copied into the QA data directory.
- Nothing was pushed. No account was switched. No native permission was approved automatically.

## Real E2E: the Owner story on LAB-PLAN-1

| Step | Result | Evidence |
|---|---|---|
| Owner asks Alex for per-client rate limiting | PASS | Conversation 93 |
| Alex investigates the repo, knowledge and CLI, then writes a plan with three chained issues and cross-harness reviewers | PASS ($0.28, 100k in / 6.3k out) | LAB-PLAN-1 r1; `11-e2e-plan-card.png` |
| Owner approves on the card; kickoff turn | PASS | `12-e2e-breaking-down.png` (card: "Breaking down") |
| Alex creates and assigns LAB-1..3 with `--plan` and `--depends-on`; the worker starts LAB-1 | PASS | Issues LAB-1..3 |
| Andrew (Claude) implements LAB-1; Matthew (Codex) approves in round 1 | PASS | Execution 77 |
| Antra writes the "reviewed" note; follow-up 1 is steered into Alex's running turn | PASS | Messages 522-523 |
| Alex integrates LAB-1 into `shop/main` (`15aa9e5`) and starts LAB-2 with `--after-review` | PASS, no Owner action | Lab git log |
| Claude 5-hour limit at about 01:35 | FAIL, then fixed | See the findings below |
| After the fixes and a restart, follow-up 3 re-delivers "LAB-2 failed"; Alex continues LAB-2; Edward approves; Alex integrates (`e171da6`) and starts LAB-3 | PASS | Messages 532-540 |
| Andrew implements LAB-3; Matthew approves; Alex integrates (`2b30ba9`) and runs end-to-end QA on a binary built from main | PASS | `15-e2e-lead-handoff.png` |
| The card shows "Awaiting your acceptance · 3 ready to accept"; the status bar shows "3 waiting for you" | PASS (after the fix `efb8067e`) | `16-e2e-awaiting-acceptance.png` |
| Owner acceptance of LAB-1..3 | NOT RUN (Owner's action) | |

Independent Lead verification of the lab result (not the agents' word): `gofmt -l .` empty, `go vet ./...`, `go test -race -count=1 ./...` PASS. A server built from `2b30ba9` with `-rate 1 -burst 2` answered 200, 200, 429 `Retry-After: 1`, 429 `Retry-After: 1`. A spoofed `X-Forwarded-For` was still limited. `-rate 0` was refused at startup.

Reported usage: Lead chat, five replies, $1.06 (Opus). Member executions: Claude turns $0.54; Codex reports no cost. Six automatic follow-ups out of a cap of 12.

## Findings and what was done

| ID | Finding | Evidence | Disposition |
|---|---|---|---|
| E-1 | An app restart left AEP-39 stopped (`APPLICATION_SHUTDOWN`) with its plan "running" and nobody told | `antra issue execution AEP-39`, 23:40 to 23:46 | Plan-event notes (ADR-024). On the prototype's first start Antra wrote "AEP-39 stopped" in the plan's conversation (`06-plan-event-note.png`). The Lead continued AEP-39 |
| E-2 | The kickoff text asked for a "QA" role the team lacks, so the Lead stopped its kickoff turn to ask the Owner | Decision card in conversation 93 | Fixed `5defd870` |
| E-3 | Claude's "You've hit your 5-hour limit · resets 4:50am" was not recognised as a provider limit. LAB-2's reviewer turn and AEP-39's revision turn failed and used attempts; follow-ups were not held | Messages 531, AEP-39 turn 215 | Fixed `45dc3686`: `ProviderLimited`, a chat `provider_limited` flag, the runner holds on it |
| E-4 | A follow-up that failed on the limit counted its notes as given | Message 530 → 531 | Fixed `9b203273`; verified live (follow-up 3 re-delivered the note) |
| E-5 | The Lead's own mission turn ended at about 01:35 (same quota) and nothing resumed the mission for five hours | This conversation; no app restart (PID 34220) | The model now in place: the mission conversation is a plan conversation, so notes and follow-ups carry it across turn ends |
| E-6 | Three reviewed issues read "Running · 3 active" | `14-e2e-all-reviewed.png` (local) | Fixed `efb8067e`: "Awaiting your acceptance" |
| E-7 | A Stop could race a dispatch that had read the plan running | Full race suite, `TestStopEndsTheRunningExecutionsAndStartsNothingMore` | Fixed `46796773` (one lock for dispatch and Pause/Stop); 5× `-count` PASS |
| E-8 | AEP-39's reviewer could not run socket-binding tests in the agent sandbox, and flagged it as a blocker | AEP-39 review #514 | Ran by the Lead outside the sandbox: PASS. The sandbox limit stays open (plan r2 item 4) |
| E-9 | One chat turn per harness: a message to another Claude agent failed with "harness busy" | `chat/service.go` `beginRun` | Interim `27a1a30a`: the message waits and is sent when the harness is free. Full per-conversation turns remain (plan r2 item 1) |
| E-10 | Antra has no light theme | `style.css` (`color-scheme: dark`) | Recorded; the new UI uses tokens only |

## Morning: approved plan, delegated work (2026-12-26)

The Owner approved revision 2 in chat at about 07:25; the recorded approval in Antra was still pending, so the issues are not linked to the plan.

| Issue | Developer → reviewer | Result | Reported cost | Integration |
|---|---|---|---|---|
| AEP-40 One chat turn per conversation with a global cap (R-1, ADR-026) | andrew (Claude) → matthew (Codex) | Changes requested in round 1, approved in round 2 | $2.34 | `d4441cfe`, after the Lead read the diff and checked that the ACP pool keys sessions per conversation (two same-harness sessions really run in parallel) |
| AEP-41 Agents may record a comment on a Done issue | henry (Codex) → edward (Claude) | Approved in round 1 | $0.13 | `8189030c`; the Lead fixed the import grouping |

Native check of AEP-40 on the integrated head, in the isolated instance with real Claude:
- **Concurrency.** Alex's turn ran from 01:01:58.6 to 01:02:06.4 UTC. Andrew's prompt (01:02:02.5) and reply (01:02:05.6) happened inside it. PASS.
- **Stop isolation.** Alex (1 to 4000) and Andrew (1 to 600) ran at once. StopChat on Alex's conversation at 01:03:06.9 ended Alex's turn at 243 with "Stopped. The turn was cancelled at your request.". Andrew finished all 600 at 01:03:11.1. PASS (`21-stop-isolation.png`).

Other fixes:
- The CI Secret scan flagged literal UUIDs assigned to `key` in two new tests (gitleaks generic-api-key). They are now generated (`924cc106`). Gitleaks ran locally with the CI command: no leaks.
- `models.ts` had not been regenerated after the AEP-39 merge (missing `lead`); regenerated with `wails generate` (`9dccbf50`).

## Checks on the prototype

See the handoff in the plan's conversation for the exact commands and final results of the integrated branch.
