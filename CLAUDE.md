# CLAUDE.md: quy tắc cho zalo-collector

Đọc `plan.md`, `progress.md`, `checks.md` trước khi làm.

## Quy tắc
- Chỉ viết bằng Go. Hai lệnh: `cmd/server`, `cmd/collector`. Thư viện Zalo: `github.com/amrakk/zcago` (không chính thức).
- Commit với định danh `truongnhan0311` (`truongnhan0311@users.noreply.github.com`), không thêm dòng tác giả Claude. Kiểm trước mỗi commit, không in ra: `git config user.email | grep -q "^truongnhan0311@users.noreply.github.com$"`.
- Kiểm tra bắt buộc trước khi commit: `make test` (gofmt, `go vet`, `go test -race`, chạy với `TZ=Asia/Ho_Chi_Minh`). Đổi logic thì chạy thêm `python3 scripts/mutate.py`.
- Cấu hình mới luôn vào `.env.example` (có giải thích) và `internal/config` (`Check()` cho biến bắt buộc), không viết cứng.
- Collector chỉ ĐỌC Zalo, không gửi tin vào Zalo (giảm nguy cơ khoá tài khoản).
- Không commit `.env`, file phiên Zalo, ảnh QR, CSDL (đã có trong `.gitignore`).

## Công cụ / script
| Lệnh | Làm gì |
|---|---|
| `make test` | gofmt + vet + test -race (TZ Việt Nam) |
| `make build` | ra `bin/server`, `bin/collector` |
| `python3 scripts/mutate.py` | thử phá mã: lần gốc phải qua, một lần phá đối chứng gây lỗi biên dịch, mỗi lần phá khác test phải FAIL; khôi phục và so cây với bản lưu |

## Bài học (đừng lặp lại)
- zcago v0.3.0 PANIC khi không vào được Zalo: (1) đăng nhập QR gọi hàm nil `stopTimeout` (trong goroutine của ta → `guard()` recover được); (2) đăng nhập bằng cookie đọc `response.Status` khi `response == nil`, trong goroutine RIÊNG của thư viện → không recover được, phải dùng `noErrTransport` (đổi lỗi mạng thành phản hồi 503). Mọi lời gọi zcago mới phải đi qua `guard()`. Test: `TestLoginWithoutNetworkReturnsErrorInsteadOfPanicking`.
- zcago mặc định dùng `http.DefaultClient` (không timeout) và gắn jar cookie vào client dùng chung đó: luôn truyền client riêng (`newClient`) cho mỗi lần đăng nhập.
- Jar cookie không trả domain gốc: lưu phiên với `Domain: "zalo.me"` để cookie tới được `wpa.chat.zalo.me`, `id.zalo.me` (test nạp lại bằng đúng `BuildCookieJar` của zcago).
- Zalo gửi `quote.ownerId` dạng SỐ: JSON mẫu trong test phải giống dữ liệu thật, không thì test lỗi giả.
- Mốc giờ trong test viết bằng số phải tự kiểm lại (`date -u -d @…`): từng viết nhầm năm 2025 mà test vẫn qua vì phép lọc "since" quá rộng. Mỗi phép lọc cần cả trường hợp phải RỖNG.
- Test "quay lại gửi theo lô" phải chạy trong CÙNG một lần `Run`: khởi động lại sender thì trạng thái tự về mặc định, che lỗi.
- Gài lỗi trong `mutate.py` không được tạo biến không dùng (Go báo lỗi biên dịch → tưởng test yếu). Bộ nhận diện dùng `[build failed]`/`[setup failed]`.
- Mốc giờ lưu dạng mili giây Unix (INTEGER), không lưu chuỗi giờ địa phương; trả ra luôn UTC. Tìm chữ dùng LIKE: thoát `\`, `%`, `_`.
- zcago v0.3.0 có data race (`internal/httpx.executeRequest` ghi `client.CheckRedirect` từ nhiều goroutine). Test đi qua đăng nhập zcago tự bỏ qua khi `-race` (`raceEnabled`) và `make test` chạy lại chúng không `-race`. Không coi đó là race của code mình, nhưng race mới trong code mình thì phải sửa.
- Trong Makefile KHÔNG nối `go test … | grep`: ống che mã thoát, test hỏng vẫn "qua". Đã thử: bỏ ống thì test hỏng làm `make test` thoát 2.
- Lệnh shell dài có heredoc chứa chữ "xoá" có thể bị trình kiểm an toàn chặn: ghi file bằng công cụ Write.
