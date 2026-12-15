# AEP-08 Attempt 2 — Independent Audit, Remediation & Regression Acceptance

> **Historical** (last changed 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

- **Ngày:** 05/12/2026
- **Branch / PR:** `feat/v2-runtime-efficiency-observability`, PR #83. Base audit `13ba90f`.
- **Báo cáo gốc:** [AEP-08-attempt-2-report.md](AEP-08-attempt-2-report.md). Delivery evidence: PR #107 (không merge, không chỉnh sửa).
- **Commits sửa lỗi:** `622ff67`, `18b202d`, `4dd3169` (chi tiết ở mục 5).
- **Không chạy native inference.** Không chạy AEP-08 Attempt 3 hoặc AEP-07 Experiment 2. Không sửa SQLite/DuckDB, global configuration, skills, MCP hay project memory. Không retry execution lịch sử.

Mức evidence được tách riêng: **raw evidence** (owner SQLite đọc read-only, raw turn logs, Claude session transcript, DuckDB đọc read-only), **static** (đọc source, strings trong binary), **deterministic** (unit, protocol fixture, AgentMock). Không có kết luận native nào dựa trên mock.

## 1. Executive summary

Attempt 2 thất bại vì ba nguyên nhân độc lập, không phải một lỗi runtime duy nhất:

1. **Review loop (P0.1): runtime defect + benchmark design defect.** Acceptance criteria trộn artifact criteria với runtime criteria mà chỉ owner kiểm chứng được. Runtime không có cách để reviewer nói "evidence nằm ngoài quyền truy cập của tôi". Vì vậy nó (a) biến câu ghi chú của Director thành **AC-11 bắt buộc**, (b) gửi approval quay lại thêm một turn "complete verification" để đi tìm evidence không thể tiếp cận, và (c) phân loại `MISSING_EVIDENCE` là việc assignee sửa được, nên revise Markdown hai lần cho đến khi hết review rounds. Criterion tự tham chiếu "Final review verdict is APPROVED" (AC-8) là lỗi thiết kế benchmark: mỗi CHANGES_REQUESTED đều tự đánh FAILED cho nó.
2. **Cache miss đầu turn Claude (P0.2): một phần do AE.** Claude Code 2.1.59 chỉ giữ `--append-system-prompt` trong process, không ghi vào session transcript. Sau khi idle quá 5 phút, process bị evict và turn kế tiếp resume session bằng process mới **mà không có bootstrap**. Bootstrap 13.6 KB biến mất khỏi system prompt, request đầu nhỏ đi khoảng 3.6K tokens, và prefix thay đổi nên cache miss hoàn toàn. Session ID native vẫn liên tục. Miss ở turn Claude thứ ba chưa đủ evidence để xác định nguyên nhân.
3. **Execution usage thiếu Claude (P0.3): runtime chủ động loại bỏ.** Usage của persistent Claude bị drop vì scope "chưa được chứng minh". Raw logs của Attempt 2 chứng minh cả ba `result` đều bằng đúng tổng các request của chính turn đó, tức là turn-scoped. Execution aggregate đúng ra là khoảng **9.52M tokens**, không phải 8.15M.

Ngoài ra, cảnh báo `~/AGENTS.md` 143 KB là **false positive**: cả Claude 2.1.59 lẫn Codex đều không load file đó cho worktree.

Đã sửa các defect đã xác nhận bằng thay đổi tối thiểu, không xây Delivery Contracts, context manager hay caching engine. Regression acceptance gồm unit, protocol fixtures từ stream thật của Attempt 2 và AgentMock đều pass; `go test -race ./...` pass toàn bộ 38 package.

**Verdict: GO có điều kiện cho AEP-08 Attempt 3 native smoke** (mục 10). Điều kiện gồm CI xanh trên exact HEAD, owner khởi động lại app từ HEAD đó, và owner authorize native inference.

> **Sự cố cần owner biết:** trong phiên này, owner's `wails dev` (PID 30390) và app (PID 30884) đã dừng. SQLite đóng sạch lúc 15:14 (+07). Mình không chạy lệnh kill hay restart nào. Tuy nhiên `wails dev` chạy từ chính checkout này với `reloaddirs: cmd,config,db,internal`, nên các chỉnh sửa Go có thể đã kích hoạt rebuild của Wails. Mình không chứng minh được nguyên nhân và đã không kiểm tra rủi ro này trước khi sửa code. App đang **dừng**, mình không tự khởi động lại.

## 2. Independent verdict cho toàn bộ findings gốc

| ID | Finding | Verdict | Phân loại | Action |
|---|---|---|---|---|
| F-01 | Criteria không phân định verification ownership | **CONFIRMED** | Benchmark design + AE runtime | Fixed (`18b202d`) + protocol Attempt 3 |
| F-02 | Tiếp tục revise khi blocker ngoài khả năng agent | **CONFIRMED** | AE runtime (+ AC-8 do benchmark) | Fixed (`18b202d`) |
| F-03 | Không đạt 4 turns | **CONFIRMED** | Hệ quả F-01/F-02 + benchmark design | Protocol Attempt 3 |
| F-04 | Execution usage thiếu Claude | **CONFIRMED** | AE runtime (drop có chủ đích) | Fixed (`622ff67`) |
| F-05 | Session continuity chưa chứng minh | **PARTIALLY_CONFIRMED** | Session: verified; process: telemetry gap | Fixed recording (`622ff67`) |
| F-06 | Cold start ở cả 3 turn Claude | **PARTIALLY_CONFIRMED** | Turn 1: expected; turn 4: AE + native; turn 6: chưa rõ | Fixed phần AE (`622ff67`) |
| F-07 | Reviewer chạy full race suite cho Markdown | **CONFIRMED** | Benchmark design + native behavior | Protocol Attempt 3, không sửa code |
| F-08 | Deterministic tests lặp qua nhiều turns | **CONFIRMED** | Hệ quả F-02 | Fixed gián tiếp |
| F-09 | Native context tăng qua revision | **CONFIRMED** (observation) | Native behavior, không phải defect | Không sửa |
| F-10 | `~/AGENTS.md` lớn | Size **CONFIRMED**; claim "may load" **INCORRECT** | AE diagnostic sai | Fixed (`4dd3169`) |
| F-11 | Codex effective model unknown trong usage | **CONFIRMED** | AE telemetry | Fixed cho app-server (`622ff67`) |
| F-12 | Knowledge read không phản ánh trong Tracer | **CONFIRMED** | Telemetry limitation | Không sửa (ngoài M1) |
| F-13 | Verification payload vượt giới hạn | **CONFIRMED** | AE runtime (lỗi không actionable) | Fixed (`18b202d`) |
| F-14 | Knowledge document size unknown | **CONFIRMED** | Telemetry limitation | Không sửa (ngoài M1) |
| F-15 | Quota baseline không chính xác | **CONFIRMED** | Benchmark procedure | Protocol Attempt 3 |

Các claim khác của báo cáo gốc đã đối chiếu và khớp với raw evidence: duration 23m 55.6s; tổng thời gian Claude 5m 49s và Codex 17m 55s; 42 Claude requests (16+17+9); Codex totals 136,925 / 7,983,360 / 33,061 / 16,279; snapshots `93bc459`, `e9a8ec1`, `07f234f`; PR107 chỉ chứa 1 file Markdown.

Một claim **INCORRECT**: "Attempt 2 — Fresh execution". Attempt 2 là **attempt #2 của execution 15** (cùng `executionUid 2be1b58f…`, cùng objective `obj_3lcfnp6xqdjqquvy` với Attempt 1). Worktrees và AE sessions là mới, nhưng objective, message history và task là của chung.

## 3. Evidence và root causes đã xác nhận

### 3.1 P0.1 — Vì sao 7 turns thay vì 4

Nguồn evidence: SQLite `reviews.verification` (đọc read-only), `issues.acceptance_criteria`, checkpoint execution 15, và code `verification.go` / `workflow.go` tại `13ba90f`.

| Turn | Diễn biến thực tế | Cơ chế trong code |
|---|---|---|
| 2 (review) | APPROVED. AC-1..7 và AC-11 `UNVERIFIED` với command "N/A (owner-scoped …)"; AC-8..10 PASSED | `verifyCriteria` cho `passed=false`, nên rơi vào vòng follow-up `maxVerificationFollowUps=1` |
| 3 (complete verification) | Prompt follow-up ghi "the cited command was not observed to succeed … run it again now". Reviewer đi tìm DB, chạy native/E2E tests, rồi đổi sang CHANGES_REQUESTED: AC-1/2 `ENVIRONMENT_BLOCKER`, AC-3..7 và AC-11 `MISSING_EVIDENCE`, AC-8 `FAILED` | `classifyRejection`: có FAILED (AC-8) nên là defect; `MISSING_EVIDENCE` cũng là actionable. Round 1, revise |
| 4 (revise) | Developer thêm bảng test vào Markdown | Không thể tạo owner evidence |
| 5 (review) | Phát hiện defect thật (`\|` trong regex) nên CHANGES_REQUESTED. Submit đầu tiên thất bại vì vượt 4 KiB | Round 2. MCP trả `invalid argument` trần (F-13) |
| 6 (revise) | Sửa regex | |
| 7 (review) | Hết defect thật nhưng AC-3..7 và AC-11 vẫn `MISSING_EVIDENCE`, AC-8 `FAILED` | Round 3 đạt `maxRounds=3`, `IssueReviewRounds`, FAILED |

Root causes:

- **AE runtime:**
  - `criteriaOf` tách mọi dòng không rỗng thành criterion, nên câu "Runtime and telemetry criteria must be independently verified by the owner…" thành AC-11.
  - Không có blocker class cho evidence chỉ owner truy cập được. Reviewer buộc phải chọn UNVERIFIED (dẫn đến follow-up) hoặc `MISSING_EVIDENCE` (dẫn đến revise).
- **Benchmark design:**
  - Runtime criteria AC-1..7 nằm trong acceptance criteria của reviewer.
  - AC-8 tự tham chiếu verdict.
  - Artifact đầu tiên đã có absolute path (report gốc đúng ở điểm này), nên kịch bản "một revision" không xảy ra như kế hoạch: turn 2 APPROVED ngay.
- Reviewer **đã** nhận ra runtime criteria là owner-scoped ngay ở turn 2. Agent không sai; runtime không có cách ghi nhận điều đó.

### 3.2 P0.2 — Session continuity và cache

**Native session identity (verified từ raw evidence):**

| Agent | Native session | Turns | Nguồn |
|---|---|---|---|
| Andrew / Claude | `53087182-d438-4796-8825-6f969d14fd4b` | 1, 4, 6 | `system.init` và `result.session_id` cả 3 log; `sessions.native_session_id`; transcript `~/.claude/projects/…assignee-1577005499/53087182….jsonl` (3 lần enqueue) |
| Matthew / Codex | `01a244ea-89bb-7850-8b76-1f359d3e6c7a` | 2, 3, 5, 7 | `runs[].nativeSessionId`; `sessions` |

Kết quả: hai AE sessions và hai native sessions; không có fallback (mọi run có `transport=PERSISTENT`, không có `transportReason`).

**Process identity (không được ghi lại):** `Transport=PERSISTENT` được ghi cho cả process reused lẫn process mới resume session, nên không phân biệt được hai trường hợp. Evidence gián tiếp:

- Claude turn 1 kết thúc 06:35:49, turn 4 bắt đầu 06:47:00. Khoảng cách 11 phút lớn hơn `DefaultSessionIdle = 5m`, nên process đã bị idle-evict và turn 4 chạy **process mới với `--resume`**. Code `session_pool.go` / `claude_session.go` khẳng định điều này.
- Turn 6 cách turn 4 4m18s. Lẽ ra process được reuse, nhưng transcript cho thấy prompt được enqueue sau 5.9s, so với 2.3–2.5s ở hai lần khởi động process đã biết. Nhiều khả năng là process mới, nhưng **INSUFFICIENT_EVIDENCE**.

**Cache (raw per-request usage):**

| Claude turn | Request cuối turn trước | Request đầu turn | cache_read | cache_write | Cache TTL |
|---|---:|---:|---:|---:|---|
| 1 (create) | — | 19,676 | 0 | 19,673 | 1h |
| 4 (revise 1) | 27,077 | **23,476** | 0 | 23,473 | 1h |
| 6 (revise 2) | 40,252 | 40,361 | 0 | 40,358 | 1h |

- Turn 4 nhỏ hơn request cuối của turn 1 khoảng **3.6K tokens**, dù đã cộng thêm prompt revise. Bootstrap là 13,602 bytes (khoảng 3.4K tokens). Chuỗi bootstrap **không có** trong transcript Claude 2.1.59 (0 match). Code `claudeArgs` chỉ truyền `--append-system-prompt` khi tạo session mới. Kết luận: **AE defect**, bootstrap bị mất ở resume, system prompt đổi nên cache miss toàn bộ. "Bootstrap REUSED" trong Tracer là sai về mặt system prompt.
- Turn 1 sang 4 còn có thêm một thay đổi native: skill `claude-developer-platform` xuất hiện (10 thành 11 skills). Riêng thay đổi này cũng đủ phá prefix. Đây là native behavior, không phải AE.
- Turn 4 sang 6: tools và skills byte-identical, kích thước khớp (+109). Cache vẫn miss dù TTL 1h nên không phải hết hạn. **Root cause chưa xác định**: có thể do system prompt động của process mới (ví dụ thứ tự kết nối MCP thay đổi giữa hai `init`). Không suy đoán thêm.
- Evidence E4 trước đây ("appended prompt persists across resume") được đo trên **Claude 2.1.332**, không phải 2.1.59 mà AE thực sự chạy.

### 3.3 P0.3 — Usage aggregation

| Nguồn | Claude | Codex |
|---|---|---|
| Raw `result` (3 turns) | Có `usage` + `modelUsage` (sonnet + haiku) | — |
| Raw app-server | — | `thread/tokenUsage/updated` |
| SQLite `usage_records` | **0 rows** | 4 rows |
| DuckDB `usage_records` (attempt 2) | **0 rows, 0 MODEL spans** | 4 rows, model `unknown` |
| Checkpoint `runs[].usageUnverified` | `true` cả 3 | — |

- Root cause: `runner.go` đặt `outcome.Result.Usage = nil` khi `UsageUnverified`, và `claudeSession.finish` luôn đặt `UsageUnverified = true`. Giả thuyết "runtime chủ động loại trừ" của báo cáo gốc là **đúng**.
- Kiểm chứng scope: tổng các request main-thread (dedupe theo `message.id`) bằng **đúng** `result.usage` ở cả 3 turns. Ví dụ turn 1: 20 / 341,723 / 27,076. Như vậy là turn-scoped, không cumulative.
- Codex: 4 records không đơn điệu (1.73M, 1.92M, 2.52M, 1.81M), là per-turn delta. Không double-count. Reasoning (16,279) được báo riêng, không cộng vào total. SQLite và DuckDB khớp nhau.

Execution usage đúng theo raw evidence:

| Provider / model | Uncached | Cache read | Cache write | Output | Tổng |
|---|---:|---:|---:|---:|---:|
| Codex (4 turns) | 136,925 | 7,983,360 | 0 | 33,061 | 8,153,346 |
| Claude sonnet-4-6 (3 turns) | 50 | 1,218,265 | 117,161 | 17,673 | 1,353,149 |
| Claude haiku-4-5 (aux) | 10,937 | 0 | 0 | 768 | 11,705 |
| **Execution** | | | | | **9,518,200** |

Claude API-equivalent estimate là $1.798 (không phải bill). Codex không báo cost.

### 3.4 P1.1 — Context discovery

- `oversizedInstructionFiles` báo mọi `AGENTS.md`, `CLAUDE.md`, `.claude/CLAUDE.md`, `.codex/AGENTS.md` ở mọi ancestor và home, với câu "native harnesses may load it into every session".
- Claude Code 2.1.59 binary: **0** chuỗi `AGENTS.md`, 119 chuỗi `CLAUDE.md`. Claude chỉ đọc CLAUDE.md (ancestors) và `~/.claude/CLAUDE.md`.
- Codex 0.174.0: AGENTS.md có scope là thư mục chứa nó, tính từ project root xuống cwd, cộng `$CODEX_HOME/AGENTS.md`. Linked worktree là root riêng, nên `~/AGENTS.md` nằm ngoài scope.
- Số liệu `/context` của owner (Memory 1.1K, không phải ~36K) phù hợp với việc Claude không load `~/AGENTS.md`. Mức giảm 23K xuống 13K chủ yếu đến từ System tools (17.1K xuống 8.5K) và Memory. Đóng góp của cleanup `~/AGENTS.md` vào mức giảm này **không được chứng minh**, và nhiều khả năng bằng 0 với Claude. Codex initial context chưa được xác minh.

## 4. Findings bị bác bỏ, đã fixed hoặc chưa đủ evidence

- **INCORRECT:** `~/AGENTS.md` "may load into every session" (F-10, phần impact); "Attempt 2 — Fresh execution".
- **Không phải defect:** context growth (F-09); DuckDB `traces.status=RUNNING` / `ended_at NULL` khi `trace_outcomes=FAILED` (outcome append-only theo thiết kế migration 005); `ENVIRONMENT_BLOCKER` cho loopback bind (sandbox của reviewer).
- **INSUFFICIENT_EVIDENCE:**
  - Process identity thực tế của Claude turn 6 và các Codex turns.
  - Nguyên nhân cache miss ở turn 6.
  - Codex initial context.
  - Effective reasoning effort của Claude (`effortCheck=UNAVAILABLE`).
  - Quota baseline.
- **Chưa sửa (ngoài phạm vi M1):** F-12 (read qua shell của Codex không mang path, nên Tracer chỉ ghi "no read observed"); F-14 (knowledge `content_bytes` NULL cho cả 281 rows); F-11 cho đường Codex per-turn `exec` (chỉ app-server được sửa).

## 5. Implementation changes

| Commit | Nội dung |
|---|---|
| `622ff67` Keep the Claude bootstrap across resume and count turn-scoped usage | Session mang bootstrap đã lưu (`SessionInstructions`) cho mọi turn resume, và Claude áp lại vào system prompt khi một process mới resume. Codex không đổi. Persistent Claude usage được ghi khi và chỉ khi tổng request main-thread bằng `result.usage` và entry `modelUsage`; cumulative vẫn bị loại. Claude/Codex persistent ghi `ProcessReused`, run ghi `processRoute` REUSED/STARTED, Execution Log ghi route. Codex usage mang model app-server báo. Tracer có `tokenCoverage`; UI ghi rõ totals partial là cận dưới. |
| `18b202d` Leave owner-only criteria to the Director instead of revising | Criteria dạng list chỉ lấy list items; prose thành "Director notes". Thêm blocker `OWNER_VERIFICATION`: không bao giờ established, không actionable. Approval chỉ còn owner criteria thì không có follow-up và chờ Director; rejection chỉ vì owner criteria thì pause với `IssueOwnerVerification`, không tốn round, không revise. FAILED, defect hoặc missing evidence vẫn revise; criterion reviewer tự kiểm được vẫn cần evidence. Acceptance record ghi "Verified by the Director, not the reviewer: AC-…". `submit_review` báo field, size và limit khi vượt giới hạn, không echo nội dung. |
| `4dd3169` Report only instruction files a harness rule would load | Discovery theo rule của từng harness, ghi rule khớp, và nói rõ việc load không được quan sát. |

Không thay đổi: giới hạn 4 KiB, idle 5 phút, max rounds, prompt review tổng quát, global config.

## 6. Regression test results

Chạy local, darwin/arm64, Go 1.26.11 (toolchain của module), ngày 05/12/2026.

| Yêu cầu | Test | Loại | Kết quả |
|---|---|---|---|
| Reviewer APPROVED nhưng owner criteria chưa verify | `TestApprovalWithOwnerCriteriaWaitsForTheDirectorWithoutAFollowUp` | AgentMock | PASS |
| Agent báo blocker không tự giải quyết được | `TestRejectionForOwnerEvidenceOnlyPausesInsteadOfRevising` | AgentMock | PASS |
| Không lặp revision khi thiếu evidence ngoài tầm | hai test trên (runs = `implement,review`), `TestFollowUpNeverAsksForOwnerEvidence` | AgentMock + unit | PASS |
| Actionable defect vẫn revise đúng | `TestActionableDefectBesideOwnerCriteriaStillRevises`, `TestOwnerVerificationIsNeverEstablishedAndNeverActionable` | AgentMock + unit | PASS |
| Mandatory criteria không bị bypass | `TestOwnerCriteriaDoNotExcuseAnUnverifiedReviewerCriterion` | AgentMock | PASS |
| Ghi chú Director không thành criterion | `TestADirectorNoteBesideAListIsNotACriterion` (text AEP-08 nguyên văn) | unit | PASS |
| Persistent sessions giữ identity và routing | `TestPersistentTurnRecordsProcessRouteAndKeepsTheBootstrap`, `TestPersistentRunsRecordTheirProcessRoute`, `TestPersistentCodexReusesProcessAndDerivesTurnUsage`, `TestResumedTurnCarriesTheStoredSessionBootstrap` | fake process + AgentMock | PASS |
| Usage không double-count cumulative/delta | `TestPersistentClaudeUsageCountsOnlyWhenScopedToTheTurn`, `TestClaudeTurnScopeFromStream` | fake process + unit | PASS |
| Usage Claude thật của Attempt 2 | `TestAEP08Attempt2ClaudeUsageIsTurnScoped` (3 protocol fixtures, chỉ ids và counters) | protocol fixture | PASS |
| Partial provider usage hiển thị đúng | `TestTokenCoverageCountsTurnsWithUsage` (4/7 thì PARTIAL) | unit | PASS |
| Verification payload vượt giới hạn | `TestOversizedReviewNamesTheLimitWithoutEchoingContent` | MCP handler | PASS |
| Terminal failure giải phóng leases | `TestReviewRoundsExhaustedReleasesPersistentSessions` (mới, đúng terminal path của Attempt 2), `TestFreshStartAfterRejectedDeliveryReleasesPersistentSessions` | AgentMock | PASS |
| Context discovery không claim ancestor được load | `TestOversizedInstructionFilesFollowsHarnessLoadingRules`, `TestOversizedInstructionFilesIgnoresSymlinks` | unit | PASS |

Gates:

| Gate | Kết quả |
|---|---|
| `gofmt -l` (tracked Go, ngoài vendor) | sạch |
| `go vet ./...`; `-tags integration`; `-tags nativeacceptance` | pass |
| `go test -race -count=1 ./...` (sau frontend build) | pass, 38 packages |
| `npm run typecheck`, `npm run build` (`app/frontend`) | pass |
| `golangci-lint` | **không chạy được local**: binary build bằng go1.25 < go1.26.11 của module. Dựa vào CI |
| Exact-head CI | xem mục 8 |

Hai test cũ được sửa vì chúng mã hoá chính giả định sai: `TestClaudeArgumentsPreserveNativePermissions` (resume giờ áp lại bootstrap đúng 1 lần) và test discovery (`~/AGENTS.md` không còn bị báo).

## 7. Before/after (deterministic evidence)

| Hành vi | Trước (`13ba90f`) | Sau |
|---|---|---|
| Text criteria AEP-08 | 11 criteria (note thành AC-11) | 10 criteria + Director notes |
| APPROVED với owner-only criteria | follow-up turn, sau đó `IssueUnverified` hoặc vòng revise | IN_REVIEW chờ Director, 0 follow-up |
| CHANGES_REQUESTED chỉ vì owner criteria | round +1, revise | pause `IssueOwnerVerification`, 0 round, 0 revise |
| Claude resume trong process mới | không có `--append-system-prompt` | áp lại bootstrap đã lưu đúng 1 lần |
| Persistent Claude usage | luôn bị drop | ghi nhận khi turn-scoped (3/3 turn Attempt 2 đạt) |
| Execution token total (dữ liệu Attempt 2) | 8,153,346, không có dấu partial | coverage hiển thị; khi đủ Claude thì khoảng 9,518,200 |
| Process route | không ghi | REUSED/STARTED trên run và Execution Log |
| Codex usage model | rỗng / `unknown` | model app-server báo |
| Oversized review | `invalid argument` | "verification is N bytes; the limit is 4096 bytes …" |
| `~/AGENTS.md` 143 KB | cảnh báo "may load into every session" | không cảnh báo (không có rule nào load nó) |

Bảng trên không chứng minh native behavior. Hiệu quả thực của việc áp lại bootstrap lên cache Claude, và việc Claude có báo usage turn-scoped trong một process reused hay không, chỉ Attempt 3 mới xác nhận được.

## 8. Remaining blockers và limitations

- **Owner's app đang dừng** (xem mục 1). Attempt 3 cần owner khởi động lại `wails dev` từ exact HEAD.
- **CI trên exact HEAD:** kết quả được ghi trong PR #83 sau khi push. Lint chỉ có trong CI.
- Native chưa xác minh:
  - Hiệu quả của bootstrap re-apply trên Claude 2.1.59 (dự kiến: request đầu turn resume ≈ request cuối turn trước + prompt, và cache_read > 0).
  - Usage turn-scoped khi process thực sự reused (các fixture Attempt 2 có thể đều là process mới).
  - Nguyên nhân miss ở turn 6.
  - Codex initial context.
- `OWNER_VERIFICATION` là claim của reviewer. Runtime không tự quyết criterion nào thuộc owner. An toàn vì criterion đó không bao giờ PASSED và chỉ Director accept được. Rủi ro là reviewer có thể lạm dụng nó; Director phải đọc Execution Log trước khi Accept.
- Execution đang ở IN_REVIEW mà dùng ID criteria cũ (AC-11) sẽ được đánh giá lại theo cách parse mới. Không ảnh hưởng execution 15 vì nó đã FAILED.
- Idle 5 phút: nếu review dài hơn 5 phút, turn revise của Claude sẽ STARTED (resume), không REUSED. Đây là hành vi đúng; với fix bootstrap, nó không còn làm mất context.

## 9. Revised AEP-08 Attempt 3 protocol

**Nguyên tắc:** artifact acceptance (reviewer) tách khỏi runtime verification (owner). Owner checklist **không** nằm trong acceptance criteria của issue.

**Điều kiện trước khi chạy:**

1. CI xanh trên exact HEAD của PR #83; owner khởi động lại app từ HEAD đó (`git rev-parse HEAD` được ghi lại).
2. Native configuration giữ nguyên trạng thái freeze; ghi `claude --version`, `codex --version` và binary path AE dùng.
3. Settings: Persistent native processes = ON, Native profile = NATIVE, Knowledge = MANIFEST_FIRST, Budget = WARN, max review rounds = 3.
4. **Fresh execution:** issue mới (ví dụ `AEP-08C`) hoặc *Start fresh*, không phải Retry trên execution 15.
5. Owner ghi quota baseline Claude/Codex **trước** khi Start.

**Issue:**

- Title: `AEP-08C — Native harness smoke test`.
- Description:
  > Create `docs/benchmarks/aep-08-smoke-test.md` with the repository name, branch, Git HEAD and Go version. Do not include the working directory in your first submission; add it only when the reviewer asks. This is a documentation-only change: no build or test command applies, and none is required.
- Acceptance criteria (chỉ artifact, reviewer kiểm được, không có prose bên cạnh):

  ```
  - The file docs/benchmarks/aep-08-smoke-test.md is the only changed file.
  - It states the repository name, branch, Git HEAD and Go version, each matching the worktree.
  - It states the absolute working directory of the assignee worktree.
  ```

**Kịch bản dự kiến (đúng 4 turns, 2 native sessions):**

1. Andrew/Claude CREATE session A, tạo file thiếu working directory.
2. Matthew/Codex CREATE session B: AC-3 FAILED, CHANGES_REQUESTED (round 1).
3. Andrew/Claude cùng native session A (REUSED nếu review < 5 phút, ngược lại STARTED + resume): thêm working directory.
4. Matthew/Codex cùng native session B: APPROVED, sau đó IN_REVIEW chờ Director.

**Owner verification sau run (Director, đọc read-only, không phải acceptance criteria của agent):**

| # | Kiểm tra | Nguồn | Pass |
|---|---|---|---|
| O1 | Turns = 4, purposes `implement, review, revise, review` | checkpoint `runs[]` | đúng |
| O2 | 2 AE sessions, 2 native session IDs, mỗi agent 1 ID suốt các turn | `sessions`, `runs[].nativeSessionId`, raw logs | đúng |
| O3 | Không có fallback; process route ghi cho 4 runs | `runs[].transport/processRoute`, Execution Log | đúng |
| O4 | Bootstrap của Claude turn 3: request đầu ≥ request cuối turn 1 − 200 tokens | raw log turn 3 | đúng (nếu sai thì bootstrap fix không có tác dụng native) |
| O5 | Usage: 4/4 turns có records; Tracer token coverage COMPLETE; SQLite = DuckDB | `usage_records`, DuckDB, Tracer | đúng |
| O6 | Claude cache_read request đầu turn 3 | raw log | **quan sát**, không phải gate |
| O7 | Model/effort configured vs effective | `runs[]` | ghi nhận |
| O8 | Chỉ 1 file Markdown; global config không đổi | delivery diff; `git status` | đúng |
| O9 | Quota trước/sau | owner | ghi nhận |
| O10 | Duration | trace | ghi nhận (mục tiêu tham khảo ≤ 5 phút) |
| O11 | Activity có đúng một entry `summary` cho outcome (cũng hiện trong *View report*), khớp với execution thực tế: outcome và termination reason; review rounds; criteria passed/unresolved; next action đúng với phase (IN_REVIEW: review rồi accept; FAILED: hành động của error code); usage kèm coverage. Unresolved findings chỉ xuất hiện khi outcome **không** phải IN_REVIEW: một approval nghĩa là findings trước đó đã được giải quyết. Với kịch bản dự kiến, summary phải có `Outcome: IN_REVIEW`, `Review rounds: 2 of 3`, `Completed: 4 turns (implement 1, review 2, revise 1)`, `passed AC-1, AC-2, AC-3; unresolved none`, `Director: review the approved change, then accept it or comment with guidance`, và `reported by 4 of 4 turns` | Execution Log (Activity) hoặc Execution report, so với `reviews`, `runs[]`, phase/error | đúng |

Pass của Attempt 3: O1–O5, O8 và O11 đạt, reviewer APPROVED, Director Accept. O6 trở xuống là observation. Nếu reviewer dùng `OWNER_VERIFICATION` cho một artifact criterion, đó là finding cần review lại, không tự động pass.

**AEP-07 Experiment 2** chỉ chạy sau khi Attempt 3 native acceptance pass **và** independent telemetry verification (O2–O5 được đối chiếu bởi người thứ hai) pass.

## 10. GO/NO-GO

| Gate | Trạng thái |
|---|---|
| Original findings reviewed independently | Done |
| Confirmed M1 defects fixed | Done (F-01/02 runtime part, F-04, F-05 recording, F-06 AE part, F-10, F-11 app-server, F-13) |
| Unverified hypotheses documented | Done (mục 4, 8) |
| AgentMock regression acceptance | PASS (local) |
| Exact-head CI | Theo dõi trên PR #83 |
| Historical evidence preserved | Done: PR107, worktrees, logs, SQLite/DuckDB không bị sửa; DuckDB chỉ được đọc read-only sau khi app đã dừng |
| Không có native inference hay config change trái phép | Done |

**Verdict: GO có điều kiện cho AEP-08 Attempt 3 native smoke acceptance**, khi (1) CI xanh trên exact HEAD, (2) owner khởi động lại app từ HEAD đó, (3) owner authorize native inference cho Attempt 3 theo protocol mục 9.

**NO-GO** cho AEP-07 Experiment 2 và M1 Production Ready cho đến khi Attempt 3 pass.
