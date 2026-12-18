// Package normalize đổi tin nhắn nhóm của zcago sang msg.Message.
package normalize

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/amrakk/zcago/model"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
)

// kinds ánh xạ msgType của Zalo sang loại ngắn gọn. Loại lạ thành "other" (vẫn giữ raw).
var kinds = map[string]string{
	"webchat":           "text",
	"chat.photo":        "photo",
	"chat.sticker":      "sticker",
	"chat.gif":          "gif",
	"share.file":        "file",
	"chat.recommended":  "link",
	"chat.link":         "link",
	"chat.video.msg":    "video",
	"chat.voice":        "voice",
	"chat.location.new": "location",
	"chat.doodle":       "doodle",
	"group.poll":        "poll",
	"chat.todo":         "todo",
	"chat.ecard":        "ecard",
	"chat.webcontent":   "webcontent",
}

// Kind trả loại ngắn gọn của msgType.
func Kind(msgType string) string {
	if k, ok := kinds[msgType]; ok {
		return k
	}
	return "other"
}

// Group chuẩn hoá một tin nhắn nhóm.
func Group(gm model.GroupMessage, groupName string, receivedAt time.Time) (msg.Message, error) {
	d := gm.Data
	ms, err := strconv.ParseInt(d.TS, 10, 64)
	if err != nil {
		return msg.Message{}, fmt.Errorf("ts %q: %w", d.TS, err)
	}
	m := msg.Message{
		MsgID:      d.MsgID,
		GroupID:    gm.ThreadID(),
		GroupName:  groupName,
		SenderID:   d.UIDFrom,
		SenderName: d.DName,
		IsSelf:     gm.IsSelf(),
		Type:       Kind(d.MsgType),
		SentAt:     time.UnixMilli(ms).UTC(),
		ReceivedAt: receivedAt.UTC(),
	}
	if d.Quote != nil && d.Quote.GlobalMsgID != 0 {
		m.QuoteMsgID = strconv.FormatInt(d.Quote.GlobalMsgID, 10)
	}
	c := d.Content
	switch {
	case c.String != nil:
		m.Text = *c.String
	case c.Attachment != nil:
		a := c.Attachment
		m.Text = strings.TrimSpace(a.Description)
		m.Attachments = []msg.Attachment{{Kind: m.Type, URL: a.Href, Title: a.Title, Thumb: a.Thumb}}
	case c.Other != nil:
		m.Text, m.Attachments = fromOther(m.Type, c.Other)
	}
	if raw, err := json.Marshal(d); err == nil {
		m.Raw = string(raw)
	}
	return m, m.Validate()
}

// fromOther lấy nội dung từ dạng object tự do (ảnh không tiêu đề, sticker…).
func fromOther(kind string, o model.TOtherContent) (string, []msg.Attachment) {
	get := func(k string) string {
		if v, ok := o[k].(string); ok {
			return v
		}
		return ""
	}
	a := msg.Attachment{Kind: kind, URL: get("href"), Title: get("title"), Thumb: get("thumb")}
	if kind == "sticker" && a.URL == "" {
		if id, ok := o["id"]; ok {
			a.Title = fmt.Sprintf("sticker:%v", id)
		}
	}
	if a.URL == "" && a.Title == "" && a.Thumb == "" {
		return get("description"), nil
	}
	return strings.TrimSpace(get("description")), []msg.Attachment{a}
}
