// Package store lưu tin nhắn vào SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite" // driver SQLite thuần Go, không cần cgo

	"github.com/truongnhan0311/zalo-collector/internal/msg"
)

// Store giữ kết nối CSDL.
type Store struct{ db *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS messages (
	group_id       TEXT    NOT NULL,
	msg_id         TEXT    NOT NULL,
	group_name     TEXT    NOT NULL DEFAULT '',
	sender_id      TEXT    NOT NULL,
	sender_name    TEXT    NOT NULL DEFAULT '',
	is_self        INTEGER NOT NULL DEFAULT 0,
	type           TEXT    NOT NULL DEFAULT '',
	text           TEXT    NOT NULL DEFAULT '',
	attachments    TEXT    NOT NULL DEFAULT '[]',
	quote_msg_id   TEXT    NOT NULL DEFAULT '',
	sent_at_ms     INTEGER NOT NULL,
	received_at_ms INTEGER NOT NULL,
	stored_at_ms   INTEGER NOT NULL,
	raw            TEXT    NOT NULL DEFAULT '',
	PRIMARY KEY (group_id, msg_id)
);
CREATE INDEX IF NOT EXISTS messages_group_sent ON messages (group_id, sent_at_ms DESC);
CREATE INDEX IF NOT EXISTS messages_sent ON messages (sent_at_ms DESC);
`

// Open mở (hoặc tạo) CSDL tại path.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite chỉ một người ghi; tránh "database is locked"
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("tạo bảng: %w", err)
	}
	return &Store{db: db}, nil
}

// Close đóng CSDL.
func (s *Store) Close() error { return s.db.Close() }

// Insert lưu các tin nhắn; tin đã có (cùng group_id, msg_id) bị bỏ qua.
// Trả về số tin mới thực sự được lưu.
func (s *Store) Insert(ctx context.Context, msgs []msg.Message, now time.Time) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(ctx, `INSERT INTO messages
		(group_id, msg_id, group_name, sender_id, sender_name, is_self, type, text,
		 attachments, quote_msg_id, sent_at_ms, received_at_ms, stored_at_ms, raw)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT (group_id, msg_id) DO NOTHING`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	inserted := 0
	for _, m := range msgs {
		att, err := json.Marshal(nonNil(m.Attachments))
		if err != nil {
			return 0, err
		}
		res, err := stmt.ExecContext(ctx, m.GroupID, m.MsgID, m.GroupName, m.SenderID, m.SenderName,
			m.IsSelf, m.Type, m.Text, string(att), m.QuoteMsgID,
			m.SentAt.UnixMilli(), m.ReceivedAt.UnixMilli(), now.UnixMilli(), m.Raw)
		if err != nil {
			return 0, err
		}
		n, _ := res.RowsAffected()
		inserted += int(n)
	}
	return inserted, tx.Commit()
}

// Filter là điều kiện tìm tin nhắn.
type Filter struct {
	GroupID  string
	SenderID string
	Query    string    // tìm chữ trong nội dung
	Before   time.Time // chỉ lấy tin gửi trước mốc này (để phân trang)
	Since    time.Time
	Limit    int
	WithRaw  bool
}

// MaxLimit là số tin tối đa một lần truy vấn.
const MaxLimit = 500

// List trả tin nhắn mới nhất trước.
func (s *Store) List(ctx context.Context, f Filter) ([]msg.Message, error) {
	var where []string
	var args []any
	if f.GroupID != "" {
		where, args = append(where, "group_id = ?"), append(args, f.GroupID)
	}
	if f.SenderID != "" {
		where, args = append(where, "sender_id = ?"), append(args, f.SenderID)
	}
	if f.Query != "" {
		where, args = append(where, `text LIKE ? ESCAPE '\'`), append(args, "%"+EscapeLike(f.Query)+"%")
	}
	if !f.Before.IsZero() {
		where, args = append(where, "sent_at_ms < ?"), append(args, f.Before.UnixMilli())
	}
	if !f.Since.IsZero() {
		where, args = append(where, "sent_at_ms >= ?"), append(args, f.Since.UnixMilli())
	}
	limit := f.Limit
	if limit <= 0 || limit > MaxLimit {
		limit = MaxLimit
	}
	q := `SELECT group_id, msg_id, group_name, sender_id, sender_name, is_self, type, text,
		attachments, quote_msg_id, sent_at_ms, received_at_ms, raw FROM messages`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY sent_at_ms DESC, msg_id DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []msg.Message{}
	for rows.Next() {
		var m msg.Message
		var att, raw string
		var sent, recv int64
		if err := rows.Scan(&m.GroupID, &m.MsgID, &m.GroupName, &m.SenderID, &m.SenderName, &m.IsSelf,
			&m.Type, &m.Text, &att, &m.QuoteMsgID, &sent, &recv, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(att), &m.Attachments); err != nil {
			return nil, fmt.Errorf("attachments của %s: %w", m.MsgID, err)
		}
		m.SentAt, m.ReceivedAt = time.UnixMilli(sent).UTC(), time.UnixMilli(recv).UTC()
		if f.WithRaw {
			m.Raw = raw
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// Group là thống kê một nhóm.
type Group struct {
	GroupID   string    `json:"group_id"`
	GroupName string    `json:"group_name"`
	Count     int       `json:"count"`
	LastAt    time.Time `json:"last_at"`
}

// Groups liệt kê các nhóm đã có tin, nhóm có tin mới nhất trước.
func (s *Store) Groups(ctx context.Context) ([]Group, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT g.group_id, COUNT(*), MAX(g.sent_at_ms),
		(SELECT group_name FROM messages m WHERE m.group_id = g.group_id AND group_name <> ''
		 ORDER BY sent_at_ms DESC LIMIT 1)
		FROM messages g GROUP BY g.group_id ORDER BY MAX(g.sent_at_ms) DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Group{}
	for rows.Next() {
		var g Group
		var last int64
		var name sql.NullString
		if err := rows.Scan(&g.GroupID, &g.Count, &last, &name); err != nil {
			return nil, err
		}
		g.GroupName, g.LastAt = name.String, time.UnixMilli(last).UTC()
		out = append(out, g)
	}
	return out, rows.Err()
}

// EscapeLike thoát các ký tự đặc biệt của LIKE (\, %, _).
func EscapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func nonNil(a []msg.Attachment) []msg.Attachment {
	if a == nil {
		return []msg.Attachment{}
	}
	return a
}
