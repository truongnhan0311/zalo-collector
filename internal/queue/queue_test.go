package queue

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
)

func mk(id string) msg.Message {
	return msg.Message{MsgID: id, GroupID: "g", SenderID: "u", SentAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)}
}

func ids(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Msg.MsgID)
	}
	return out
}

func TestOrderAckAndPersistence(t *testing.T) {
	dir := t.TempDir()
	q, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b", "c", "d"} {
		if err := q.Put(mk(id)); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-q.Notify():
	default:
		t.Fatal("Put must signal Notify")
	}
	items, err := q.Peek(3)
	if err != nil || len(items) != 3 || ids(items)[0] != "a" || ids(items)[2] != "c" {
		t.Fatalf("peek: %v %v", ids(items), err)
	}
	if err := q.Ack([]string{items[0].Name, items[1].Name}); err != nil {
		t.Fatal(err)
	}
	// Mở lại (như khởi động lại collector): tin chưa gửi vẫn còn, đúng thứ tự.
	q2, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	items, _ = q2.Peek(10)
	if got := ids(items); len(got) != 2 || got[0] != "c" || got[1] != "d" {
		t.Fatalf("after reopen: %v", got)
	}
	if n, _ := q2.Len(); n != 2 {
		t.Fatalf("len = %d", n)
	}
}

func TestCorruptAndTempFiles(t *testing.T) {
	dir := t.TempDir()
	q, _ := Open(dir)
	q.Put(mk("ok1"))
	// File hỏng (ví dụ đĩa đầy lúc ghi) và file tạm sót lại.
	os.WriteFile(filepath.Join(dir, "pending", "00000000000000000001-000000.json"), []byte("{broken"), 0o640)
	os.WriteFile(filepath.Join(dir, "pending", "x.json.tmp"), []byte("half"), 0o640)
	q, _ = Open(dir)
	if _, err := os.Stat(filepath.Join(dir, "pending", "x.json.tmp")); !os.IsNotExist(err) {
		t.Fatal("temp file must be cleaned on open")
	}
	items, err := q.Peek(10)
	if err != nil || len(items) != 1 || items[0].Msg.MsgID != "ok1" {
		t.Fatalf("peek: %v %v", ids(items), err)
	}
	if _, err := os.Stat(filepath.Join(dir, "dead", "00000000000000000001-000000.json")); err != nil {
		t.Fatalf("corrupt file must move to dead: %v", err)
	}
}

func TestDead(t *testing.T) {
	dir := t.TempDir()
	q, _ := Open(dir)
	q.Put(mk("x"))
	items, _ := q.Peek(1)
	if err := q.Dead([]string{items[0].Name}); err != nil {
		t.Fatal(err)
	}
	if n, _ := q.Len(); n != 0 {
		t.Fatalf("len = %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, "dead", items[0].Name)); err != nil {
		t.Fatal(err)
	}
}
