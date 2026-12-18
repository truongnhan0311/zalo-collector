# Kiểm tra

bước | yêu cầu | verdict | evidence
---|---|---|---
1 | `make test` (gofmt, vet, test -race, TZ=Asia/Ho_Chi_Minh) qua | pass | 9 gói `ok`; test đăng nhập mất mạng chạy ở lượt không -race (race nằm trong zcago); làm hỏng test thì `make test` thoát 2
1 | build ra 2 chương trình không cần cgo | pass | `make build` → `bin/server`, `bin/collector` (CGO_ENABLED=0)
2 | sai/thiếu token → 401; `/healthz` không cần token | pass | `TestAuthRequired`; curl thật: `no auth: 401`
2 | gửi lại cùng tin không nhân đôi, không ghi đè | pass | `TestInsertSkipsDuplicates`, `TestPostThenQuery` (`inserted:0` lần 2)
2 | lọc theo nhóm/người gửi/chữ/since/before/limit; `%` `_` là chữ thường | pass | `TestListFiltersAndOrder`, `TestPostThenQuery` (có trường hợp phải rỗng)
2 | giờ lưu/trả về UTC, so theo thời điểm chứ không theo chuỗi | pass | `TestTimesComparedAsInstantsNotLocalStrings`; curl thật: `+07:00` vào → `Z` ra
2 | dữ liệu sai → 400, quá 1000 tin → 413, không lưu gì | pass | `TestPostRejectsBadInput`
3 | chuẩn hoá văn bản, file, ảnh không tiêu đề, sticker, loại lạ, tin của mình | pass | `internal/normalize` 7 test
4 | server lỗi (503/401/429) hoặc không tới được → tin ở lại hàng, gửi khi server lên | pass | `TestServerDownThenUpLosesNothing`, `TestServerUnreachable`, e2e
4 | tin bị từ chối → chỉ tin đó vào `dead/`, tin khác vẫn tới, rồi quay lại gửi theo lô | pass | `TestRejectedMessageGoesToDeadOthersDelivered` (đếm đúng 6 yêu cầu)
4 | hàng đợi giữ thứ tự, còn nguyên sau khởi động lại, bỏ qua file hỏng/file tạm | pass | `internal/queue` 3 test
4 | nối thật chuẩn hoá → hàng đợi → sender → server → SQLite | pass | `internal/e2e` (server "chưa lên" lúc đầu)
5 | lưu phiên quyền 0600, nạp lại đủ cookie cho chat/wpa/id.zalo.me | pass | `TestSessionRoundTripRestoresCookiesForAllZaloHosts`
5 | chỉ lấy tin nhóm, lọc theo `GROUP_ALLOWLIST`; lỗi ghi hàng đợi không bị nuốt | pass | `TestHandleFiltersGroups`, `TestHandlePropagatesEmitError`
5 | mất mạng khi đăng nhập (QR và cookie) → trả lỗi, không panic | pass | `TestLoginWithoutNetworkReturnsErrorInsteadOfPanicking` (trước khi sửa: panic ở cả hai đường)
5 | đăng nhập QR thật, nhận tin nhóm thật, tin tới server | unresolved | chưa có: máy chạy thử không vào được Zalo (`id.zalo.me` bị chặn), cần người dùng quét QR
6 | collector thật không chết khi không vào được Zalo, thử lại với thời gian chờ tăng | pass | chạy `bin/collector` 25 giây: thử lại 5s → 10s, thoát sạch khi nhận SIGINT
6 | tắt mạng 1 phút khi đang nghe thật, tin sau đó vẫn tới | unresolved | cần tài khoản thật
— | test bắt được lỗi thật (thử phá mã) | pass | `scripts/mutate.py`: lần gốc qua, đối chứng lỗi biên dịch nhận đúng, 18/18 lỗi gài bị bắt, khôi phục sạch
