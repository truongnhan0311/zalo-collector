package normalize

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amrakk/zcago/model"
)

var recv = time.Date(2026, 12, 1, 3, 0, 5, 0, time.UTC)

// parse dựng tin nhóm từ JSON giống cách listener của zcago làm.
func parse(t *testing.T, js string) model.GroupMessage {
	t.Helper()
	var d model.TGroupMessage
	if err := json.Unmarshal([]byte(js), &d); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return model.NewGroupMessage("999", d)
}

func TestText(t *testing.T) {
	gm := parse(t, `{"msgId":"7001","msgType":"webchat","uidFrom":"111","idTo":"g42","dName":"Lan",
		"ts":"1796094000123","content":"Xin chào cả nhà",
		"quote":{"ownerId":222,"globalMsgId":6999,"msg":"hỏi"}}`)
	m, err := Group(gm, "Nhóm Test", recv)
	if err != nil {
		t.Fatal(err)
	}
	if m.MsgID != "7001" || m.GroupID != "g42" || m.GroupName != "Nhóm Test" || m.SenderID != "111" ||
		m.SenderName != "Lan" || m.Type != "text" || m.Text != "Xin chào cả nhà" || m.QuoteMsgID != "6999" || m.IsSelf {
		t.Fatalf("got %+v", m)
	}
	if want := time.Date(2026, 12, 1, 3, 0, 0, 123e6, time.UTC); !m.SentAt.Equal(want) || m.SentAt.Location() != time.UTC {
		t.Fatalf("sent_at = %v, want %v UTC", m.SentAt, want)
	}
	if !strings.Contains(m.Raw, `"msgId":"7001"`) {
		t.Fatalf("raw missing original: %s", m.Raw)
	}
}

func TestSelfMessageUsesOwnID(t *testing.T) {
	// Zalo ghi uidFrom = "0" cho tin của chính mình; zcago thay bằng uid tài khoản.
	gm := parse(t, `{"msgId":"1","msgType":"webchat","uidFrom":"0","idTo":"g1","ts":"1796094000000","content":"tôi gửi"}`)
	m, err := Group(gm, "", recv)
	if err != nil {
		t.Fatal(err)
	}
	if !m.IsSelf || m.SenderID != "999" {
		t.Fatalf("self message: is_self=%v sender=%q", m.IsSelf, m.SenderID)
	}
}

func TestAttachmentWithTitle(t *testing.T) {
	gm := parse(t, `{"msgId":"2","msgType":"share.file","uidFrom":"1","idTo":"g1","ts":"1796094000000",
		"content":{"title":"baocao.pdf","href":"https://f.zdn.vn/baocao.pdf","thumb":"","description":"  file tháng 11 "}}`)
	m, err := Group(gm, "", recv)
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "file" || m.Text != "file tháng 11" || len(m.Attachments) != 1 ||
		m.Attachments[0].URL != "https://f.zdn.vn/baocao.pdf" || m.Attachments[0].Title != "baocao.pdf" || m.Attachments[0].Kind != "file" {
		t.Fatalf("got %+v", m)
	}
}

func TestPhotoWithoutTitle(t *testing.T) {
	// Ảnh thường không có title: zcago để vào Content.Other, phải vẫn lấy được link.
	gm := parse(t, `{"msgId":"3","msgType":"chat.photo","uidFrom":"1","idTo":"g1","ts":"1796094000000",
		"content":{"title":"","href":"https://p.zdn.vn/a.jpg","thumb":"https://p.zdn.vn/a_t.jpg","description":"ảnh lỗi máy"}}`)
	m, err := Group(gm, "", recv)
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "photo" || m.Text != "ảnh lỗi máy" || len(m.Attachments) != 1 ||
		m.Attachments[0].URL != "https://p.zdn.vn/a.jpg" || m.Attachments[0].Thumb != "https://p.zdn.vn/a_t.jpg" {
		t.Fatalf("got %+v", m)
	}
}

func TestSticker(t *testing.T) {
	gm := parse(t, `{"msgId":"4","msgType":"chat.sticker","uidFrom":"1","idTo":"g1","ts":"1796094000000",
		"content":{"id":21345,"catId":10,"type":7}}`)
	m, err := Group(gm, "", recv)
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "sticker" || len(m.Attachments) != 1 || m.Attachments[0].Title != "sticker:21345" {
		t.Fatalf("got %+v", m)
	}
}

func TestUnknownTypeKeepsRaw(t *testing.T) {
	gm := parse(t, `{"msgId":"5","msgType":"chat.something.new","uidFrom":"1","idTo":"g1","ts":"1796094000000","content":{"foo":"bar"}}`)
	m, err := Group(gm, "", recv)
	if err != nil {
		t.Fatal(err)
	}
	if m.Type != "other" || !strings.Contains(m.Raw, "chat.something.new") {
		t.Fatalf("got %+v", m)
	}
}

func TestBadTimestamp(t *testing.T) {
	gm := parse(t, `{"msgId":"6","msgType":"webchat","uidFrom":"1","idTo":"g1","ts":"abc","content":"x"}`)
	if _, err := Group(gm, "", recv); err == nil {
		t.Fatal("want error for bad ts")
	}
}
