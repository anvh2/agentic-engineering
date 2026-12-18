# AEP-08 Attempt 3 — Independent Post-execution Audit (final)

> **Historical** (last changed 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

Ngày: 05/12/2026. PR #83, nhánh `feat/v2-runtime-efficiency-observability`. Base thực tế của Attempt 3: `69ace62` (kỳ vọng `fac1d10`; commit thêm chỉ đổi 3 dòng format trong `verification.go`).

Phương pháp: chỉ đọc. SQLite mở `immutable=1` sau khi app đã tắt sạch (WAL đã checkpoint, không còn writer). DuckDB mở `-readonly` sau khi owner giải phóng lock. Đối chiếu native log của từng turn và rollout Codex. Không chạy harness, không ghi database, không đổi code.

Checklist O1–O11 lấy nguyên văn từ [aep-08-attempt-2-remediation.md](aep-08-attempt-2-remediation.md) §9. Pass của Attempt 3 theo protocol đó: O1–O5, O8, O11 đạt; O6 trở xuống chỉ là observation.

## 1. Execution correctness
- Artifact đúng: một file `docs/benchmarks/aep-08-smoke-test.md` (+20 dòng). `git diff` base → snapshot `baed07c` chỉ có file này, không có lỗi whitespace.
- Review độc lập hợp lệ: Codex dùng worktree riêng và tự chạy 14 lệnh kiểm chứng. Verdict APPROVED, AC-1/2/3 PASSED.
- 1 review round, 2 turn, 3m54s.

## 2. Đối chiếu SQLite, DuckDB và native log (Attempt 3)

| Mục | SQLite | DuckDB (trace 543) | Native log | Kết quả |
|---|---|---|---|---|
| Turns | 2 (implement, review) | 2 `agent_turns` | 2 log, hash khớp | Khớp |
| Native session | 2 session, 2 native id | | `thread/session_id` khớp | Khớp |
| Usage Claude sonnet | 15 / 270,478 / 25,600 / 2,702 | cùng số | `result.modelUsage` cùng số | Khớp |
| Usage Claude haiku | 1,564 / 0 / 0 / 128 | cùng số | cùng số | Khớp |
| Usage Codex | 44,962 / 944,128 / 0 / 8,031, reasoning 4,054 | cùng số | `token_count` cuối: input 989,090 (cached 944,128) | Khớp |
| Cost | Claude $0.365068, Codex UNKNOWN | 365,068 µUSD, Codex `UNAVAILABLE` | `total_cost_usd` 0.365068 | Khớp; Codex không có cost |
| Requests | 13 (Claude), n/a (Codex) | 13 `model.request` (Claude), 0 (Codex) | 13 Claude, 28 `token_count` Codex | DuckDB thiếu Codex |
| Tool calls | 15 + 27 | 15 `tool.call` (Claude), 0 (Codex) | 15 và 27 | DuckDB thiếu Codex |
| Duplicate | 0 | 0 trùng `span_events`; 3 usage / 3 id | | Không double count |
| Event order | seq 1..39 và 1..37 liên tục | | | Đúng |
| Sau shutdown | | 19 spans, 49 events, 3 usage còn nguyên | | Bền vững |

Attribution theo attempt: DuckDB tách trace theo attempt (388, 414, 543) và `usage_records` chỉ chứa dữ liệu đúng attempt. Lỗi attribution chỉ nằm ở tầng execution view và summary (D1).

## 3. Confirmed defects

| # | Severity | Defect | Root cause | Evidence |
|---|---|---|---|---|
| D1 | High | Summary và UI báo "10 turns (implement 3, review 4, complete verification 1, revise 2)", usage "input 9,407,032 … 6 of 10 turns" cho attempt 3. Thực tế: 2 turn, 1,286,747 input gồm cache, 10,861 output, coverage 2/2. | `freshExecution` clone `view.Runs`, Commands và Activity của attempt trước (`service.go:493-496`). `completedWork` (`summary.go:251-265`) và `usageSummary(view.Runs)` (`summary.go:178, 219`) tính trên toàn bộ `Runs`. | Activity `summary` đúng một entry nhưng sai số; `priorRuns` = 8; 9,407,032 = tổng A2 + A3 |
| D2 | Medium | DuckDB không ghi tool call và request của Codex. Codex ghi 27 tool call và 28 request nhưng DuckDB không có span_events cho span 494. | Chỉ adapter Claude phát `model.request`, `tool.start`, `tool.call` | `span_events`: span 489 có 45, span 494 chỉ có 3 (effort/model) |
| D3 | Medium | Knowledge đọc ngoài đường inject không được ghi nhận. Codex đọc 5 tài liệu (skill code-review, standards code-review/testing/delivery, kèm AGENTS.md) nhưng `knowledgeReads` = 0, `knowledge_accesses` = 0. | Đường tracing đọc knowledge chỉ nhận đọc từ nhánh được nhận diện; đọc qua `sed` trong thư mục tạm `ae-knowledge-*` không được ghép | log Codex; checkpoint `knowledgeReads`; bảng `knowledge_accesses` |
| D4 | Medium | Toàn bộ session và objective không bao giờ được đóng. 35 session, 100% `ACTIVE`, 0 `CLOSED`; 19 objective `ACTIVE` ở mọi attempt. | `RetireIdleSession` chỉ gọi ở `core/turns.go:88` (idle retire); kết thúc execution/attempt không đóng session hay objective | `sessions`, `objectives` |
| D5 | Low | Trace và span không bao giờ đóng. 31/31 trace `RUNNING`; 0 span có `ended_at`. Trace 543 chưa có outcome dù attempt đã `IN_REVIEW`. | Chỉ FAILED/STOPPED/SUCCEEDED ghi outcome; span duration không được ghi | `traces`, `spans`, `trace_outcomes` |
| D6 | Low | Cost Codex luôn thiếu (`UNKNOWN`/`UNAVAILABLE`), nên cost tổng hợp chỉ là cận dưới. | Không có bảng giá cho `gpt-5.6-luna` | `usage_records.cost_kind` |
| D7 | Low | Provenance: base `69ace62` ≠ `fac1d10` kỳ vọng. Không ảnh hưởng artifact. | Benchmark không ghim base commit | `checkpoint.repositories[0].baseCommit` |

Phân biệt logical record với native process: D4 là rò rỉ **logical record** (DB). Tôi không thấy native process nào của AE còn sống sau khi app dừng (chỉ có tiến trình `claude /usage` không liên quan). Khi app đang chạy, tôi không quan sát được process; rò rỉ native process lúc runtime là **UNVERIFIED**.

## 4. Vì sao Codex cần 28 request, 27 tool call, ~989K cumulative input

- 989,090 là tổng input cộng dồn qua 28 request, không phải context đơn lẻ. 944,128 (95.5%) là cache read; phần uncached chỉ 44,962. Trung bình ~35K token mỗi request, request cuối 47.9K.
- Phân loại 27 tool call:

| Nhóm | Số | Đánh giá |
|---|---|---|
| MCP `get_objective`, `read_messages`, `submit_review` | 3 | Cần thiết |
| Kiểm chứng: `git diff`, `name-status`, `diff --check`, `show`, `rg`, `test -f`, `sed` file, `go version`, `rev-parse HEAD`, `status` | 10 | Cần thiết (AC-1/2/3) |
| Kiểm tra lặp: `pwd`, `rev-parse --show-toplevel`, `--abbrev-ref HEAD`, `rg '/Users/'` | 4 | Không cần: trùng với kiểm chứng trên |
| Tìm và đọc knowledge: `find AGENTS.md`, `sed AGENTS.md`, 3 lệnh liệt kê thư mục knowledge, 5 `sed` tài liệu | 10 | Một phần cần (skill code-review do role yêu cầu); phần lớn là khám phá thư mục vì bootstrap chỉ inject index |

- Ước lượng (không đo chính xác): khoảng 14/27 lệnh là overhead hoặc khám phá, nhưng chúng nằm đầu phiên nên context còn nhỏ; phần overhead trong tổng cumulative input thấp hơn tỷ lệ request (~50%). Phần "cần thiết" với một file 20 dòng vẫn là ~13 request.
- Reasoning 4,054/8,031 output là bình thường cho review có kiểm chứng; không có dấu hiệu reasoning bất thường.
- Nguyên nhân gốc của overhead: bootstrap chỉ inject index nên reviewer phải tự dò đường dẫn knowledge (3 lệnh `find/ls` trong thư mục tạm). Có thể giảm bằng cách đưa đường dẫn tuyệt đối của từng tài liệu On-demand vào `knowledge_directory` (hiện chỉ 125 bytes).

## 5. ToolSearch, availableDocuments và 35 session ACTIVE

- **5 ToolSearch của Claude:** mỗi lần `select:` một tool MCP (`get_objective`, `read_messages`, `claim_task`, `update_task`, `send_message`) trong 3 assistant message (2 lần gọi song song). Đây là hành vi native của Claude Code 2.1.59: schema MCP được nạp theo yêu cầu. Chi phí ước tính ~3 request thừa (~60K cache read, khoảng 20% của 270K). Nạp một lần bằng `select:a,b,c,d,e` sẽ gộp lại; AE không nên chặn hành vi native, chỉ nên thêm gợi ý vào phase prompt.
- **availableDocuments 13 → 20:** knowledge pack đổi giữa A2 và A3 (commit `a804093` ngày 05/12). Sáu tài liệu mới xuất hiện ở DuckDB (`guides.go-service.05*`, `guides.database.transactions-migrations`, `references.backend-data`). `bootstrapBytes` tăng 13.6 KB → 15.1 KB do index lớn hơn (3.3 → 5.1 KB). Đây là thay đổi dữ liệu hợp lệ, không phải lỗi runtime; nhưng cả 20 tài liệu On-demand đều được chọn (`SELECTED`) cho một task chỉ có Markdown, kể cả TypeScript và database. Selection chưa thu hẹp theo assignment.
- **35 session ACTIVE:** xem D4. Mỗi participant thuộc một objective duy nhất nên không có reuse nhầm session; hệ quả thực tế là bảng tăng dần và không có tín hiệu "đã xong". Không phát hiện leak native process.

## 6. Acceptance matrix O1–O11 (Attempt 3)

Cột "Theo protocol" chấm đúng chữ trong bảng gốc (kịch bản 4 turn có revision). Cột "Natural" chấm cùng ý nghĩa cho execution không ép revision.

| # | Kiểm tra (nguyên văn rút gọn) | Theo protocol | Natural | Evidence |
|---|---|---|---|---|
| O1 | Turns = 4, `implement, review, revise, review` | **FAIL** (2 turn: implement, review) | **PASS**: 2 turn đúng với nhánh APPROVED ngay | `execution_runs` |
| O2 | 2 session, 2 native id, mỗi agent 1 id suốt các turn | **PASS** (2 session, 2 native id); reuse nhiều turn **NOT APPLICABLE** | **PASS** | `sessions`, `runs[].nativeSessionId` |
| O3 | Không fallback; process route ghi cho mọi run | **PASS** (2/2 `STARTED`, `PERSISTENT`, không fallback) | **PASS** | checkpoint `runs[]` |
| O4 | Bootstrap Claude turn 3: request đầu ≥ request cuối turn 1 − 200 | **NOT APPLICABLE** (không có turn 3) | **NOT APPLICABLE** | |
| O5 | Usage: mọi turn có record; Tracer coverage COMPLETE; SQLite = DuckDB | **PASS** (2/2 turn, 3 record, SQLite = DuckDB) | **PASS** | `usage_records` ×2 |
| O6 | Claude cache_read request đầu turn 3 (observation) | **NOT APPLICABLE** | **NOT APPLICABLE** | |
| O7 | Model/effort cấu hình và hiệu lực | Ghi nhận: Claude `sonnet` → `claude-sonnet-4-6` FAMILY_MATCH, effort `UNAVAILABLE`; Codex `gpt-5.6-luna` MATCH, effort `high` MATCH | | `runs[]` |
| O8 | Chỉ 1 file Markdown; global config không đổi | **PASS** cho phạm vi file; global config **UNVERIFIED** (không có baseline) | **PASS** (file) | delivery diff; `git status` sạch |
| O9 | Quota trước/sau | Ghi nhận (owner): Claude 15% → 17%, Codex +1 điểm | | owner |
| O10 | Duration (tham khảo ≤ 5 phút) | Ghi nhận: 3m54s, đạt mục tiêu tham khảo | | `execution_attempts` |
| O11 | Summary khớp execution (một entry, outcome, rounds, turns, criteria, usage + coverage) | **FAIL**: một entry, Outcome IN_REVIEW, Review rounds 1 of 3, AC đúng; nhưng "Completed: 10 turns (implement 3, review 4, complete verification 1, revise 2)" và "reported by 6 of 10 turns" sai | **FAIL** (cùng lý do) | Activity `summary`, D1 |

Kết quả theo protocol: O1 FAIL, O11 FAIL, nên **không đạt** điều kiện "O1–O5, O8, O11 đạt". Riêng O1 là lệch kịch bản (natural execution), không phải lỗi sản phẩm; O11 là lỗi thật. O4, O6 và session reuse không có evidence vì Attempt 3 không phát sinh revision; **không đánh dấu PASS**.

## 7. Đánh giá

- **Execution correctness:** tốt.
- **Context efficiency:** chấp nhận được. Bootstrap ~15 KB, không inject cả pack. Overhead nằm ở khám phá knowledge của Codex (D3) và ToolSearch của Claude.
- **Telemetry accuracy:** dữ liệu từng turn đúng và khớp ba nguồn; sai ở tầng summary/UI (D1) và thiếu telemetry Codex trong DuckDB (D2, D3).
- **Start fresh:** worktree, participant, session, native id, message channel, review đều mới (`resumed` = false, bootstrap inject đầy đủ). Evidence lịch sử A1/A2 còn nguyên trong SQLite và DuckDB. Chưa đúng ở tầng báo cáo (D1) và lifecycle (D4).

## 8. Kết luận

- **Director Accept:** GO cho artifact. Dùng số liệu trong báo cáo này, không dùng số trên UI/summary.
- **AEP-07 Experiment 2:** NO GO. Điều kiện của protocol gồm native acceptance pass và telemetry verification (O2–O5) bởi người thứ hai. O2, O3, O5 đạt; O4 không có evidence; O11 FAIL; telemetry Codex trong DuckDB thiếu. Chạy lại sau khi sửa D1 và D2.
- **PR83 merge readiness:** chưa sẵn sàng. D1 là lỗi correctness của chính tính năng summary mà PR này thêm. Chưa commit, push hay merge.

## 9. Minimal fix plan (chưa implement)

1. **D1:** tính `completedWork` và `usageSummary` trên `view.Runs[view.priorRuns:]` (hoặc lọc theo attempt). Nếu cần, thêm dòng "Previous attempts: N turns" tách riêng. Thêm test chuỗi A1 → A2 → A3 kiểm tra turns, tokens và coverage.
2. **D2:** phát `model.request`, `tool.start`, `tool.call` cho Codex từ stream `item.completed` và `token_count`, cùng schema với Claude.
3. **D3:** nhận diện đọc knowledge theo đường dẫn tài liệu trong thư mục `ae-knowledge-*` (khớp document id) và ghi `knowledge_accesses`.
4. **D4:** đóng session và objective của attempt trước khi `freshExecution` thành công, sau `verifyIdle`; đóng ở mọi outcome cuối (FAILED/STOPPED/ACCEPTED).
5. **D5:** ghi `ended_at` cho span khi turn kết thúc; ghi trace outcome `IN_REVIEW` hoặc ghi rõ trace chưa kết thúc là có chủ đích.
6. **D6/D7:** thêm giá Codex; ghim `baseCommit` kỳ vọng vào benchmark request.
7. Cân nhắc đưa đường dẫn tuyệt đối tài liệu On-demand vào `knowledge_directory` để giảm khám phá; không inject thêm tài liệu.

## 10. Giới hạn của audit

- Quota chỉ là số phần trăm làm tròn do owner cung cấp; không suy ra token savings.
- Không so sánh token Claude giữa Attempt 2 và 3: Attempt 2 thiếu toàn bộ usage Claude.
- Không quan sát được native process khi app đang chạy.
- Global config (`~/.claude`, `~/.codex`) không có baseline nên không xác nhận được "không đổi".

## 11. Đánh giá chất lượng agent delivery

Không sửa artifact; đánh giá trên đúng snapshot `baed07c` (file giống hệt file trong worktree, sha1 `757bd920`).

**Andrew (Developer, Claude): đạt.**
- Artifact đúng, đủ và gọn: 20 dòng, một file, đúng đường dẫn; bảng giá trị khớp quan sát thực (repo, HEAD, Go version, working directory). Phần Notes nói đúng là không build, không cài dependency.
- Tuân thủ requirements: không có thay đổi ngoài scope; không đọc knowledge vì task chỉ là tài liệu, điều này hợp lý (bootstrap gồm 4 tài liệu bắt buộc).
- Quy trình gọn: 13 request, 4 lệnh Bash, 1 Write, handoff nêu rõ cách kiểm tra. 43.6 giây.
- Cơ hội cải thiện (nhỏ): 5 lần ToolSearch riêng lẻ thay vì một lần `select:` gộp; ghi `Branch: HEAD (detached)` là giá trị literal đúng nhưng không phải tên branch, nên nói rõ hơn trong report; `git status` cuối chỉ xác nhận lại việc đã biết.
- Lỗi của agent: không có.

**Matthew (Reviewer, Codex): đạt, có thừa thao tác.**
- Verdict APPROVED hợp lý: kiểm chứng độc lập từng AC bằng lệnh và evidence (diff base→snapshot đúng một file, `diff --check`, đối chiếu giá trị với worktree reviewer, parent commit của snapshot = HEAD ghi trong report). Không bỏ sót finding: không phát hiện vấn đề nào của artifact trong lần audit này.
- Điểm tốt: dùng `69ace62` (parent) thay vì HEAD của worktree reviewer (`baed07c`) để đối chiếu Git HEAD, tránh nhầm lẫn.
- Thao tác thừa: 4 lệnh kiểm tra lặp (`pwd`, `--show-toplevel`, `--abbrev-ref HEAD`, `rg '/Users/'`) và ~10 lệnh dò thư mục knowledge (xem §4), tức khoảng 14/27 lệnh.
- Giới hạn: working directory của assignee không thể kiểm trực tiếp từ worktree reviewer; reviewer dựa vào handoff và ghi rõ điều này. Chấp nhận được với benchmark smoke test.
- Lỗi của agent: không có.

**Lỗi của runtime, không phải của agent:** D1–D7 ở §3 (summary đếm cả attempt trước, thiếu telemetry Codex và knowledge reads, session và objective không đóng, trace không đóng, thiếu cost Codex, base commit không ghim). Chúng không làm sai artifact hay verdict.

**Delivery:**
- Branch `delivery/aep-08-attempt-3` tạo từ snapshot `baed07c` (tác giả `Agentic Engineering <runtime@localhost>`, parent `69ace62`), giữ nguyên commit của runtime.
- PR: https://github.com/anvh2/agentic-engineering/pull/116 (base `feat/v2-runtime-efficiency-observability`, một commit, một file, `git merge-tree` không xung đột). Chưa merge; chờ owner.
- Sau benchmark, PR83 có thêm commit `d823953` (UI, `execution.tsx`) của owner; không ảnh hưởng delivery.
- Worktree gốc, branch và evidence không bị thay đổi: 6 worktree `ae-aep-08-*` giữ nguyên HEAD và trạng thái; không checkout; không đụng database hay native log.

---

## Remediation status (PR83 final remediation)

The findings above are unchanged. This section records what was implemented afterwards.

| Finding | Status | Commit | Regression evidence |
|---|---|---|---|
| D1 attempt-scoped totals | FIXED | `27c6e0c` | `issues/metrics_test.go`; `tests/execution/fresh_attempt_scope_test.go` (A1→A2→A3: current 2 turns, earlier kept as history, after restart) |
| D2 Codex requests and tool calls | FIXED | `ecb8b71` | `external/agent/codex_requests_test.go` against the recorded 28 usage updates / 27 tools; `issues/request_tracer_test.go` |
| D3 knowledge reads from resolved paths | FIXED | `ecb8b71` | `external/agent/shellread_test.go` against 24 recorded commands (exactly 4 reads, failed read not counted) |
| D4 objective and session lifecycle | FIXED | `ba5ab58` | `tests/execution/lifecycle_settle_test.go`; `store/memory/store_test.go` |
| D5 trace and span finalization | FIXED (narrower than reported) | `ba5ab58` | `tracer/service_test.go`; `native_codex_trace_duckdb_test.go` (build tag `duckdbintegration`) |
| E1 resolved paths in the index | FIXED | Phase 4 | `knowledge/context_test.go` `TestBuildKnowledgeContextIndexNamesResolvedPaths` |
| E2 task-aware selection | FIXED for assigned groups | Phase 4 | `knowledge/select_test.go` `TestGroupAssignmentSelectsOnlyWhatTheTaskNeeds` |

Out of scope and unchanged: D6 (cost stays UNKNOWN), D7 (provenance recorded as it is), E3 (ToolSearch optimization deferred).

### Corrections to this audit

- **D5.** The claim that spans are never closed was wrong: outcomes are recorded in `span_outcomes`. The defect that existed was narrower: accepting an execution after an application restart did not finalize the trace, so it could stay open. That is fixed and covered by the DuckDB integration test, which fails without the fix.
- **D4.** ACTIVE session records alone were not treated as a native process leak. Objectives and sessions are now settled on Accept (DONE, sessions CLOSED) and on fresh start (previous objective CANCELLED); resumable sessions are kept for native reuse. Settling is refused while a turn is running.

### Decisions

- Codex `thread/tokenUsage/updated` counts as a request only when the cumulative total advanced; tools are attributed to the next request as a derived `tool_calls` count, not an ordinal.
- Shell reads count as knowledge access only for plain reads (cat, head, tail, nl, bat, `sed -n`) that exit 0; pipes, redirects and substitutions are ignored rather than guessed.
- E2 keeps a group without a task fully available; generic area words (for example "data") never match free task text.

### Limitations

- Evidence is from AgentMock and recorded native fixtures; no native harness was run. The app-server usage notification is not confirmed to carry a response id.
- Existing recorded sessions are not rewritten; D1 attribution of legacy runs is best effort.
- Pack-level selection for agents without groups is unchanged.

---

## Independent review findings R1–R6 and remediation (PR83)

Evidence class: AgentMock and recorded native fixtures only. No native Claude or Codex harness was run, and no live SQLite or DuckDB database was modified. Nothing below is native acceptance evidence.

| Finding | Remediation | Status | Regression evidence |
|---|---|---|---|
| R1 knowledge directory unstable across turns, retry and recovery | One application-owned directory per execution, worktree generation and duty (`evidence/knowledge/<uid>/<generation>/<duty>`). Writes are confined with `os.OpenRoot`. Released on Accept and on Start fresh, not per turn. | FIXED (fixture) | `tests/execution/knowledge_session_test.go` (`TestKnowledgePathsAndAccessStayStableAcrossPersistentTurnsAndRecovery`, `TestKnowledgeDirectorySurvivesRetryAndIsReplacedByFreshStart`); `knowledge/materialize_test.go` (symlink replacement) |
| R2 applicable standards not always discoverable | Standards of an assigned group are always kept discoverable; task-aware selection narrows guides only. | FIXED | `knowledge/select_test.go` `TestAssignedStandardsRemainDiscoverableWithAuthoritativeManifest` |
| R3 legacy attempt provenance invented | Legacy runs take their attempt from persisted `execution_runs`; a run with no durable relation stays unattributed and is labelled "Earlier or unattributed attempts". | FIXED | `issues/metrics_test.go` `TestLegacyRunsUseDurableAttemptProvenance`; `tests/execution/fresh_attempt_scope_test.go` (A1→A2→A3) |
| R4 settlement failure ignored | Accept records `SettlementPending` and returns `IssueSettlementPending`. Repeated Accept and recovery retry idempotently. Start fresh is refused while the old objective cannot be settled. | FIXED | `tests/execution/lifecycle_settle_test.go` (`TestAcceptExposesSettlementFailureAndRecoveryCompletesIt`, `TestFreshStartRefusesUnsettledOldObjective`, `TestAcceptedRecoveryKeepsHistoricalSettlementPendingUntilReplayed`) |
| R5 trace did not reflect the current turn | Selection is traced from the current turn's knowledge. Injection is traced from the session bootstrap snapshot. | FIXED (fixture) | `tests/execution/knowledge_phase_trace_duckdb_test.go` (build tag `duckdbintegration`) |
| R6 Codex request counters | Distinct observed responses are counted once. A counter reset or invalid counter marks the turn `PARTIAL` rather than guessing. | FIXED | `external/agent/telemetry_test.go`, `codex_requests_test.go`, `issues/request_tracer_test.go` |

Decisions: unknown provenance is reported as unknown. A turn that hit a counter reset keeps `request_granularity=PARTIAL` and ignores later counters of that turn.

Limitations: live native semantics (resume, `AddDirs` identity, app-server usage notifications) are unverified. Existing recorded sessions are not rewritten. D6, D7 and E3 remain out of scope.
