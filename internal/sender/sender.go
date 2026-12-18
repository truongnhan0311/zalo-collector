// Package sender lấy tin từ hàng đợi và gửi về server, thử lại với thời gian chờ tăng dần khi lỗi.
package sender

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
	"github.com/truongnhan0311/zalo-collector/internal/queue"
)

// Sender gửi tin nhắn theo lô.
type Sender struct {
	Queue      *queue.Queue
	URL        string // gốc server, ví dụ https://example.com
	Token      string
	Client     *http.Client
	BatchSize  int
	Interval   time.Duration // chờ tối đa giữa hai lần kiểm hàng đợi khi không có tín hiệu
	MinBackoff time.Duration
	MaxBackoff time.Duration
	Log        *slog.Logger
}

// Kết quả một lần gửi.
type result int

const (
	sent     result = iota // server đã nhận: xoá khỏi hàng
	retry                  // lỗi tạm (mạng, 5xx, 401, 429): giữ lại, chờ rồi thử lại
	rejected               // server từ chối nội dung (4xx khác): không gửi lại nguyên lô
)

// Run chạy tới khi ctx bị huỷ.
func (s *Sender) Run(ctx context.Context) error {
	backoff := s.MinBackoff
	batch := s.BatchSize
	singles := 0 // số tin còn phải gửi từng tin một sau khi một lô bị từ chối
	doneOne := func() {
		if singles > 0 {
			if singles--; singles == 0 {
				batch = s.BatchSize
			}
		}
	}
	for {
		items, err := s.Queue.Peek(batch)
		if err != nil {
			return fmt.Errorf("đọc hàng đợi: %w", err)
		}
		if len(items) == 0 {
			batch, singles = s.BatchSize, 0
			if !wait(ctx, s.Interval, s.Queue.Notify()) {
				return ctx.Err()
			}
			continue
		}
		names := make([]string, len(items))
		msgs := make([]msg.Message, len(items))
		for i, it := range items {
			names[i], msgs[i] = it.Name, it.Msg
		}
		switch r, detail := s.post(ctx, msgs); r {
		case sent:
			if err := s.Queue.Ack(names); err != nil {
				return fmt.Errorf("xoá tin đã gửi: %w", err)
			}
			s.Log.Info("batch sent", "count", len(items))
			backoff = s.MinBackoff
			doneOne()
		case rejected:
			if len(items) > 1 {
				// Có tin lỗi trong lô: gửi từng tin để chỉ bỏ đúng tin lỗi.
				s.Log.Warn("batch rejected, retrying one by one", "count", len(items), "detail", detail)
				batch, singles = 1, len(items)
				continue
			}
			s.Log.Error("message rejected by server, moved to dead", "file", names[0], "detail", detail)
			if err := s.Queue.Dead(names); err != nil {
				return fmt.Errorf("chuyển tin lỗi: %w", err)
			}
			doneOne()
		case retry:
			d := jitter(backoff)
			s.Log.Warn("send failed, will retry", "in", d.Round(time.Millisecond).String(), "detail", detail)
			if !sleep(ctx, d) {
				return ctx.Err()
			}
			backoff = min(backoff*2, s.MaxBackoff)
		}
	}
}

func (s *Sender) post(ctx context.Context, msgs []msg.Message) (result, string) {
	body, err := json.Marshal(msgs)
	if err != nil {
		return rejected, err.Error()
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodPost, s.URL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return retry, err.Error()
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.Token)
	resp, err := s.Client.Do(req)
	if err != nil {
		return retry, err.Error()
	}
	defer resp.Body.Close()
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	switch c := resp.StatusCode; {
	case c >= 200 && c < 300:
		return sent, ""
	case c == http.StatusUnauthorized, c == http.StatusRequestTimeout, c == http.StatusTooManyRequests, c >= 500:
		return retry, fmt.Sprintf("HTTP %d %s", c, bytes.TrimSpace(detail))
	default:
		return rejected, fmt.Sprintf("HTTP %d %s", c, bytes.TrimSpace(detail))
	}
}

// jitter trả d ± 20% để nhiều máy không thử lại cùng lúc.
func jitter(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return d*8/10 + time.Duration(rand.Int64N(int64(d)*4/10+1))
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

func wait(ctx context.Context, d time.Duration, notify <-chan struct{}) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-notify:
		return true
	case <-t.C:
		return true
	}
}
