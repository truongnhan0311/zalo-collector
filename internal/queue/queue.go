// Package queue là hàng đợi tin nhắn trên đĩa: tin chỉ bị xoá khi server đã nhận,
// nên collector tắt/khởi động lại hay server ngừng đều không mất tin.
package queue

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
)

// Item là một tin trong hàng đợi cùng tên file của nó.
type Item struct {
	Name string
	Msg  msg.Message
}

// Queue lưu mỗi tin một file JSON trong dir; thứ tự theo tên file (thời điểm vào hàng).
type Queue struct {
	dir, dead string
	mu        sync.Mutex
	seq       uint64
	notify    chan struct{}
}

// Open tạo thư mục nếu cần.
func Open(dir string) (*Queue, error) {
	q := &Queue{dir: filepath.Join(dir, "pending"), dead: filepath.Join(dir, "dead"), notify: make(chan struct{}, 1)}
	for _, d := range []string{q.dir, q.dead} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			return nil, err
		}
	}
	// Xoá file tạm còn sót do lần chạy trước bị tắt giữa chừng.
	tmps, _ := filepath.Glob(filepath.Join(q.dir, "*.tmp"))
	for _, t := range tmps {
		os.Remove(t)
	}
	return q, nil
}

// Notify phát tín hiệu khi có tin mới vào hàng.
func (q *Queue) Notify() <-chan struct{} { return q.notify }

// Put thêm tin vào hàng (ghi file tạm rồi đổi tên, để không bao giờ có file viết dở).
func (q *Queue) Put(m msg.Message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	q.mu.Lock()
	q.seq++
	name := fmt.Sprintf("%020d-%06d.json", time.Now().UnixNano(), q.seq%1000000)
	q.mu.Unlock()
	tmp := filepath.Join(q.dir, name+".tmp")
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(q.dir, name)); err != nil {
		os.Remove(tmp)
		return err
	}
	select {
	case q.notify <- struct{}{}:
	default:
	}
	return nil
}

// Peek trả tối đa n tin cũ nhất, không xoá. File hỏng được chuyển sang dead.
func (q *Queue) Peek(n int) ([]Item, error) {
	names, err := q.names()
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, name := range names {
		if len(out) >= n {
			break
		}
		b, err := os.ReadFile(filepath.Join(q.dir, name))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		var m msg.Message
		if err := json.Unmarshal(b, &m); err != nil {
			if err := q.Dead([]string{name}); err != nil {
				return nil, err
			}
			continue
		}
		out = append(out, Item{Name: name, Msg: m})
	}
	return out, nil
}

// Len trả số tin đang chờ.
func (q *Queue) Len() (int, error) {
	names, err := q.names()
	return len(names), err
}

// Ack xoá các tin server đã nhận.
func (q *Queue) Ack(names []string) error {
	for _, n := range names {
		if err := os.Remove(filepath.Join(q.dir, n)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// Dead chuyển các tin server từ chối hẳn sang thư mục dead để người xem lại, không gửi nữa.
func (q *Queue) Dead(names []string) error {
	for _, n := range names {
		if err := os.Rename(filepath.Join(q.dir, n), filepath.Join(q.dead, n)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (q *Queue) names() ([]string, error) {
	entries, err := os.ReadDir(q.dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}
