// Package msg định nghĩa tin nhắn đã chuẩn hoá, dùng chung giữa collector và server.
package msg

import (
	"errors"
	"time"
)

// Attachment là tệp/ảnh/liên kết đi kèm tin nhắn. Bản đầu chỉ lưu đường dẫn, không tải tệp về.
type Attachment struct {
	Kind  string `json:"kind"` // photo, file, link, sticker, video, voice, other
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	Thumb string `json:"thumb,omitempty"`
}

// Message là một tin nhắn nhóm đã chuẩn hoá.
type Message struct {
	MsgID       string       `json:"msg_id"`
	GroupID     string       `json:"group_id"`
	GroupName   string       `json:"group_name,omitempty"`
	SenderID    string       `json:"sender_id"`
	SenderName  string       `json:"sender_name,omitempty"`
	IsSelf      bool         `json:"is_self"`
	Type        string       `json:"type"` // text, photo, file, link, sticker, video, voice, other
	Text        string       `json:"text,omitempty"`
	Attachments []Attachment `json:"attachments,omitempty"`
	QuoteMsgID  string       `json:"quote_msg_id,omitempty"`
	SentAt      time.Time    `json:"sent_at"`       // luôn UTC
	ReceivedAt  time.Time    `json:"received_at"`   // luôn UTC
	Raw         string       `json:"raw,omitempty"` // JSON gốc từ Zalo, để xử lý lại sau nếu cần
}

// Validate kiểm các trường bắt buộc.
func (m Message) Validate() error {
	switch {
	case m.MsgID == "":
		return errors.New("msg_id is required")
	case m.GroupID == "":
		return errors.New("group_id is required")
	case m.SenderID == "":
		return errors.New("sender_id is required")
	case m.SentAt.IsZero():
		return errors.New("sent_at is required")
	}
	return nil
}
