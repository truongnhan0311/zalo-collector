# zalo-collector

Lấy tin nhắn các nhóm Zalo mà một tài khoản **cá nhân** đang tham gia, gửi về server của bạn, lưu SQLite.
Viết bằng Go, gồm hai chương trình:

```
[Zalo] <-websocket- [collector] --HTTP POST + hàng đợi trên đĩa--> [server] --> SQLite
```

- **collector**: đăng nhập Zalo bằng mã QR (thư viện không chính thức [`zcago`](https://github.com/amrakk/zcago), bản Go của `zca-js`), lưu phiên để lần sau không phải quét lại, nghe tin nhóm, xếp vào hàng đợi trên đĩa, gửi về server theo lô. Server tắt hay mất mạng thì tin vẫn nằm trong hàng đợi, không mất.
- **server**: nhận tin (`POST /v1/messages`), không lưu trùng, cho tra cứu (`GET /v1/messages`, `GET /v1/groups`).

> **Cảnh báo.** Đây không phải API chính thức của Zalo. Dùng nó là vi phạm điều khoản Zalo, tài khoản có thể bị khoá,
> và thư viện có thể hỏng khi Zalo đổi giao thức. Nên dùng **tài khoản phụ**, chạy collector ở **mạng Việt Nam ổn định**,
> và báo cho thành viên nhóm biết tin nhắn được lưu lại.
> Collector chỉ **đọc**, không gửi tin nào vào Zalo.
> Mỗi tài khoản chỉ một phiên Zalo Web nghe được tại một thời điểm: mở Zalo Web trên trình duyệt sẽ làm collector bị ngắt (nó tự kết nối lại sau).

## Cài đặt

Cần Go 1.26 trở lên (Go tự tải đúng bản khi build nếu máy có Go cũ hơn).

```bash
git clone https://github.com/truongnhan0311/zalo-collector && cd zalo-collector
make build          # ra bin/server và bin/collector
cp .env.example .env
```

Điền `.env` (giải thích từng biến có trong `.env.example`). Tối thiểu:

```bash
openssl rand -hex 32   # dán vào SERVER_TOKEN
```

## Chạy

```bash
./bin/server            # đọc .env
./bin/collector         # đọc .env; dùng -env đường/dẫn/.env để chọn file khác
```

Lần đầu (hoặc khi phiên hết hạn) collector ghi log `QR LOGIN REQUIRED` và lưu ảnh QR ở `ZALO_QR_PATH`
(mặc định `data/qr.png`). Mở ảnh đó, quét bằng app Zalo trên điện thoại, xác nhận. Mã QR hết hạn sau khoảng 100 giây
thì tự tạo mã mới vào cùng file. Đăng nhập xong, phiên được lưu ở `ZALO_SESSION_FILE` (quyền 0600, **giữ kín**:
ai có file này là vào được tài khoản).

Máy chủ không có màn hình: tải ảnh QR về máy mình (ví dụ `scp server:zalo-collector/data/qr.png .`) rồi quét.

Chỉ lấy một số nhóm: đặt `GROUP_ALLOWLIST=mã_nhóm_1,mã_nhóm_2`. Mã nhóm xem ở `GET /v1/groups` sau khi đã có tin.

## API

Mọi đường dẫn `/v1/*` cần header `Authorization: Bearer <SERVER_TOKEN>`.

| Phương thức | Đường dẫn | Mô tả |
|---|---|---|
| GET | `/healthz` | Kiểm tra sống, không cần token |
| POST | `/v1/messages` | Nhận mảng tin (tối đa 1000). Tin trùng `(group_id, msg_id)` được bỏ qua. Trả `{"received":n,"inserted":m}` |
| GET | `/v1/messages` | Tin mới nhất trước. Tham số: `group_id`, `sender_id`, `q` (tìm chữ), `since`, `before` (RFC3339 hoặc mili giây Unix; dùng `before` = `sent_at` của tin cuối để lấy trang sau), `limit` (mặc định 100, tối đa 500), `raw=1` (kèm JSON gốc của Zalo) |
| GET | `/v1/groups` | Các nhóm đã có tin: số tin, tin cuối, tên nhóm |

Ví dụ:

```bash
curl -H "Authorization: Bearer $SERVER_TOKEN" "http://127.0.0.1:8080/v1/messages?q=báo%20giá&limit=20"
```

Một tin nhắn:

```json
{
  "msg_id": "7001", "group_id": "g42", "group_name": "Nhóm A",
  "sender_id": "111", "sender_name": "Lan", "is_self": false,
  "type": "text", "text": "Xin chào",
  "attachments": [{"kind": "photo", "url": "https://...", "thumb": "https://..."}],
  "quote_msg_id": "6999",
  "sent_at": "2026-12-01T03:00:00Z", "received_at": "2026-12-01T03:00:01Z"
}
```

`type`: `text`, `photo`, `sticker`, `gif`, `file`, `link`, `video`, `voice`, `location`, `poll`, … loại lạ là `other`
(JSON gốc luôn được giữ, xem bằng `raw=1`). Mốc giờ luôn là UTC. Bản này chỉ lưu đường dẫn tệp, không tải tệp về.

## Chạy nền bằng systemd

Xem `deploy/`. Sửa đường dẫn và user trong hai file `.service`, rồi:

```bash
sudo cp deploy/*.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now zalo-server zalo-collector
journalctl -u zalo-collector -f     # xem log, chờ dòng QR LOGIN REQUIRED lần đầu
```

`Restart=always` là lớp bảo vệ cuối: nếu thư viện Zalo hỏng ở chỗ không bắt được, systemd khởi động lại;
tin đang chờ vẫn ở hàng đợi trên đĩa.

## Xử lý sự cố

| Hiện tượng | Nguyên nhân / cách xử lý |
|---|---|
| Log lặp `QR LOGIN REQUIRED` | Phiên hết hạn hoặc bị đăng xuất: quét lại QR |
| `zalo session ended, reconnecting` | Mất mạng, Zalo ngắt, hoặc ai đó mở Zalo Web cùng tài khoản. Tự kết nối lại, thời gian chờ tăng dần tới `MAX_BACKOFF` |
| `send failed, will retry` | Server tắt hoặc sai token (HTTP 401). Tin vẫn trong `QUEUE_DIR/pending` |
| File trong `QUEUE_DIR/dead` | Server từ chối hẳn tin đó (dữ liệu sai). Xem file để tìm nguyên nhân |
| `zcago panic` trong log | Lỗi của thư viện Zalo đã được chặn lại, collector tự thử lại |

## Phát triển

```bash
make test                   # gofmt + go vet + go test -race, chạy với TZ=Asia/Ho_Chi_Minh
python3 scripts/mutate.py   # thử phá mã: gài lỗi, test phải bắt được
```
