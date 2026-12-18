package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
)

func open(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "sub", "m.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// Mốc giờ viết bằng số, không dùng giờ máy.
var t0 = time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)

func m(group, id, text string, at time.Time) msg.Message {
	return msg.Message{MsgID: id, GroupID: group, SenderID: "u1", Type: "text", Text: text, SentAt: at, ReceivedAt: at}
}

func TestInsertSkipsDuplicates(t *testing.T) {
	s, ctx := open(t), context.Background()
	n, err := s.Insert(ctx, []msg.Message{m("g1", "1", "a", t0), m("g1", "2", "b", t0)}, t0)
	if err != nil || n != 2 {
		t.Fatalf("first insert: n=%d err=%v", n, err)
	}
	// Gửi lại cùng msg_id (collector thử lại sau khi mất phản hồi): không nhân đôi.
	n, err = s.Insert(ctx, []msg.Message{m("g1", "2", "b-changed", t0), m("g1", "3", "c", t0)}, t0)
	if err != nil || n != 1 {
		t.Fatalf("second insert: n=%d err=%v, want 1", n, err)
	}
	all, _ := s.List(ctx, Filter{})
	if len(all) != 3 {
		t.Fatalf("got %d rows, want 3", len(all))
	}
	for _, x := range all {
		if x.MsgID == "2" && x.Text != "b" {
			t.Fatalf("duplicate overwrote original text: %q", x.Text)
		}
	}
	// Cùng msg_id ở nhóm khác là tin khác.
	if n, _ := s.Insert(ctx, []msg.Message{m("g2", "1", "x", t0)}, t0); n != 1 {
		t.Fatalf("same msg_id in another group: n=%d, want 1", n)
	}
}

func TestListFiltersAndOrder(t *testing.T) {
	s, ctx := open(t), context.Background()
	in := []msg.Message{
		m("g1", "1", "chào buổi sáng", t0),
		m("g1", "2", "giảm 50% hôm nay", t0.Add(time.Minute)),
		m("g1", "3", "giảm 50 nghìn", t0.Add(2*time.Minute)),
		m("g2", "4", "tên_file.pdf", t0.Add(3*time.Minute)),
		m("g2", "5", "tênXfile", t0.Add(4*time.Minute)),
	}
	in[4].SenderID = "u2"
	in[0].Attachments = []msg.Attachment{{Kind: "photo", URL: "https://x/1.jpg"}}
	if _, err := s.Insert(ctx, in, t0); err != nil {
		t.Fatal(err)
	}
	ids := func(f Filter) []string {
		t.Helper()
		got, err := s.List(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, x := range got {
			out = append(out, x.MsgID)
		}
		return out
	}
	eq := func(name string, got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("%s: got %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: got %v, want %v", name, got, want)
			}
		}
	}
	eq("all newest first", ids(Filter{}), "5", "4", "3", "2", "1")
	eq("group", ids(Filter{GroupID: "g1"}), "3", "2", "1")
	eq("sender", ids(Filter{SenderID: "u2"}), "5")
	eq("limit", ids(Filter{Limit: 2}), "5", "4")
	eq("before (paging)", ids(Filter{Before: t0.Add(2 * time.Minute)}), "2", "1")
	eq("since", ids(Filter{Since: t0.Add(3 * time.Minute)}), "5", "4")
	// % và _ là chữ thường, không phải ký tự đại diện của LIKE.
	eq("percent literal", ids(Filter{Query: "50%"}), "2")
	eq("underscore literal", ids(Filter{Query: "tên_file"}), "4")
	eq("unicode text", ids(Filter{Query: "buổi"}), "1")

	got, _ := s.List(ctx, Filter{GroupID: "g1", Limit: 1, Before: t0.Add(time.Second)})
	if len(got) != 1 || len(got[0].Attachments) != 1 || got[0].Attachments[0].URL != "https://x/1.jpg" {
		t.Fatalf("attachments not round-tripped: %+v", got)
	}
	if got[0].SentAt.Location() != time.UTC || !got[0].SentAt.Equal(t0) {
		t.Fatalf("sent_at = %v, want %v in UTC", got[0].SentAt, t0)
	}
}

func TestTimesComparedAsInstantsNotLocalStrings(t *testing.T) {
	// Cùng một thời điểm viết ở múi +07:00 phải lọc giống UTC.
	s, ctx := open(t), context.Background()
	vn := time.FixedZone("ICT", 7*3600)
	if _, err := s.Insert(ctx, []msg.Message{m("g", "1", "a", t0.In(vn))}, t0); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.List(ctx, Filter{Since: t0}); len(got) != 1 {
		t.Fatalf("since same instant: got %d, want 1", len(got))
	}
	if got, _ := s.List(ctx, Filter{Before: t0}); len(got) != 0 {
		t.Fatalf("before same instant: got %d, want 0", len(got))
	}
}

func TestGroups(t *testing.T) {
	s, ctx := open(t), context.Background()
	a, b, c := m("g1", "1", "", t0), m("g1", "2", "", t0.Add(time.Hour)), m("g2", "3", "", t0.Add(time.Minute))
	a.GroupName, b.GroupName, c.GroupName = "Cũ", "Mới", "Nhóm 2"
	if _, err := s.Insert(ctx, []msg.Message{a, b, c}, t0); err != nil {
		t.Fatal(err)
	}
	gs, err := s.Groups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(gs) != 2 || gs[0].GroupID != "g1" || gs[0].Count != 2 || gs[0].GroupName != "Mới" ||
		!gs[0].LastAt.Equal(t0.Add(time.Hour)) || gs[1].GroupName != "Nhóm 2" {
		t.Fatalf("groups = %+v", gs)
	}
}

func TestEscapeLike(t *testing.T) {
	if got := EscapeLike(`a%b_c\d`); got != `a\%b\_c\\d` {
		t.Fatalf("EscapeLike = %q", got)
	}
}
