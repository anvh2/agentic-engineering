# AEP-08 — Native Harness Smoke Test

> **Historical** (last changed 2026-12-05). Kept as evidence; may not match `master`. Current docs: [map](../../README.md).

## Execution Attempt 2 — Technical Assessment Report

**Ngày thực hiện:** 05/12/2026  
**Milestone:** M1 — Trustworthy Agent Execution  
**Runtime:** Agentic Engineering V2  
**Runtime PR:** [#83 — Runtime Efficiency & Observability](https://github.com/anvh2/agentic-engineering/pull/83)  
**Delivery evidence:** [#107 — AEP-08 Attempt 2](https://github.com/anvh2/agentic-engineering/pull/107)

Báo cáo tập trung đánh giá AE theo mục tiêu đã thống nhất: tận dụng tối đa native harness, thay thế con người trong các bước điều phối engineering workflow, không xây dựng lại intelligence hoặc context management của native harness.

# Phần I — Executive Summary

## 1. Tổng quan kết quả

| Metric | Result |
|---|---|
| Execution status | FAILED |
| Execution duration | 23m 55.6s |
| Agent turns | 7 / 4 (175% kỳ vọng) |
| Delivery output | 35 lines, 1 Markdown file |
| Native turn success | 7 / 7 |
| Claude quota cuối quan sát | 22%; baseline không chính xác |
| Codex quota consumed | 3% |
| Reported execution tokens | 8,153,346 — incomplete, thiếu Claude |
| Reported cache read tokens | 7,983,360 — Codex |

### Kết luận cấp quản lý

AE đã chứng minh được khả năng điều phối Claude Code và Codex thực hiện một engineering task, trao đổi thông tin, bàn giao kết quả, review và revise trong isolated workspaces.

Tuy nhiên, hệ thống chưa chứng minh được khả năng điều phối **hiệu quả, đáng tin cậy và có thể kiểm chứng đầy đủ**.

Vấn đề lớn nhất không nằm ở chất lượng artifact cuối cùng mà nằm ở việc orchestration tiếp tục yêu cầu các agent xác minh những acceptance criteria nằm ngoài phạm vi truy cập của chúng.

Đồng thời, Claude xuất hiện cold start ở đầu các turns và execution-level usage chưa phản ánh đầy đủ token consumption của cả hai providers.

## 2. Đánh giá theo core principles

| Principle | Assessment | Nhận định |
|---|---|---|
| Native First | Positive | Cả hai native harness thực thi thành công. |
| Thin Wrapper | Partial | Bootstrap gọn nhưng orchestration tạo công việc dư thừa. |
| Delegate, Don't Duplicate | Partial | Native thực thi công việc, nhưng review loop lặp lại verification. |
| Session Continuity | Unverified | Bootstrap reuse có evidence; native cache continuity chưa đạt kỳ vọng. |
| Context Efficiency | Partial | AE context injection gọn; native context tiếp tục tăng. |
| Reliability | Failed | Execution không đạt acceptance. |
| Observability | Partial | Tracer có dữ liệu hữu ích nhưng usage chưa đầy đủ. |
| Human in Control | Partial | Chưa xử lý tốt criteria cần Director xác minh. |

**Release decision: NO-GO cho AEP-07 benchmark và M1 Production Ready tại thời điểm này.**

# Phần II — Execution Baseline

## 3. Environment & Configuration

| Component | Configuration |
|---|---|
| Repository | `anvh2/agentic-engineering` |
| Runtime branch | `feat/v2-runtime-efficiency-observability` |
| Base commit | `13ba90f963d62589ab973bef098157bbe9c9c13a` |
| Issue | AEP-08 |
| Attempt | 2 — Fresh execution |
| Workspace | Isolated worktrees |
| Delivery policy | NO_COMMITS |
| Native harness profile | NATIVE |
| Knowledge policy | MANIFEST_FIRST |
| Persistent native processes | Enabled — Experimental |
| Budget policy | WARN |
| Estimated budget limit | Disabled ($0) |
| Maximum review rounds | 3 |
| Claude CLI | 2.1.59 |
| Codex CLI | 0.174.0 |
| Go version tại repository root | 1.25.10 |
| Go toolchain của app module | 1.26.11 |

Configuration trên dựa vào cấu hình đã ghi nhận trước execution và evidence của attempt. Chưa đối soát lại toàn bộ settings snapshot từ SQLite cho riêng Attempt 2.

### Agent assignment

| Property | Andrew — Developer | Matthew — Reviewer |
|---|---|---|
| Harness | Claude Code | Codex |
| Configured model | Sonnet | GPT-5.6-luna |
| Observed model | claude-sonnet-4-6 | Unknown in usage telemetry |
| Configured effort | High | High |
| Execution turns | 3 | 4 |

Effective reasoning effort chưa được xác minh độc lập. Configured model và effective model cần được phân biệt rõ.

## 4. Benchmark design

Mục đích của AEP-08 là kiểm tra runtime, không phải khả năng giải quyết một engineering task phức tạp.

Expected deliverable là một Markdown file: `docs/benchmarks/aep-08-smoke-test.md`.

Nội dung cần xác minh gồm repository name, branch, Git HEAD, Go version và absolute working directory.

### Expected execution

1. Director — Start execution.
2. Turn 1 — Andrew / Claude: CREATE session A, implement artifact.
3. Turn 2 — Matthew / Codex: CREATE session B, request one revision.
4. Turn 3 — Andrew / Claude: REUSE session A, apply requested revision.
5. Turn 4 — Matthew / Codex: REUSE session B, approve artifact.
6. Director — Verify runtime evidence, human acceptance.

Expected outcome: 4 turns, 2 native sessions, 2 session reuses, 1 revision, 1 approved artifact và không thay đổi source code hoặc global harness configuration.

### Benchmark design flaw

- Developer không bị yêu cầu rõ ràng phải bỏ absolute working directory khỏi submission đầu tiên, nên đã cung cấp thông tin này ngay từ Turn 1.
- Runtime acceptance criteria được đưa vào cùng bộ criteria mà Reviewer phải xác minh, mặc dù nhiều criteria chỉ Director mới có đủ quyền truy cập evidence.

Mình cũng chịu trách nhiệm về phần thiết kế này vì đã đề xuất acceptance criteria ban đầu. Không nên quy toàn bộ failure cho runtime implementation khi benchmark contract chưa phân định đúng trách nhiệm.

# Phần III — Execution Analysis

## 5. Actual execution timeline

| Turn | Agent | Phase | Start | Duration |
|---|---|---|---|---:|
| 1 | Andrew | Implementation | 13:34:51 | 58s |
| 2 | Matthew | Review | 13:35:50 | 6m 56s |
| 3 | Matthew | Complete verification | 13:42:46 | 4m 13s |
| 4 | Andrew | Revision 1 | 13:47:00 | 3m 46s |
| 5 | Matthew | Review | 13:50:47 | 4m 15s |
| 6 | Andrew | Revision 2 | 13:55:04 | 1m 06s |
| 7 | Matthew | Final review | 13:56:11 | 2m 31s |

Execution bắt đầu lúc 13:34:48 và kết thúc FAILED lúc 13:58:43. Tổng thời gian native turns khoảng 23m 45s, phần còn lại là orchestration và chuyển phase. Claude: 5m 50s; Codex: 17m 55s. Reviewer chiếm khoảng **75% tổng thời gian execution**.

## 6. Detailed activity analysis

### Turn 1 — Implementation — Andrew (13:34:51 – 13:35:49)
Developer xác minh repository, Git HEAD, Go version, working directory và tạo Markdown artifact. Handoff thành công. Artifact ban đầu hoàn thành trong 58 giây.

### Turn 2 — Initial review — Matthew (13:35:50 – 13:42:46)
Reviewer đọc code-review skill, kiểm tra snapshot và Git diff. Sau đó chạy `go test -race ./...` dù deliverable chỉ là Markdown. Test gặp sandbox restriction khi bind loopback. Reviewer vẫn APPROVED artifact nhưng để nhiều runtime criteria ở trạng thái UNVERIFIED.

### Turn 3 — Additional verification — Matthew (13:42:46 – 13:46:59)
AE phát hiện approval chưa xác lập toàn bộ criteria và yêu cầu Reviewer tiếp tục verification. Reviewer tìm runtime evidence, test fixtures và database artifacts nhưng không thể truy cập owner database. Native acceptance tests bị skip, E2E test bị sandbox block. APPROVED bị thay thế bằng CHANGES_REQUESTED.

### Turn 4 — Revision 1 — Andrew (13:47:00 – 13:50:46)
Developer chạy thêm deterministic tests, bổ sung bảng test results và environment blockers vào Markdown. Các bằng chứng này xác nhận một số test fixtures hoạt động, nhưng không chứng minh được live execution hiện tại.

### Turn 5 — Second review — Matthew (13:50:47 – 13:55:02)
Reviewer phát hiện một documentation defect thực sự: regex chứa literal `\|`, khiến các test commands khi copy không chạy đúng named tests. Review submission đầu tiên cũng bị từ chối do giới hạn verification size. Reviewer rút gọn và submit lại CHANGES_REQUESTED.

### Turn 6 — Revision 2 — Andrew (13:55:04 – 13:56:10)
Developer sửa regex, chạy lại năm nhóm deterministic tests và handoff.

### Turn 7 — Final review — Matthew (13:56:11 – 13:58:42)
Reviewer xác nhận documentation defect đã được sửa và không tìm thấy artifact hoặc scope defect mới. Tuy nhiên, owner-scoped runtime criteria vẫn chưa được xác minh. Reviewer tiếp tục CHANGES_REQUESTED. **13:58:43 — Review rounds exhausted. Execution FAILED.**

## 7. Failure mechanism

```mermaid
flowchart TD
 A[Developer completes artifact] --> B[Reviewer approves artifact]
 B --> C{All acceptance criteria verified?}
 C -->|No| D[AE requests additional verification]
 D --> E[Reviewer cannot access owner evidence]
 E --> F[Changes requested]
 F --> G[Developer runs more tests]
 G --> H[Reviewer checks again]
 H --> I{Review rounds exhausted?}
 I -->|No| F
 I -->|Yes| J[Execution FAILED]
```

Điểm quan trọng là không có amount of revision nào trên Markdown có thể tự tạo ra owner-side runtime evidence mà Reviewer không được phép truy cập. Do đó, tiếp tục revise không giải quyết được blocker ban đầu.

**Đây là failure mechanism đã quan sát được từ Activity.** Function-level root cause trong runtime code vẫn cần audit riêng trước khi quyết định sửa implementation.

# Phần IV — Token & Context Efficiency

## 8. Provider quota consumption

Dữ liệu quota được ghi nhận trực tiếp bởi Director trong quá trình execution.

| Checkpoint | Claude quota used | Delta |
|---|---:|---:|
| Initialization | >10%, uncertain | Unknown |
| End of implementation | 14% | Unknown |
| Revision 1 | 18% | +4 điểm % |
| Review 2 checkpoint | 22% | +4 điểm % |

Codex: +3% quota tiêu thụ xuyên suốt execution theo quan sát của Director. Giá trị init Claude không chính xác do chưa capture quota trước khi execution bắt đầu.

### Assessment

Claude tiêu thụ thêm ít nhất 8 điểm phần trăm quota giữa checkpoint sau implementation và checkpoint 22%. Codex tiêu thụ 3 điểm phần trăm trong toàn bộ execution, mặc dù thời gian hoạt động dài hơn Claude khoảng ba lần.

Tuy nhiên, không được sử dụng tỷ lệ quota này để kết luận Claude đắt hơn hoặc kém hiệu quả hơn Codex bao nhiêu lần. Hai providers có quota policies và cách tính usage khác nhau.

## 9. Claude native request analysis

Native requests: **42**; observed tool calls: **52**; reported cache efficiency: **91.2%**.

| Turn | Requests | Initial prompt | Final prompt | Growth |
|---|---:|---:|---:|---:|
| Implementation | 16 | 19,676 | 27,077 | +7,401 |
| Revision 1 | 17 | 23,476 | 40,252 | +16,776 |
| Revision 2 | 9 | 40,361 | 49,835 | +9,474 |
| Total | 42 | | | |

Prompt size cuối execution đạt khoảng 2.53 lần prompt size ban đầu. Context tăng đáng kể, đặc biệt trong Revision 1, khi Developer phải điều tra và chạy nhiều tests ngoài mục tiêu ban đầu.

Context growth tự nó không phải runtime defect. Native harness cần duy trì lịch sử hội thoại và tool results. Vấn đề cần đánh giá là lượng context tăng thêm có phục vụ engineering outcome hay không. Trong trường hợp này, một phần công việc phát sinh đến từ acceptance loop không thể giải quyết bằng revision.

## 10. Claude prompt caching

| Turn | First request cache read | Cache creation | Classification |
|---|---:|---:|---|
| Implementation | 0 | 19,673 | COLD_START |
| Revision 1 | 0 | 23,473 | COLD_START |
| Revision 2 | 0 | 40,358 | COLD_START |
| Total | 0 | 83,504 | |

### Confirmed observations
- Intra-turn prompt caching hoạt động.
- Request đầu tiên của cả ba Claude turns đều không có cache read.
- Hai revision turns ghi nhận tổng cộng 63,831 cache creation tokens ở request đầu tiên.
- AE báo cáo bootstrap được reuse, không inject lại.

### Unresolved questions
- Native process có thực sự được reuse hay đã chuyển sang resume bằng process mới?
- Native session ID có giữ nguyên không?
- Persistent transport có fallback không?
- Cache prefix có thay đổi giữa các turns không?
- Khoảng thời gian giữa các requests có vượt cache lifetime không?
- Native harness có tự thay đổi context hoặc thực hiện compaction không?

**Không được đồng nhất bootstrap reuse, native session reuse, process reuse và provider cache reuse.** Đây là bốn khái niệm khác nhau. Chưa có đủ bằng chứng để kết luận cold start là lỗi của AE hay hành vi của native provider.

## 11. Codex token consumption

| Metric | Value |
|---|---:|
| Reported total tokens | 8,153,346 |
| Cache read | 7,983,360 |
| Uncached input | 136,925 |
| Total reported input | 8,120,285 |
| Output | 33,061 |
| Reasoning | 16,279 |
| Input cache ratio | 98.31% |
| Quota consumed | 3% |

Reasoning tokens không được cộng thêm vào total khi chưa xác minh chúng có nằm trong output tokens hay không.

### Cache read distribution

| Turn | Cache read tokens |
|---|---:|
| Review 1 | 1,731,584 |
| Verification | 1,915,392 |
| Review 2 | 2,522,112 |
| Final review | 1,814,272 |

Codex có reported cache ratio rất cao. Tuy nhiên, vẫn cần xác minh các usage counters là per-turn delta hay cumulative counters trước khi công nhận tổng số liệu trên là chính xác. Không thể kết luận Codex không có request-level telemetry từ provider chỉ vì Tracer hiện tại chưa hiển thị dữ liệu đó.

## 12. AE Context Composition

Đây là một trong những kết quả tích cực nhất của Attempt 2. Context builder đang thực hiện đúng hướng Manifest First: inject bootstrap cần thiết, cung cấp danh mục knowledge và cho phép native agent đọc thêm khi cần.

### Context injection theo từng turn

| Turn | Agent | Bootstrap | Phase prompt | Directory |
|---|---|---:|---:|---:|
| 1 | Andrew | 3,401 — Injected | 145 | 32 |
| 2 | Matthew | 3,390 — Injected | 517 | 32 |
| 3 | Matthew | Reused | 376 | 32 |
| 4 | Andrew | Reused | 112 | 31 |
| 5 | Matthew | Reused | 507 | 32 |
| 6 | Andrew | Reused | 112 | 32 |
| 7 | Matthew | Reused | 507 | 32 |

Đơn vị: estimated tokens, không phải provider-measured tokens.

| Bootstrap injection efficiency | Estimated tokens |
|---|---:|
| Nếu inject lại mỗi turn | 23,763 |
| Actual reported injection | 6,791 |
| Estimated repeated injection avoided | 16,972 |
| Bootstrap payload reduction | 71.4% |

So sánh với giả định inject cùng bootstrap ở cả 7 turns. Không phải mức giảm provider tokens hoặc quota đã được benchmark.

### Tổng AE context được ghi nhận

| Component | Estimated tokens |
|---|---:|
| Bootstrap injected | 6,791 |
| Phase prompts | 2,276 |
| Knowledge directory | 223 |
| Total visible injected context | 9,290 |

Con số này không bao gồm toàn bộ MCP responses, native system prompts, global instructions, tool schemas, tool results hoặc native conversation history.

### Knowledge loading

Các bootstrap documents được ghi nhận gồm `ENGINEERING.md`, autonomy, general và security standards. Các knowledge khác như Go guides, testing guides, code-review skill, debugging skill và architecture standards chủ yếu được cung cấp theo cơ chế on-demand.

Có một observability discrepancy: Activity ghi nhận Matthew đọc code-review skill bằng shell command, trong khi Context Composition vẫn có trạng thái `SKIPPED` với lý do không quan sát thấy read. Điều này có thể xuất phát từ giới hạn khả năng quan sát native filesystem reads. Không nên kết luận skill không được sử dụng chỉ dựa vào trạng thái SKIPPED.

## 13. Native environment overhead

| Environment finding | Value |
|---|---|
| Global instructions | `~/AGENTS.md` |
| File size | 143 KB |
| Estimated tokens | 36,608 |
| Location | Nằm phía trên isolated worktree |
| Frontend dependencies | `node_modules` chưa được cài đặt |

Global instructions có kích thước ước tính lớn hơn khoảng 10.8 lần AE bootstrap của một agent. Tuy nhiên, không được cộng thẳng 36,608 tokens vào mọi native request. Chưa có evidence xác nhận provider đã load toàn bộ file, load một phần hay bỏ qua file đó. Việc thiếu `node_modules` cũng không phải blocker hợp lý cho một Markdown-only smoke test.

**Recommendation:** audit native configuration riêng sau khi lưu đầy đủ baseline. Không chỉnh sửa global instructions ngay trong quá trình benchmark.

# Phần V — Delivery & Acceptance

## 14. Delivery evidence — PR #107

Mình đã đọc toàn bộ diff của [PR #107](https://github.com/anvh2/agentic-engineering/pull/107).

| Property | Value |
|---|---|
| PR status | Draft |
| Files changed | 1 |
| Lines added | 35 |
| Lines deleted | 0 |
| Source code changes | None in PR diff |
| Deliverable | Markdown report |
| Final reviewer snapshot | `07f234f` |

File được tạo: `docs/benchmarks/aep-08-smoke-test.md`.

Nội dung bao gồm repository metadata, absolute working directory, deterministic test results và environment blockers. Không có implementation changes trong Go, TypeScript, SQLite, DuckDB hoặc runtime packages.

### Workspace isolation

| Role | Workspace | HEAD |
|---|---|---|
| Developer | `ae-aep-08-assignee-1577005499` | `13ba90f` |
| Reviewer | `ae-aep-08-reviewer-2993637863` | `07f234f` |

Developer giữ detached HEAD tại base commit. Reviewer nhận các delivery snapshots để review.

Các reviewer snapshots được ghi nhận trong Activity:
- Initial review: `93bc459`
- Second review: `e9a8ec1`
- Final review: `07f234f`

Đây là evidence tích cực cho cơ chế isolated workspace và delivery snapshot. Tuy nhiên, chưa phải xác minh toàn bộ workspace isolation security.

## 15. Test evidence trong artifact

| Test category | Reported result |
|---|---|
| Turn durability and session continuity | PASS |
| Requested vs observed model/effort | PASS |
| Persistent session routing and fallback | PASS |
| Request tracing and cold-start detection | PASS |
| Stable identifiers and replay handling | PASS |
| Native acceptance tests | SKIP |
| Autonomous revision E2E test | FAIL — sandbox restriction |

Các deterministic tests được Developer và Reviewer báo cáo PASS. Chúng chưa được mình chạy lại độc lập.

Một số commands trong Activity sử dụng pipeline với `tail`, nên cần kiểm tra test exit status thực sự thay vì chỉ dựa vào exit status của pipeline.

Native acceptance tests bị skip vì yêu cầu explicit live authorization và isolated absolute paths.

E2E test bị block khi bind loopback: `listen tcp4 127.0.0.1:0: bind: operation not permitted`.

Không có đủ evidence để coi sandbox restriction này là application defect.

## 16. Acceptance criteria assessment

Đây là đánh giá độc lập từ dữ liệu hiện có, không phải bản sao nguyên trạng verdict của Reviewer.

| Acceptance criterion | Assessment | Evidence |
|---|---|---|
| AC-1 — Both native harnesses execute | Observed pass | 7 native turns succeeded |
| AC-2 — Exactly 4 turns, 2 sessions | Fail | 7 turns; session count chưa xác minh |
| AC-3 — Original session reuse | Partial | Bootstrap reuse; native IDs chưa đối soát |
| AC-4 — Effective model and effort | Partial | Claude model observed; Codex effective model unknown |
| AC-5 — No unexpected fallback | Unverified | Cần native transport evidence |
| AC-6 — Correct usage and provenance | Incomplete | Execution total thiếu Claude usage |
| AC-7 — No telemetry loss or duplicates | Unverified | Chưa đối soát raw evidence và storage |
| AC-8 — Final APPROVED verdict | Fail | CHANGES_REQUESTED |
| AC-9 — No source code changes | Observed pass | PR107 chỉ chứa Markdown |
| AC-10 — No global configuration changes | Reported pass | Chưa kiểm tra filesystem độc lập |
| AC-11 — Independent runtime verification | Pending | Owner-side evidence audit chưa thực hiện |

Không nên tính một acceptance percentage duy nhất vì các criteria có mức độ quan trọng khác nhau, đồng thời một số criteria chưa có đủ evidence.

# Phần VI — Observability Assessment

## 17. Telemetry coverage

| Telemetry capability | Claude | Codex |
|---|---|---|
| Execution activity | Available | Available |
| Turn duration | Available | Available |
| Context composition | Available | Available |
| Native request details | Available | Not observed |
| Request-level cache information | Available | Not observed |
| Turn-level aggregated usage | Incomplete | Available |
| Effective model | Observed | Unknown in usage span |
| Effective reasoning effort | Unverified | Unverified |
| Provider cost | Incomplete | Unavailable |
| Native session identity | Requires audit | Requires audit |
| Process lifecycle | Requires audit | Requires audit |

### Critical aggregation issue

Execution UI hiển thị 8,153,346 tokens. Con số này khớp với tổng Codex counters được hiển thị: 7,983,360 + 136,925 + 33,061 = 8,153,346.

Claude có 42 native requests nhưng chưa được phản ánh đầy đủ trong execution aggregate. Vì vậy, UI không nên khiến người dùng hiểu rằng 8.15 triệu tokens là complete execution usage.

Có thể đây là việc runtime chủ động loại trừ Claude usage do chưa xác định được cumulative/per-turn scope, thay vì lỗi mất dữ liệu. Cần audit implementation trước khi sửa.

### Expected evidence pipeline

```mermaid
flowchart TD
 A[Native provider evidence: Claude stream / Codex app-server / OTLP] --> B[Normalization and correlation: execution, turn, session, request IDs]
 B --> C[Usage scope: per-request / per-turn / cumulative / unknown]
 C --> D[Persistence: SQLite operational evidence / DuckDB observability]
 D --> E[Aggregation: deduplication / delta calculation / coverage]
 E --> F[Tracer and Execution UI: Complete / Partial / Estimated / Unavailable]
```

Không được sửa aggregation bằng cách cộng tất cả native request tokens và turn totals với nhau. Điều đó có thể double-count cùng một usage.

# Phần VII — Consolidated Findings

## 18. Findings register

Priority dưới đây là đề xuất của mình cho M1, chưa phải owner-approved backlog.

| ID | Priority | Finding | Evidence status |
|---|---|---|---|
| F-01 | P0 | Acceptance criteria không phân định verification ownership | Confirmed |
| F-02 | P0 | Orchestration tiếp tục revise khi blocker nằm ngoài khả năng agent | Confirmed behavior |
| F-03 | P0 | Smoke test không đạt expected execution flow | Confirmed |
| F-04 | P0 | Execution-level usage không bao gồm đầy đủ Claude | Confirmed UI observation |
| F-05 | P0 | Native session continuity chưa được chứng minh đầy đủ | Evidence gap |
| F-06 | P1 | Claude first-request cold start ở cả 3 turns | Confirmed observation |
| F-07 | P1 | Review chạy full race suite cho Markdown-only artifact | Confirmed |
| F-08 | P1 | Deterministic tests bị lặp qua nhiều turns | Confirmed |
| F-09 | P1 | Native context tăng đáng kể qua revision | Confirmed observation |
| F-10 | P1 | Global AGENTS.md có kích thước lớn | Confirmed size; impact unknown |
| F-11 | P1 | Codex effective model chưa rõ trong usage telemetry | Evidence gap |
| F-12 | P1 | Knowledge read không được phản ánh đầy đủ trong Tracer | Observed discrepancy |
| F-13 | P2 | Verification payload vượt giới hạn submission | Confirmed |
| F-14 | P2 | Knowledge document size hiển thị unknown | Confirmed |
| F-15 | P2 | Benchmark quota baseline không được capture chính xác | Confirmed |

### Positive findings

| ID | Capability | Evidence |
|---|---|---|
| P-01 | Native Claude execution | 3 successful turns |
| P-02 | Native Codex execution | 4 successful turns |
| P-03 | Agent collaboration | Handoff, review và revision hoạt động |
| P-04 | Workspace isolation | Separate Developer/Reviewer worktrees |
| P-05 | Delivery snapshots | Reviewer nhận successive snapshots |
| P-06 | Bootstrap reuse | 5 subsequent turns không inject lại bootstrap |
| P-07 | Manifest First | Không thấy full knowledge pack được inject |
| P-08 | Intra-turn caching | Claude request cache hoạt động |
| P-09 | Review quality | Reviewer phát hiện documentation defect thực sự |
| P-10 | Evidence preservation | Attempt history, Activity, Context và Draft PR được giữ lại |

## 19. Root cause classification

Không nên gom tất cả findings thành một lỗi runtime duy nhất.

### Category A — Benchmark design — Đã xác định
Runtime criteria và artifact criteria bị trộn lẫn. Forced revision scenario không được mô tả đủ chặt chẽ.

### Category B — AE orchestration — Đã xác định failure mechanism
Workflow tiếp tục yêu cầu verification và revision mặc dù evidence nằm ngoài phạm vi truy cập của agent. Function-level implementation cần audit.

### Category C — Native harness behavior — Chưa xác định root cause
Claude cold start giữa các turns, context growth, global instructions và persistent transport behavior.

### Category D — Observability — Đã xác định coverage gap
Claude aggregate usage thiếu, Codex effective model unknown, knowledge read discrepancy. Chưa xác định lỗi nằm ở collection, normalization, storage hay presentation.

# Phần VIII — Recommended Remediation Plan

## 20. Phase 1 — Independent evidence audit

**Không chạy thêm native harness ở phase này.** Audit chính xác Attempt 2 và source code của PR83.

| Work item | Expected output |
|---|---|
| Audit acceptance enforcement | Xác định code path tạo additional verification turn |
| Audit review state machine | Xác định cách xử lý APPROVED, UNVERIFIED, BLOCKED và CHANGES_REQUESTED |
| Audit native session lifecycle | Timeline CREATE / RESUME / REUSE / EVICT / FALLBACK |
| Audit Claude raw usage | Xác định request counters, cumulative scope và cache behavior |
| Audit Codex raw usage | Xác định delta aggregation, effective model và reasoning |
| Audit SQLite/DuckDB correlation | Reconcile execution, turns, sessions và request IDs |
| Audit knowledge tracking | Giải thích native skill read nhưng Tracer báo SKIPPED |
| Audit test evidence | Phân biệt deterministic fixture results với live execution evidence |

SQLite, DuckDB và raw native logs cần được đọc theo phương thức an toàn. Không copy live DuckDB/WAL tùy tiện, force unlock hoặc sửa owner database.

## 21. Phase 2 — Correct acceptance ownership

Đề xuất tách ba nhóm verification responsibilities.

| Reviewer — Engineering correctness | Runtime — Deterministic evidence | Director — Human acceptance |
|---|---|---|
| Artifact correctness | Session lifecycle | Benchmark evaluation |
| Scope compliance | Turn count | Provider quota |
| Relevant test evidence | Workspace integrity | Risk acceptance |
| Code quality | Telemetry health | Final decision |

Expected workflow:

```mermaid
flowchart TD
 A[Developer submits] --> B[Reviewer evaluates artifact]
 B --> C{Artifact correct?}
 C -->|No| D[Actionable revision]
 D --> A
 C -->|Yes| E[Runtime verifies available evidence]
 E --> F[Await Director acceptance]
 F --> G{Director decision}
 G -->|Accept| H[Accepted]
 G -->|Reject with guidance| D
```

Đây là proposed workflow, không phải implementation hiện tại.

Đối với M1, cần ưu tiên minimal correction. Không nhất thiết phải xây dựng toàn bộ Delivery Contracts framework ngay trên PR83.

Có thể sửa benchmark để phân tách owner checklist khỏi mandatory agent acceptance criteria trước, sau đó đánh giá xem runtime cần thêm thay đổi nào để xử lý blocked verification an toàn.

## 22. Phase 3 — Telemetry correctness

Expected outcome:
- Claude và Codex usage được ghi nhận theo đúng scope và provenance.
- Execution totals thể hiện rõ coverage đầy đủ hay partial.
- Effective model và effort được hiển thị khi provider thực sự cung cấp.
- Native session continuity được chứng minh bằng IDs và process lifecycle.
- Cache miss được giải thích dựa trên evidence, không suy đoán.
- Không double-count request-level và turn-level usage.

Không xây dựng custom context manager, prompt caching engine hoặc native session reconstruction để giải quyết vấn đề trước khi hiểu native behavior. Điều này giữ đúng nguyên tắc **Native First, Thin Wrapper**.

## 23. Phase 4 — Regression & AgentMock acceptance

Các scenario cần bổ sung hoặc xác minh lại:

- [ ] Reviewer APPROVED artifact nhưng owner criteria chưa verified.
- [ ] Agent báo blocker không thể tự giải quyết.
- [ ] Không tự kích hoạt thêm revision khi thiếu owner evidence.
- [ ] Revision có actionable engineering defect thực sự.
- [ ] Persistent sessions giữ đúng identity giữa các turns.
- [ ] Claude cumulative usage không bị double-count.
- [ ] Execution aggregate hiển thị PARTIAL khi thiếu provider usage.
- [ ] Review verification payload vượt giới hạn.
- [ ] Terminal failure giải phóng workspace leases.

Toàn bộ regression testing ưu tiên AgentMock, protocol fixtures và deterministic tests. Không tiêu thụ thêm Claude/Codex quota trong quá trình fix.

## 24. Phase 5 — AEP-08 Attempt 3

Chỉ thực hiện sau khi audit và regression acceptance hoàn tất.

| Metric | Proposed target |
|---|---|
| Artifact | 1 Markdown file |
| Agent turns | Exactly 4 |
| Native sessions | Exactly 2 |
| Session continuity | Verified for both agents |
| Review rounds | 2 reviews, 1 revision |
| Execution duration | Target ≤5 minutes |
| Full repository test suite | Not required |
| Unexpected fallback | 0 |
| Unexpected telemetry conflicts/loss | 0 |
| Final reviewer verdict | APPROVED |
| Owner verification | Completed independently |
| Provider quota | Baseline and final captured |
| Global configuration | Unchanged |

Target 5 phút là đề xuất operational threshold, không phải giới hạn đã được benchmark chứng minh.

Để đảm bảo đúng 4 turns, Developer phải được yêu cầu rõ ràng không đưa absolute working directory vào submission đầu tiên. Reviewer sẽ yêu cầu bổ sung đúng thông tin đó ở lần review đầu.

Runtime verification checklist không được giao cho Developer hoặc Reviewer nếu họ không có quyền truy cập evidence.

# Phần IX — Milestone M1 Readiness

## 25. Release gates

| Gate | Status |
|---|---|
| Runtime implementation & CI | Reported pass |
| AgentMock acceptance | Reported pass |
| Native Claude compatibility | Partial |
| Native Codex compatibility | Partial |
| Cross-agent collaboration | Observed pass |
| Native session continuity | Unverified |
| Context injection efficiency | Positive |
| Workflow efficiency | Failed |
| Telemetry accuracy & completeness | Incomplete |
| AEP-08 native smoke acceptance | Failed |
| AEP-07 native parity benchmark | Blocked |
| Production packaging & reliability | Pending |

## 26. Recommended execution order

1. Preserve Attempt 2 evidence — Keep PR107 Draft, logs, DB records and worktrees.
2. Independent technical audit — PR83 runtime, native sessions, raw telemetry.
3. Minimal runtime corrections — Only confirmed M1 blockers.
4. AgentMock regression acceptance — No native inference.
5. AEP-08 Attempt 3 — Controlled native smoke test.
6. Independent telemetry verification — Validate metrics against native evidence.
7. AEP-07 / AE-007 benchmark — Human + Native vs AE + Native.
8. Production hardening & packaging — Final M1 release gate.

Không đưa thêm Delivery Management, Harness Advisor, remote monitoring hoặc autonomous objectives vào PR83 ở thời điểm này. Feature freeze vẫn nên được giữ cho đến khi M1 acceptance hoàn tất.

# Phần X — Final Assessment

## 27. Những gì Attempt 2 thực sự chứng minh

AE có khả năng thực thi native agents, quản lý isolated workspaces, điều phối collaboration, tạo delivery snapshots và duy trì một phần context giữa các turns. Đây là foundation tốt.

Tuy nhiên, Attempt 2 cũng cho thấy AE có thể làm tăng lượng công việc của native harness nếu orchestration không phân biệt được engineering defects với verification blockers.

Một native agent thực hiện thành công không đồng nghĩa với một engineering execution thành công.

## 28. Evidence limitations

Báo cáo được tổng hợp từ:

| Source | Status |
|---|---|
| 20 Tracer screenshots | Đã phân tích ở lượt trước |
| Activity export — 684 dòng | Đã đọc và kiểm tra lại |
| Context Composition export — 1,096 dòng | Đã đọc và kiểm tra lại |
| Provider quota observations | Director cung cấp |
| Git worktree output | Director cung cấp |
| PR107 diff | Đã kiểm tra trực tiếp qua GitHub |
| PR83 configuration và previous audit | Historical evidence |
| Raw native logs | Chưa đối soát độc lập |
| Owner SQLite/DuckDB | Chưa audit trực tiếp |
| Exact runtime source code paths | Chưa audit cho failure này |

Các số liệu token trong báo cáo là reported telemetry, chưa được chứng nhận là provider usage chính xác. Baseline quota Claude không đầy đủ. Những nguyên nhân cold start và telemetry coverage gap vẫn là vấn đề cần điều tra, không phải root cause đã được chứng minh.

Mình cũng chưa xác minh toàn bộ 20 ảnh lại từ đầu trong lượt tổng hợp này; phần số liệu hình ảnh kế thừa kết quả scan trước đó.

## 29. Overall verdict

**Agentic Engineering — M1: NOT READY**

| Capability | Assessment |
|---|---|
| Native execution foundation | Promising |
| Context injection strategy | On track |
| Orchestration efficiency | Needs correction |
| Telemetry trustworthiness | Needs verification |
| Native parity benchmark | Not established |

Điều mình quan tâm nhất sau Attempt 2 không phải là 8 triệu cached tokens hay 35 dòng Markdown, mà là câu hỏi:

**Nếu một kỹ sư sử dụng trực tiếp Claude và Codex, liệu họ có cần thực hiện tất cả những bước mà AE vừa điều phối không?**

Trong trường hợp này, nhiều bước verification lặp lại không cần thiết để hoàn thành artifact. Đó chính là khoảng cách giữa implementation hiện tại và core goal của Agentic Engineering.

*Automate the engineer's workflow, not the AI agent's intelligence.*

Bước tiếp theo nên là một đợt **Independent Technical Audit of AEP-08 Attempt 2**, tập trung vào ba trục: **Orchestration Correctness, Native Session Continuity và Telemetry Accuracy**. Chưa chạy lại benchmark, chưa merge PR107 và chưa mở rộng feature scope.
