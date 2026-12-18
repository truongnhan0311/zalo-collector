// Package source đăng nhập Zalo (tài khoản cá nhân, qua thư viện không chính thức zcago),
// nghe tin nhắn nhóm và chuyển cho Emit.
package source

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/amrakk/zcago"
	zapi "github.com/amrakk/zcago/api"
	"github.com/amrakk/zcago/model"
	"github.com/amrakk/zcago/session"
)

// guard chạy f và đổi panic thành lỗi: zcago v0.3.0 panic (con trỏ nil) khi không vào được Zalo
// lúc đăng nhập QR; không chặn thì mất mạng một lần là collector chết.
func guard[T any](what string, f func() (T, error)) (out T, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%s: zcago panic: %v", what, r)
		}
	}()
	return f()
}

// cookieURLs là các địa chỉ Zalo cần cookie; gom cookie của tất cả để lưu phiên.
var cookieURLs = []string{
	"https://chat.zalo.me/",
	"https://wpa.chat.zalo.me/",
	"https://id.zalo.me/",
	"https://zalo.me/",
}

// SaveSession lưu phiên đăng nhập (imei, user agent, cookie) để lần sau không phải quét QR.
// File chứa quyền đăng nhập tài khoản: quyền 0600.
func SaveSession(path string, imei, userAgent, language string, jar http.CookieJar) error {
	seen := map[string]bool{}
	var cookies []*http.Cookie
	for _, raw := range cookieURLs {
		u, _ := url.Parse(raw)
		for _, c := range jar.Cookies(u) {
			if seen[c.Name] {
				continue
			}
			seen[c.Name] = true
			// Jar không trả domain gốc: lưu dạng cookie của cả miền zalo.me để mọi máy con đều nhận.
			cookies = append(cookies, &http.Cookie{Name: c.Name, Value: c.Value, Domain: "zalo.me", Path: "/"})
		}
	}
	if len(cookies) == 0 {
		return errors.New("không có cookie nào để lưu")
	}
	cu := zcago.NewHTTPCookie(cookies)
	lang := language
	cred := zcago.NewCredentials(imei, cu, userAgent, &lang)
	b, err := json.MarshalIndent(cred, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// LoadSession đọc phiên đã lưu; trả nil nếu chưa có.
func LoadSession(path string) (*zcago.Credentials, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var c zcago.Credentials
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("phiên hỏng: %w", err)
	}
	if !c.IsValid() || c.Cookie == nil {
		return nil, errors.New("phiên thiếu imei/cookie/userAgent")
	}
	return &c, nil
}

// GroupNamer tra tên nhóm.
type GroupNamer interface {
	GroupName(ctx context.Context, groupID string) string
}

// Zalo là nguồn tin từ Zalo.
type Zalo struct {
	SessionFile string
	QRPath      string
	Allow       map[string]bool // rỗng = mọi nhóm
	Emit        func(model.GroupMessage, string) error
	MinBackoff  time.Duration
	MaxBackoff  time.Duration
	Log         *slog.Logger
	Transport   http.RoundTripper // nil = mặc định; test dùng để giả lập mất mạng
}

// Run đăng nhập và nghe tin tới khi ctx bị huỷ; mất kết nối thì đăng nhập lại với thời gian chờ tăng dần.
func (z *Zalo) Run(ctx context.Context) error {
	backoff := z.MinBackoff
	for {
		started := time.Now()
		err := z.runOnce(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if time.Since(started) > 10*time.Minute {
			backoff = z.MinBackoff // đã chạy ổn một lúc: lỗi lần này không tính dồn
		}
		z.Log.Warn("zalo session ended, reconnecting", "error", err, "in", backoff.String())
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
		backoff = min(backoff*2, z.MaxBackoff)
	}
}

func (z *Zalo) runOnce(ctx context.Context) error {
	api, err := z.login(ctx)
	if err != nil {
		return fmt.Errorf("đăng nhập: %w", err)
	}
	names := &nameCache{api: api, ttl: time.Hour, entries: map[string]nameEntry{}}

	ln := api.Listener()
	if _, err := guard("listener.Start", func() (struct{}, error) { return struct{}{}, ln.Start(ctx, true) }); err != nil {
		return fmt.Errorf("mở kết nối nghe: %w", err)
	}
	defer ln.Stop()
	z.Log.Info("listening for group messages", "groups", len(z.Allow))

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ln.Connected():
			z.Log.Info("zalo websocket connected")
		case ci := <-ln.Disconnected():
			z.Log.Warn("zalo websocket disconnected", "code", ci.Code, "reason", ci.Reason)
		case ci := <-ln.Closed():
			return fmt.Errorf("kết nối đóng: mã %d %s", ci.Code, ci.Reason)
		case err := <-ln.Error():
			z.Log.Error("zalo listener error", "error", err)
		case m, ok := <-ln.Message():
			if !ok {
				return errors.New("kênh tin nhắn đã đóng")
			}
			if err := z.Handle(ctx, m, names); err != nil {
				// Không ghi được vào hàng đợi (đĩa đầy…): dừng để không âm thầm mất tin.
				return fmt.Errorf("xử lý tin: %w", err)
			}
		}
	}
}

