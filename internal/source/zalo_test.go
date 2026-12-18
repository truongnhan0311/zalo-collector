package source

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amrakk/zcago/config"
	"github.com/amrakk/zcago/model"
)

func TestSessionRoundTripRestoresCookiesForAllZaloHosts(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	chat, _ := url.Parse("https://chat.zalo.me/")
	id, _ := url.Parse("https://id.zalo.me/")
	jar.SetCookies(chat, []*http.Cookie{{Name: "zpw_sek", Value: "S1", Path: "/"}})
	jar.SetCookies(id, []*http.Cookie{{Name: "zpsid", Value: "S2", Domain: "zalo.me", Path: "/"}})

	path := filepath.Join(t.TempDir(), "s", "session.json")
	if err := SaveSession(path, "imei-1", "UA/1", "vi", jar); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(path)
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("session file mode = %v, want 0600 (it grants access to the account)", st.Mode().Perm())
	}
	cred, err := LoadSession(path)
	if err != nil || cred == nil {
		t.Fatalf("load: %v", err)
	}
	if cred.IMEI != "imei-1" || cred.UserAgent != "UA/1" || cred.Language == nil || *cred.Language != "vi" {
		t.Fatalf("cred = %+v", cred)
	}
	// Nạp lại giống zcago (BuildCookieJar với DefaultURL) rồi kiểm cookie được gửi tới các máy Zalo.
	jar2, _ := cookiejar.New(nil)
	cred.Cookie.BuildCookieJar(&config.DefaultURL, jar2)
	for _, host := range []string{"https://chat.zalo.me/", "https://wpa.chat.zalo.me/api/login/getLoginInfo", "https://id.zalo.me/"} {
		u, _ := url.Parse(host)
		got := map[string]string{}
		for _, c := range jar2.Cookies(u) {
			got[c.Name] = c.Value
		}
		if got["zpw_sek"] != "S1" || got["zpsid"] != "S2" {
			t.Errorf("%s: cookies = %v", host, got)
		}
	}
}

func TestLoadSession(t *testing.T) {
	dir := t.TempDir()
	if c, err := LoadSession(filepath.Join(dir, "missing.json")); c != nil || err != nil {
		t.Fatalf("missing file: %v %v", c, err)
	}
	bad := filepath.Join(dir, "bad.json")
	os.WriteFile(bad, []byte("{"), 0o600)
	if _, err := LoadSession(bad); err == nil {
		t.Fatal("corrupt file must error")
	}
	noCookie := filepath.Join(dir, "nocookie.json")
	b, _ := json.Marshal(map[string]any{"imei": "x", "userAgent": "y"})
	os.WriteFile(noCookie, b, 0o600)
	if _, err := LoadSession(noCookie); err == nil {
		t.Fatal("session without cookie must error")
	}
	empty, _ := cookiejar.New(nil)
	if err := SaveSession(filepath.Join(dir, "e.json"), "i", "u", "vi", empty); err == nil {
		t.Fatal("saving an empty jar must error")
	}
}

type names map[string]string

func (n names) GroupName(_ context.Context, id string) string { return n[id] }

func groupMsg(t *testing.T, group string) model.GroupMessage {
	t.Helper()
	var d model.TGroupMessage
	json.Unmarshal([]byte(`{"msgId":"1","msgType":"webchat","uidFrom":"5","idTo":"`+group+`","ts":"1796094000000","content":"hi"}`), &d)
	return model.NewGroupMessage("999", d)
}

func TestHandleFiltersGroups(t *testing.T) {
	var got []string
	z := &Zalo{Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Emit: func(gm model.GroupMessage, name string) error { got = append(got, gm.ThreadID()+"="+name); return nil }}
	ctx, n := context.Background(), names{"g1": "Một", "g2": "Hai"}

	var d model.TMessage
	json.Unmarshal([]byte(`{"msgId":"9","msgType":"webchat","uidFrom":"5","idTo":"0","ts":"1796094000000","content":"riêng"}`), &d)
	z.Handle(ctx, model.NewUserMessage("999", d), n) // tin 1-1: bỏ qua
	z.Handle(ctx, groupMsg(t, "g1"), n)
	z.Handle(ctx, groupMsg(t, "g2"), n)
	if len(got) != 2 || got[0] != "g1=Một" || got[1] != "g2=Hai" {
		t.Fatalf("no allowlist: %v", got)
	}

	got = nil
	z.Allow = map[string]bool{"g2": true}
	z.Handle(ctx, groupMsg(t, "g1"), n)
	z.Handle(ctx, groupMsg(t, "g2"), n)
	if len(got) != 1 || got[0] != "g2=Hai" {
		t.Fatalf("allowlist g2: %v", got)
	}
}

func TestHandlePropagatesEmitError(t *testing.T) {
	z := &Zalo{Emit: func(model.GroupMessage, string) error { return os.ErrPermission }}
	if err := z.Handle(context.Background(), groupMsg(t, "g"), names{}); err != os.ErrPermission {
		t.Fatalf("err = %v; a queue write failure must not be swallowed", err)
	}
}

// failingTransport giả lập mất mạng: mọi yêu cầu HTTP đều lỗi.
type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("network down")
}

func TestLoginWithoutNetworkReturnsErrorInsteadOfPanicking(t *testing.T) {
	if raceEnabled {
		// zcago v0.3.0 (internal/httpx.executeRequest) ghi client.CheckRedirect từ nhiều goroutine:
		// race nằm trong thư viện. `make test` chạy lại gói này không -race để test vẫn được chạy.
		t.Skip("data race inside zcago; covered by the non-race run in make test")
	}
	dir := t.TempDir()
	z := &Zalo{SessionFile: filepath.Join(dir, "session.json"), QRPath: filepath.Join(dir, "qr.png"),
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Transport: failingTransport{}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Không có phiên: đi đường QR (đường từng panic).
	if _, err := z.login(ctx); err == nil {
		t.Fatal("QR login without network must fail")
	}
	// Có phiên đã lưu: đi đường cookie rồi rơi về QR, cũng không được panic.
	j, _ := cookiejar.New(nil)
	u, _ := url.Parse("https://chat.zalo.me/")
	j.SetCookies(u, []*http.Cookie{{Name: "zpw_sek", Value: "x"}})
	if err := SaveSession(z.SessionFile, "imei", "UA", "vi", j); err != nil {
		t.Fatal(err)
	}
	if _, err := z.login(ctx); err == nil {
		t.Fatal("cookie login without network must fail")
	}
	if ctx.Err() != nil {
		t.Fatal("login hung until the test deadline")
	}
}

func TestGuardTurnsPanicIntoError(t *testing.T) {
	_, err := guard("x", func() (int, error) {
		var f func()
		f()
		return 1, nil
	})
	if err == nil {
		t.Fatal("want error from panic")
	}
	if v, err := guard("y", func() (int, error) { return 7, nil }); v != 7 || err != nil {
		t.Fatalf("normal path: %v %v", v, err)
	}
}

func TestNoErrTransport(t *testing.T) {
	resp, err := noErrTransport{failingTransport{}}.RoundTrip(httptestRequest(context.Background()))
	if err != nil || resp == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("network error must become 503: resp=%v err=%v", resp, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if resp, err := (noErrTransport{failingTransport{}}).RoundTrip(httptestRequest(ctx)); err == nil || resp != nil {
		t.Fatalf("cancelled request must keep its error: resp=%v err=%v", resp, err)
	}
}

func httptestRequest(ctx context.Context) *http.Request {
	r, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://chat.zalo.me/", nil)
	return r
}
