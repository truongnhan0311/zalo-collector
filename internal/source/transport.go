package source

import (
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"time"
)

// noErrTransport đổi lỗi mạng thành phản hồi 503.
//
// zcago v0.3.0 đọc resp.Status khi Request trả lỗi (resp = nil) ở đường đăng nhập bằng cookie,
// trong goroutine của chính thư viện: lỗi mạng làm cả tiến trình panic, không recover được từ ngoài.
// Có phản hồi 503 thì thư viện tự báo "đăng nhập lỗi" như bình thường.
type noErrTransport struct{ base http.RoundTripper }

func (t noErrTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)
	if err == nil {
		return resp, nil
	}
	if req.Context().Err() != nil {
		return nil, err // bị huỷ chủ động: giữ nguyên lỗi
	}
	msg := fmt.Sprintf("network error: %v", err)
	return &http.Response{
		Status:        "503 " + msg,
		StatusCode:    http.StatusServiceUnavailable,
		Proto:         "HTTP/1.1",
		ProtoMajor:    1,
		ProtoMinor:    1,
		Header:        http.Header{"Content-Type": {"text/plain"}},
		Body:          io.NopCloser(strings.NewReader(msg)),
		ContentLength: int64(len(msg)),
		Request:       req,
	}, nil
}

// newClient tạo HTTP client riêng cho mỗi lần đăng nhập. Mặc định zcago dùng http.DefaultClient
// (không có timeout) và gắn jar cookie vào chính client dùng chung đó.
func newClient(base http.RoundTripper) *http.Client {
	if base == nil {
		base = http.DefaultTransport.(*http.Transport).Clone()
	}
	jar, _ := cookiejar.New(nil)
	// Timeout chỉ áp cho yêu cầu HTTP và lúc mở websocket, không cắt kết nối websocket đang chạy.
	return &http.Client{Transport: noErrTransport{base}, Jar: jar, Timeout: 60 * time.Second}
}
