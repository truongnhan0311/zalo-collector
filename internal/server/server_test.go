package server

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/store"
)

const token = "test-token-0123456789"

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := &Server{Store: st, Token: token, Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now: func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) }}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func do(t *testing.T, ts *httptest.Server, method, path, auth, body string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(method, ts.URL+path, strings.NewReader(body))
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

const one = `[{"msg_id":"1","group_id":"g1","sender_id":"u1","type":"text","text":"xin chào 50%","sent_at":"2026-12-01T10:00:00+07:00","received_at":"2026-12-01T03:00:01Z"}]`

func TestAuthRequired(t *testing.T) {
	ts := newServer(t)
	for _, c := range []struct{ method, path, auth string }{
		{"POST", "/v1/messages", ""},
		{"POST", "/v1/messages", "Bearer wrong-token-0123456789"},
		{"POST", "/v1/messages", token}, // thiếu "Bearer "
		{"GET", "/v1/messages", ""},
		{"GET", "/v1/groups", "Bearer "},
	} {
		if code, _ := do(t, ts, c.method, c.path, c.auth, one); code != http.StatusUnauthorized {
			t.Errorf("%s %s auth=%q: got %d, want 401", c.method, c.path, c.auth, code)
		}
	}
	if code, _ := do(t, ts, "GET", "/healthz", "", ""); code != 200 {
		t.Errorf("healthz: %d", code)
	}
}

func TestPostThenQuery(t *testing.T) {
	ts := newServer(t)
	bearer := "Bearer " + token
	code, out := do(t, ts, "POST", "/v1/messages", bearer, one)
	if code != 200 || out["inserted"] != float64(1) {
		t.Fatalf("post: %d %v", code, out)
	}
	code, out = do(t, ts, "POST", "/v1/messages", bearer, one)
	if code != 200 || out["received"] != float64(1) || out["inserted"] != float64(0) {
		t.Fatalf("repost must be accepted but not duplicated: %d %v", code, out)
	}
	for _, path := range []string{
		"/v1/messages?group_id=g1",
		"/v1/messages?q=50%25",
		"/v1/messages?since=2026-12-01T03:00:00Z",
		"/v1/messages?since=1796094000000", // cùng mốc, dạng mili giây
		"/v1/messages?before=2026-12-01T10:00:01%2B07:00",
	} {
		code, out := do(t, ts, "GET", path, bearer, "")
		list, _ := out["messages"].([]any)
		if code != 200 || len(list) != 1 {
			t.Fatalf("GET %s: %d %v", path, code, out)
		}
		got := list[0].(map[string]any)
		if got["sent_at"] != "2026-12-01T03:00:00Z" {
			t.Fatalf("sent_at must come back in UTC, got %v", got["sent_at"])
		}
		if _, has := got["raw"]; has {
			t.Fatalf("raw must be omitted unless raw=1")
		}
	}
	for _, path := range []string{
		"/v1/messages?group_id=other",
		"/v1/messages?since=1796094000001", // 1 ms sau tin: không còn
		"/v1/messages?before=2026-12-01T03:00:00Z",
		"/v1/messages?q=50_",
	} {
		if _, out := do(t, ts, "GET", path, bearer, ""); len(out["messages"].([]any)) != 0 {
			t.Fatalf("GET %s should be empty: %v", path, out)
		}
	}
	if _, out := do(t, ts, "GET", "/v1/messages?group_id=other", bearer, ""); len(out["messages"].([]any)) != 0 {
		t.Fatalf("other group should be empty: %v", out)
	}
	if code, out := do(t, ts, "GET", "/v1/groups", bearer, ""); code != 200 || len(out["groups"].([]any)) != 1 {
		t.Fatalf("groups: %d %v", code, out)
	}
}

func TestPostRejectsBadInput(t *testing.T) {
	ts := newServer(t)
	bearer := "Bearer " + token
	cases := map[string]string{
		"not json":         `hello`,
		"object not array": `{"msg_id":"1"}`,
		"missing msg_id":   `[{"group_id":"g","sender_id":"u","sent_at":"2026-12-01T00:00:00Z"}]`,
		"missing group":    `[{"msg_id":"1","sender_id":"u","sent_at":"2026-12-01T00:00:00Z"}]`,
		"missing sent_at":  `[{"msg_id":"1","group_id":"g","sender_id":"u"}]`,
	}
	for name, body := range cases {
		if code, _ := do(t, ts, "POST", "/v1/messages", bearer, body); code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, code)
		}
	}
	var b strings.Builder
	b.WriteString("[")
	for i := 0; i <= MaxBatch; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"msg_id":"%d","group_id":"g","sender_id":"u","sent_at":"2026-12-01T00:00:00Z"}`, i)
	}
	b.WriteString("]")
	if code, _ := do(t, ts, "POST", "/v1/messages", bearer, b.String()); code != http.StatusRequestEntityTooLarge {
		t.Errorf("too many messages: got %d, want 413", code)
	}
	for _, q := range []string{"limit=0", "limit=x", "before=yesterday", "since=2026-13-01"} {
		if code, _ := do(t, ts, "GET", "/v1/messages?"+q, bearer, ""); code != http.StatusBadRequest {
			t.Errorf("GET ?%s: got %d, want 400", q, code)
		}
	}
	// Không có gì bị lưu từ các yêu cầu lỗi.
	if _, out := do(t, ts, "GET", "/v1/messages", bearer, ""); len(out["messages"].([]any)) != 0 {
		t.Fatalf("bad requests stored data: %v", out)
	}
}
