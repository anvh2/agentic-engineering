# Tóm tắt cho nhà sáng lập: Antra sau chu kỳ nghiên cứu thứ hai

Ngày 16/12/2026. Dựa trên Antra master `51554ae5` (sau khi #207, #212, #213 đã merge), kiểm thử chạy trên Linux, và nghiên cứu web ngày 14-15/12/2026. Đây là **đề xuất**: bạn quyết định hướng đi qua các PDR (bản ghi quyết định sản phẩm) trong `strategy/pdrs.md`. Chi tiết và nguồn: `strategy/strategy-proposal.md`, `audit/audit-report.md`, `market/market-landscape.md`, `users/`.

Nhãn: **Sự thật** (đã kiểm chứng trong code, nguồn chính thức hoặc test), **Bằng chứng** (số liệu bên thứ ba, có ghi ai tài trợ), **Suy luận** (lập luận của lab), **Giả thuyết** (cần kiểm chứng), **Đề xuất**.

## 1. Antra đang ở đâu?

- **Lõi kỹ thuật vững (Sự thật).** Luồng issue → Developer → Reviewer độc lập → chỉ người nghiệm thu → draft PR hoạt động và được test kỹ. Trên Linux: race test 688 pass, 20 fail, 4 skip (20 lỗi đều ở hai package chỉ chạy trên macOS); 253/253 integration test pass; lint sạch; độ phủ test của code viết tay 75,4%. Migration có backup, delivery idempotent (chạy lại không tạo trùng), khôi phục sau crash có test.
- **Bản alpha chưa phát hành được (Sự thật).** Ba lỗi High: lần chạy đầu xóa sạch dữ liệu của database cũ mà không báo (A-01); khi mở app từ Finder có thể không tìm thấy `gh` nên không tạo được draft PR (A-02, cần kiểm 5 phút trên Mac); file cài DMG chưa ký, bundle id sai (A-03). Thêm: danh sách "Get started" báo xong trước khi Execute chạy được (A-20), lỗi không hiện ra cho người dùng (A-05), app gợi ý ngân sách HARD trong khi HARD chặn mọi lượt Codex (A-06).
- **Chưa có người dùng ngoài bạn, chưa chạy native trên master mới.**
- **Tài liệu đã chuẩn hóa** trên branch `docs/consolidate-2026-12`, **chưa merge** (97 file, hơn 20 chỗ tài liệu sai so với code đã được sửa (danh sách trong `docs-pr/discrepancies.md`), 0 link hỏng, đã qua review độc lập).

## 2. Thị trường thực sự cần gì?

- **Kiểm chứng, không phải sinh code (Bằng chứng).** Thử nghiệm ngẫu nhiên của METR 2025: dev giàu kinh nghiệm chậm hơn 19% khi dùng AI nhưng tưởng mình nhanh hơn 20% (n=16). Faros AI (số liệu do chính nhà cung cấp công bố): PR merge tăng 98%, thời gian review tăng 91%. Sonar (do nhà cung cấp tài trợ): 53% dev dành nhiều thời gian review hơn viết. 46% không tin độ chính xác của AI (Stack Overflow 2025).
- **Phần lớn chỉ dùng một agent (Bằng chứng).** 69% chỉ chạy một agent, 68% thích setup một agent dễ đoán (khảo sát nhanh của Stack Overflow, 5/2026, n=1.100, không công bố phương pháp). Một agent viết cộng một agent review có bị coi là "nhiều agent" hay không thì chưa biết (Giả thuyết H6).
- **Giới hạn gói (usage limit) là chi phí đau nhất (Bằng chứng).** Khoảng 30% đã chạm giới hạn; một số người dùng gói Max kể là hết hạn mức tuần trong 1-2 ngày (bài viết cộng đồng).
- **Chạy nhiều agent song song đã thành tính năng miễn phí (Bằng chứng, nhận định "hàng phổ thông" là Suy luận).** Anthropic, OpenAI, GitHub, Grok Build và ít nhất năm app mã nguồn mở đều có. Các công ty chỉ bán orchestrator đã đóng cửa hoặc bị mua (Terragon, Vibe Kanban, Conductor).
- **Review chéo model đã có sẵn (Sự thật).** Plugin Codex chính thức của OpenAI cho Claude Code có `/codex:review` và một cổng tùy chọn chặn Claude cho tới khi sửa xong góp ý của Codex; GitHub Agent HQ giao một issue cho Copilot, Claude và Codex; Anthropic có Claude Approvals (beta) để đặt luật duyệt trên GitHub.

## 3. Cơ hội lớn nhất của Antra là gì?

**Suy luận:** chạy native và review chéo model không còn là điểm khác biệt. Khoảng trống còn lại hẹp nhưng rõ: **một quyết định nghiệm thu của con người gắn đúng vào snapshot đã được review độc lập, kèm một hồ sơ bằng chứng cho mỗi thay đổi, dùng được với nhiều nhà cung cấp** (handoff, kết luận của reviewer, lệnh thực sự chạy, chi phí, thời điểm và ghi chú nghiệm thu), có trước khi PR tồn tại. Lab không tìm thấy sản phẩm nào làm đủ điều này (không tìm thấy chưa chắc là không có; Augment Intent và Entire là hai sản phẩm gần nhất cần xem tận tay). Antra đã ghi phần lớn hồ sơ này trên máy, nhưng chưa xuất ra được, chưa ghi chi phí Codex, không lưu ai nghiệm thu ngoài "người dùng trên máy", và chưa bắt buộc reviewer khác nhà cung cấp.

**Đề xuất** định vị: **Antra là "bàn nghiệm thu" cho công việc của agent**, một lớp kiểm chứng và nghiệm thu, không phải một tổ chức agent hay hệ điều phối (control plane). Đây là một cược có giới hạn 90 ngày, có tiêu chí dừng đặt trước (mục 6).

## 4. Nên phục vụ ai trước?

**Đề xuất:** developer giàu kinh nghiệm đã trả tiền cho cả Claude và Codex, dùng macOS, trọng tâm là staff engineer và tech lead dùng Antra cho việc họ tự giao (điểm phù hợp 4,25/5, phần lớn là suy luận từ dữ liệu thứ cấp). Một số người đã tự nối Codex để review Claude bằng tay (vài bài cộng đồng), họ tự quyết định mua, và khớp với Antra hiện tại. Rủi ro: họ là thiểu số, có lựa chọn miễn phí (plugin Codex), macOS chỉ khoảng 33% dev, và Antra có thể tốn hạn mức gói hơn chạy native (đo trước #207 và chỉ với Claude: 1,1-2,9 lần token, 1,45-1,81 lần chi phí). Nhóm thứ hai để kiểm chứng, chưa xây cho họ: freelancer làm cho khách hàng, trưởng nhóm delivery ở công ty outsourcing Việt Nam, và tech lead/quản lý kỹ thuật (nhóm có nhu cầu đội nhóm).

## 5. Nên đầu tư vào đâu tiếp theo?

Mục tiêu M2 đề xuất: **"chứng minh việc nghiệm thu đáng tin"**, không phải thêm Lead agent.
1. **Ngay (2-3 tuần):** sửa các điều kiện bắt buộc của alpha để người mới nghiệm thu được thay đổi đầu tiên trong 30 phút (A-01, A-02, A-03 tối thiểu, A-05, A-06, A-07, A-20, CI trên tag, một lần chạy native có ghi lại, cần bạn duyệt chi phí). Chạy Benchmark V1.1 sau khi sửa theo F-002.
2. **Song song:** khoảng 34 phỏng vấn (12-15 nhóm ưu tiên, 8 freelancer, 5 trưởng nhóm delivery Việt Nam, 6 tech lead/quản lý), một khảo sát có câu hỏi giá (mục tiêu 150 câu trả lời hợp lệ). Bộ câu hỏi đã sẵn trong `users/validation-kit.md`.
3. **Ngày 31-60:** thử nghiệm 2 tuần với 8 người trên issue thật của họ, mỗi issue chạy với reviewer khác nhà cung cấp và reviewer cùng nhà cung cấp để so sánh (tối đa 48 lần chạy trả phí). Song song xây: màn hình nghiệm thu tóm tắt (test đã chạy trên snapshot, reviewer nói gì bên cạnh lệnh thực sự chạy, phạm vi và chi phí); gợi ý reviewer khác nhà cung cấp kèm cảnh báo; ghi lý do khi mở lại issue; ước tính chi phí Codex.
4. **Sau:** xuất hồ sơ bằng chứng lên draft PR; công bố một benchmark đăng ký trước về review chéo nhà cung cấp.

North Star đề xuất: **số thay đổi được nghiệm thu đáng tin mỗi người dùng mỗi tuần** (một agent khác đã duyệt, được nghiệm thu, không bị mở lại trong 14 ngày). Đo được ngay hôm nay bằng một truy vấn chỉ đọc, có trễ 14 ngày.

## 6. Nên dừng làm gì?

- Dừng gọi chạy native và review chéo model là điểm khác biệt.
- Hoãn Lead agent và giao việc tự động (#193), Director Desk, phân loại rủi ro (#194) và review chọn lọc (#195); chỉ ghi log ở chế độ shadow khi đã có bản ghi lỗi. Lý do: chưa thấy người dùng đòi, thị trường đông, và chi phí của Antra có thể nhân lên.
- Không thêm tính năng cho Director chat cho tới khi Anthropic trả lời về việc dùng Agent SDK trên đăng nhập gói thuê bao.
- Không refactor lớn, kể cả đổi máy trạng thái của workflow, trước khi xong alpha và kiểm chứng.

**Tiêu chí dừng đặt trước** (trong `users/validation-kit.md` §5): dừng hướng A nếu 4 hoặc ít hơn trên 15 người nhóm ưu tiên coi kiểm chứng là nỗi đau top 2, hoặc thời gian kiểm tra trung vị dưới 3 phút; hoặc nếu góp ý của reviewer khác nhà cung cấp được đánh giá là thật ở dưới 10% issue, hoặc không khác gì reviewer cùng nhà cung cấp, hoặc chỉ 0-1 trên 8 người dùng tiếp. Nếu khoảng giá chấp nhận được dưới 8 USD/tháng, hoặc từ 60% người coi phần hạn mức tốn thêm là không chấp nhận được, thì giảm số request phải làm trước mọi lần ra mắt. Nếu dạng app desktop là lý do bỏ dùng chính của từ 50% người thử, thì thử dạng dòng lệnh hoặc plugin (PDR-020).

## 7. Cần chốt gì trước khi bắt đầu M2?

1. **Hướng đi (PDR-001):** lớp nghiệm thu và bằng chứng trong 90 ngày (đề xuất), hay giữ hướng tổ chức agent như M2 hiện tại.
2. **Nhóm người dùng đầu tiên (PDR-002)** và **mục tiêu M2 (PDR-003)**.
3. **Dữ liệu cũ khi chạy alpha lần đầu (PDR-010):** đề xuất dùng thư mục dữ liệu mới.
4. **Đối tượng alpha và ký app (PDR-011):** nội bộ với chữ ký ad-hoc trước; Developer ID (tài khoản trả phí) trước khi có tester bên ngoài.
5. **Ngân sách trả phí:** một lần chạy native nghiệm thu, Benchmark V1.1 sau khi sửa F-002 (PDR-015), và tùy chọn A/B kiến thức (PDR-016).
6. **Hỏi Anthropic bằng văn bản (PDR-008)** về việc app desktop chạy `claude -p` trên đăng nhập gói của người dùng và về Agent SDK cho chat.
7. **Nơi lưu tài liệu nghiên cứu (PDR-018):** lab đã mở hai draft PR, #214 (tài liệu) và #215 (nghiên cứu này, trong `docs/research/`); bạn chọn giữ chỗ này hay chỗ khác, và merge vẫn chờ bạn đồng ý.
8. **Kế hoạch kiểm chứng (PDR-005):** thời gian cho khoảng 34 phỏng vấn, ngân sách quà cảm ơn khoảng 1.600-2.200 USD cộng 500 USD bốc thăm khảo sát, mức trần cho 48 lần chạy thử trả phí, và duyệt mọi bài đăng hay tin nhắn tuyển người.

Lab cũng gộp các quyết định còn treo từ chu kỳ 1 (DQ-01 đến DQ-08, F-002) vào PDR-015 đến PDR-019, và thứ tự M2 cũ (DQ-07) vào PDR-003, để bạn chỉ phải đọc một danh sách.

## Những gì lab chưa biết

Có ai trả tiền cho một lớp nghiệm thu trên gói thuê bao hay không; reviewer khác nhà cung cấp có bắt được nhiều lỗi thật hơn hay không; bao nhiêu dev trả tiền cả Claude lẫn Codex; dev có chấp nhận app desktop cho việc này không; Antra chạy native thế nào trên master mới. Kế hoạch 30/60/90 ngày trong `strategy/strategy-proposal.md` §7 trả lời các câu này với tiêu chí dừng đặt trước.