// Handle lọc tin nhóm theo danh sách cho phép rồi chuyển cho Emit.
func (z *Zalo) Handle(ctx context.Context, m model.Message, names GroupNamer) error {
	gm, ok := m.(model.GroupMessage)
	if !ok {
		return nil // tin nhắn 1-1: không lấy
	}
	if len(z.Allow) > 0 && !z.Allow[gm.ThreadID()] {
		return nil
	}
	return z.Emit(gm, names.GroupName(ctx, gm.ThreadID()))
}

func (z *Zalo) login(ctx context.Context) (zcago.API, error) {
	zl := zcago.NewZalo(zcago.WithCheckUpdate(false), session.WithHTTPClient(newClient(z.Transport)))
	cred, err := LoadSession(z.SessionFile)
	if err != nil {
		z.Log.Warn("saved session unusable, falling back to QR", "error", err)
	}
	if cred != nil {
		api, err := guard("Login", func() (zcago.API, error) { return zl.Login(ctx, *cred) })
		if err == nil {
			z.Log.Info("logged in with saved session", "uid", api.GetOwnID())
			z.save(api)
			return api, nil
		}
		z.Log.Warn("login with saved session failed, falling back to QR", "error", err)
	}
	if err := os.MkdirAll(filepath.Dir(z.QRPath), 0o700); err != nil {
		return nil, err
	}
	z.Log.Warn("QR LOGIN REQUIRED: open the QR image and scan it with the Zalo app on your phone", "qr", z.QRPath)
	api, err := guard("LoginQR", func() (zcago.API, error) {
		return zl.LoginQR(ctx, &zcago.LoginQROption{QRPath: z.QRPath}, nil)
	})
	if err != nil {
		return nil, err
	}
	os.Remove(z.QRPath)
	z.Log.Info("logged in with QR", "uid", api.GetOwnID())
	z.save(api)
	return api, nil
}

// save lưu lại phiên sau mỗi lần đăng nhập (cookie có thể đã được làm mới).
func (z *Zalo) save(api zcago.API) {
	sc, err := api.GetContext()
	if err != nil {
		z.Log.Error("cannot read session context", "error", err)
		return
	}
	if err := SaveSession(z.SessionFile, sc.IMEI(), sc.UserAgent(), sc.Language(), sc.CookieJar()); err != nil {
		z.Log.Error("cannot save session", "error", err)
	}
}

type nameEntry struct {
	name string
	at   time.Time
}

type nameCache struct {
	api     zcago.API
	ttl     time.Duration
	mu      sync.Mutex
	entries map[string]nameEntry
}

// GroupName tra tên nhóm, nhớ trong ttl; lỗi thì trả tên cũ (nếu có) hoặc rỗng.
func (c *nameCache) GroupName(ctx context.Context, id string) string {
	c.mu.Lock()
	e, ok := c.entries[id]
	c.mu.Unlock()
	if ok && time.Since(e.at) < c.ttl {
		return e.name
	}
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	res, err := guard("GetGroupInfo", func() (*zapi.GetGroupInfoResponse, error) { return c.api.GetGroupInfo(rctx, id) })
	var info struct{ Name string }
	found := false
	if err == nil && res != nil {
		if gi, ok := res.GridInfoMap[id]; ok {
			info.Name, found = gi.Name, true
		}
	}
	if !found {
		// Lỗi: giữ tên cũ, thử lại sau 1 phút thay vì gọi Zalo ở mỗi tin.
		c.mu.Lock()
		c.entries[id] = nameEntry{name: e.name, at: time.Now().Add(-c.ttl + time.Minute)}
		c.mu.Unlock()
		return e.name
	}
	c.mu.Lock()
	c.entries[id] = nameEntry{name: info.Name, at: time.Now()}
	c.mu.Unlock()
	return info.Name
}
