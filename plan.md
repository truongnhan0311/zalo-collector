# Kế hoạch: zalo-collector (toàn bộ bằng Go, dùng zcago)

Mục tiêu: một tiến trình đăng nhập tài khoản Zalo cá nhân bằng QR, nghe tin nhắn các nhóm và gửi về server Go qua HTTP.
Thư viện: `github.com/amrakk/zcago` v0.3.0, bản Go của zca-js (MIT).
Rủi ro (người dùng đã chấp nhận): vi phạm điều khoản Zalo, tài khoản có thể bị khoá, thư viện có thể hỏng khi Zalo đổi giao thức.
Đã cân nhắc Zalo OA: OA không đọc được các nhóm có sẵn, nên không dùng.

## Kiến trúc
```
[Zalo] <-websocket- [collector (Go, zcago)] --HTTP POST, hàng đợi trên đĩa--> [server (Go)] --> SQLite
```

## Các bước
| # | Bước | File | Kiểm tra (check) | Trạng thái |
|---|---|---|---|---|
| 1 | Khung repo, `.env.example`, `Makefile` | `go.mod`, `cmd/*`, `.env.example` | `make test` qua | xong |
| 2 | Server: POST/GET, token, SQLite, chống trùng | `cmd/server`, `internal/server`, `internal/store` | test: lưu, trùng, 401, lọc, LIKE | xong |
| 3 | Chuẩn hoá tin zcago | `internal/normalize` | test văn bản, ảnh, file, sticker, tin của mình, ts lỗi | xong |
| 4 | Hàng đợi trên đĩa + gửi có thử lại | `internal/queue`, `internal/sender` | test: server tắt rồi bật, không mất tin, tin lỗi vào dead | xong |
| 5 | Đăng nhập QR, lưu phiên, nghe nhóm, lọc nhóm | `cmd/collector`, `internal/source` | test lưu/nạp phiên, lọc nhóm, mất mạng không panic; **chạy thật với tài khoản Zalo: chưa** | code xong, chờ chạy thật |
| 6 | Tự kết nối lại, systemd, README | `deploy/`, `README.md` | collector thật chạy 25 giây khi không vào được Zalo: không chết, thử lại 5s→10s… | xong (trừ tắt mạng khi đang nghe thật) |

Bước 5–6 chạy thật cần người dùng quét QR bằng điện thoại, trên máy vào được Zalo.

## Chưa làm ở bản đầu
Tải về file đính kèm (chỉ lưu link), gửi tin vào Zalo, giao diện web, lấy lại tin cũ trước khi collector chạy.
