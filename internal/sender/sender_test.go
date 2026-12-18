package sender

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
	"github.com/truongnhan0311/zalo-collector/internal/queue"
)

const token = "test-token-0123456789"

// fakeServer ghi lại tin đã nhận; mode quyết định trả lời.
type fakeServer struct {
	mu       sync.Mutex
	got      map[string]int // msg_id -> số lần nhận
	requests atomic.Int32
	status   atomic.Int32 // mã trả về khi không có quy tắc riêng
	rejectID string       // tin có msg_id này làm cả lô bị 400
}

func (f *fakeServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	if r.Header.Get("Authorization") != "Bearer "+token || r.URL.Path != "/v1/messages" {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if c := int(f.status.Load()); c != 200 {
		w.WriteHeader(c)
		return
	}
	var batch []msg.Message
	if err := json.NewDecoder(r.Body).Decode(&batch); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, m := range batch {
		if m.MsgID == f.rejectID {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	f.mu.Lock()
	for _, m := range batch {
		f.got[m.MsgID]++
	}
	f.mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

func (f *fakeServer) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

func setup(t *testing.T, batch int) (*fakeServer, *queue.Queue, string, func() (context.CancelFunc, chan error)) {
	t.Helper()
	f := &fakeServer{got: map[string]int{}}
	f.status.Store(200)
	ts := httptest.NewServer(f)
	t.Cleanup(ts.Close)
	dir := t.TempDir()
	q, err := queue.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &Sender{Queue: q, URL: ts.URL, Token: token, Client: ts.Client(), BatchSize: batch,
		Interval: 20 * time.Millisecond, MinBackoff: 5 * time.Millisecond, MaxBackoff: 40 * time.Millisecond,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	start := func() (context.CancelFunc, chan error) {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- s.Run(ctx) }()
		return cancel, done
	}
	return f, q, dir, start
}

func put(t *testing.T, q *queue.Queue, ids ...string) {
	t.Helper()
	for _, id := range ids {
		if err := q.Put(msg.Message{MsgID: id, GroupID: "g", SenderID: "u", SentAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}); err != nil {
			t.Fatal(err)
		}
	}
}

// eventually chờ cond đúng, có hạn (không treo test).
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timeout waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func stop(t *testing.T, cancel context.CancelFunc, done chan error) {
	t.Helper()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("sender did not stop on cancel")
	}
}

func TestDeliversInBatches(t *testing.T) {
	f, q, _, start := setup(t, 2)
	put(t, q, "1", "2", "3", "4", "5")
	cancel, done := start()
	defer stop(t, cancel, done)
	eventually(t, "all delivered", func() bool { n, _ := q.Len(); return n == 0 && f.count() == 5 })
	if r := f.requests.Load(); r != 3 {
		t.Fatalf("requests = %d, want 3 (batches of 2)", r)
	}
	// Tin đến sau khi đã rỗng hàng cũng được gửi (qua Notify).
	put(t, q, "6")
	eventually(t, "late message", func() bool { return f.count() == 6 })
}

func TestServerDownThenUpLosesNothing(t *testing.T) {
	for _, code := range []int32{http.StatusServiceUnavailable, http.StatusUnauthorized, http.StatusTooManyRequests} {
		f, q, _, start := setup(t, 10)
		f.status.Store(code)
		put(t, q, "1", "2", "3")
		cancel, done := start()
		eventually(t, "several retries", func() bool { return f.requests.Load() >= 3 })
		if n, _ := q.Len(); n != 3 || f.count() != 0 {
			t.Fatalf("HTTP %d: queue=%d delivered=%d; messages must stay queued", code, n, f.count())
		}
		f.status.Store(200)
		eventually(t, "delivered after recovery", func() bool { n, _ := q.Len(); return n == 0 && f.count() == 3 })
		stop(t, cancel, done)
	}
}

func TestRejectedMessageGoesToDeadOthersDelivered(t *testing.T) {
	f, q, dir, start := setup(t, 3)
	f.rejectID = "bad"
	// Xếp sẵn trước khi chạy để thứ tự các lô là cố định.
	put(t, q, "1", "bad", "3", "4", "5", "6", "7")
	cancel, done := start()
	defer stop(t, cancel, done)
	eventually(t, "good ones delivered", func() bool { n, _ := q.Len(); return n == 0 && f.count() == 6 })
	dead, _ := filepath.Glob(filepath.Join(dir, "dead", "*.json"))
	if len(dead) != 1 {
		t.Fatalf("dead files = %d, want 1", len(dead))
	}
	b, _ := os.ReadFile(dead[0])
	var m msg.Message
	json.Unmarshal(b, &m)
	if m.MsgID != "bad" {
		t.Fatalf("dead message = %q", m.MsgID)
	}
	// [1,bad,3] bị từ chối (1) → gửi từng tin 1, bad, 3 (3) → lại theo lô [4,5,6] (1), [7] (1) = 6.
	// Nếu không quay lại gửi theo lô thì là 8.
	if r := f.requests.Load(); r != 6 {
		t.Fatalf("requests = %d, want 6", r)
	}
	for id, n := range f.got {
		if n != 1 {
			t.Fatalf("message %s delivered %d times", id, n)
		}
	}
}

func TestServerUnreachable(t *testing.T) {
	_, q, _, _ := setup(t, 10)
	s := &Sender{Queue: q, URL: "http://127.0.0.1:1", Token: token, Client: &http.Client{Timeout: time.Second},
		BatchSize: 10, Interval: 10 * time.Millisecond, MinBackoff: 5 * time.Millisecond, MaxBackoff: 20 * time.Millisecond,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	put(t, q, "1")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := s.Run(ctx); err != context.DeadlineExceeded {
		t.Fatalf("Run = %v", err)
	}
	if n, _ := q.Len(); n != 1 {
		t.Fatalf("queue = %d, message must be kept", n)
	}
}
