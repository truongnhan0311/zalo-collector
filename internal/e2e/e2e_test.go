// Package e2e nối thật hàng đợi + sender + server + SQLite (chỉ thay phần Zalo).
package e2e

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amrakk/zcago/model"

	"github.com/truongnhan0311/zalo-collector/internal/normalize"
	"github.com/truongnhan0311/zalo-collector/internal/queue"
	"github.com/truongnhan0311/zalo-collector/internal/sender"
	"github.com/truongnhan0311/zalo-collector/internal/server"
	"github.com/truongnhan0311/zalo-collector/internal/store"
)

const token = "e2e-token-0123456789"

func TestZaloMessageReachesServerDatabase(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(filepath.Join(t.TempDir(), "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var down atomic.Bool
	down.Store(true) // server "chưa lên" lúc đầu
	api := (&server.Server{Store: st, Token: token, Log: quiet}).Handler()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if down.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		api.ServeHTTP(w, r)
	}))
	defer ts.Close()

	q, err := queue.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Tin Zalo dạng JSON đi qua chuẩn hoá rồi vào hàng đợi, như collector làm.
	for _, js := range []string{
		`{"msgId":"101","msgType":"webchat","uidFrom":"5","idTo":"g1","dName":"An","ts":"1796094000000","content":"giá hôm nay 50%"}`,
		`{"msgId":"102","msgType":"chat.photo","uidFrom":"6","idTo":"g1","ts":"1796094060000","content":{"title":"","href":"https://p/a.jpg","thumb":"","description":""}}`,
	} {
		var d model.TGroupMessage
		if err := json.Unmarshal([]byte(js), &d); err != nil {
			t.Fatal(err)
		}
		m, err := normalize.Group(model.NewGroupMessage("999", d), "Chợ", time.Date(2026, 12, 1, 3, 2, 0, 0, time.UTC))
		if err != nil {
			t.Fatal(err)
		}
		if err := q.Put(m); err != nil {
			t.Fatal(err)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- (&sender.Sender{Queue: q, URL: ts.URL, Token: token, Client: ts.Client(), BatchSize: 50,
			Interval: 10 * time.Millisecond, MinBackoff: 5 * time.Millisecond, MaxBackoff: 20 * time.Millisecond, Log: quiet}).Run(ctx)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("sender did not stop")
		}
	}()

	time.Sleep(50 * time.Millisecond)
	if n, _ := q.Len(); n != 2 {
		t.Fatalf("while server down, queue = %d, want 2", n)
	}
	down.Store(false)

	deadline := time.Now().Add(5 * time.Second)
	for {
		if n, _ := q.Len(); n == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting for queue to drain")
		}
		time.Sleep(5 * time.Millisecond)
	}
	got, err := st.List(context.Background(), store.Filter{GroupID: "g1", WithRaw: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].MsgID != "102" || got[0].Type != "photo" || got[0].Attachments[0].URL != "https://p/a.jpg" ||
		got[1].Text != "giá hôm nay 50%" || got[1].SenderName != "An" || got[1].GroupName != "Chợ" || got[1].Raw == "" {
		t.Fatalf("stored = %+v", got)
	}
}
