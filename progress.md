# Tiến độ

## Plan
- Xong: bước 1–4, code bước 5–6.
- Đang chờ: chạy thật với tài khoản Zalo (bước 5–6), cần người dùng quét QR trên máy vào được Zalo.

## Outputs
- `cmd/server`, `cmd/collector`: hai chương trình.
- `internal/{msg,config,store,server,normalize,queue,sender,source,e2e}`.
- `deploy/zalo-server.service`, `deploy/zalo-collector.service`.
- `README.md`, `.env.example`, `Makefile`, `scripts/mutate.py`.

## Decisions
- Dùng `zcago` (bản Go của zca-js) thay vì tự viết lại giao thức Zalo Web.
- Hàng đợi = mỗi tin một file (ghi tạm rồi đổi tên): đơn giản, sống qua khởi động lại, không cần CSDL thứ hai.
- Server chống trùng theo `(group_id, msg_id)`, nên collector được phép gửi lại thoải mái.
- Bọc zcago: `guard()` (recover) + `noErrTransport` (lỗi mạng → 503) + client riêng mỗi lần đăng nhập, vì thư viện panic khi mất mạng.
- SQLite thuần Go (`modernc.org/sqlite`), không cần cgo.

## Open issues
- Chưa chạy thật với Zalo: chưa kiểm được đăng nhập QR, lưu/nạp phiên thật (cookie thật có thể khác giả định `Domain=zalo.me`), định dạng tin thật của từng loại.
- Listener của zcago chạy goroutine riêng: nếu nó panic thì không bắt được, chỉ còn `Restart=always` của systemd.
- Chỉ lấy tin từ lúc collector chạy, không lấy tin cũ.

## Bước tiếp theo
Người dùng chạy trên máy ở Việt Nam: `make build`, điền `.env`, chạy `bin/server` và `bin/collector`, quét `data/qr.png`, gửi 1 tin vào nhóm, kiểm `GET /v1/messages`.
