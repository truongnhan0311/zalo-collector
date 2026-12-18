// Package config đọc cấu hình từ biến môi trường và file .env (biến môi trường thật được ưu tiên).
package config

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// LoadDotEnv đọc file .env (nếu có) và đặt các biến chưa có trong môi trường.
func LoadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s:%d: thiếu dấu '='", path, n)
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		if _, exists := os.LookupEnv(k); !exists {
			os.Setenv(k, v)
		}
	}
	return sc.Err()
}

func str(k, def string) string {
	if v, ok := os.LookupEnv(k); ok && v != "" {
		return v
	}
	return def
}

func dur(k string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return d, nil
}

func integer(k string, def int) (int, error) {
	v := os.Getenv(k)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", k, err)
	}
	return n, nil
}

// Server là cấu hình của chương trình server.
type Server struct {
	ListenAddr string
	DBPath     string
	Token      string
}

// LoadServer đọc cấu hình server và kiểm tra.
func LoadServer() (Server, error) {
	s := Server{
		ListenAddr: str("LISTEN_ADDR", "127.0.0.1:8080"),
		DBPath:     str("DB_PATH", "data/messages.db"),
		Token:      os.Getenv("SERVER_TOKEN"),
	}
	return s, s.Check()
}

// Check kiểm các giá trị bắt buộc.
func (s Server) Check() error {
	if len(s.Token) < 16 {
		return errors.New("SERVER_TOKEN phải có ít nhất 16 ký tự")
	}
	return nil
}

// Collector là cấu hình của chương trình collector.
type Collector struct {
	SessionFile    string
	QRPath         string
	GroupAllowlist map[string]bool // rỗng = mọi nhóm
	ServerURL      string
	Token          string
	QueueDir       string
	BatchSize      int
	SendInterval   time.Duration
	MaxBackoff     time.Duration
}

// LoadCollector đọc cấu hình collector và kiểm tra.
func LoadCollector() (Collector, error) {
	c := Collector{
		SessionFile: str("ZALO_SESSION_FILE", "data/zalo-session.json"),
		QRPath:      str("ZALO_QR_PATH", "data/qr.png"),
		ServerURL:   strings.TrimRight(os.Getenv("SERVER_URL"), "/"),
		Token:       os.Getenv("SERVER_TOKEN"),
		QueueDir:    str("QUEUE_DIR", "data/queue"),
	}
	c.GroupAllowlist = ParseList(os.Getenv("GROUP_ALLOWLIST"))
	var err error
	if c.BatchSize, err = integer("SEND_BATCH_SIZE", 100); err != nil {
		return c, err
	}
	if c.SendInterval, err = dur("SEND_INTERVAL", 2*time.Second); err != nil {
		return c, err
	}
	if c.MaxBackoff, err = dur("MAX_BACKOFF", 5*time.Minute); err != nil {
		return c, err
	}
	return c, c.Check()
}

// Check kiểm các giá trị bắt buộc.
func (c Collector) Check() error {
	switch {
	case c.ServerURL == "":
		return errors.New("SERVER_URL là bắt buộc")
	case !strings.HasPrefix(c.ServerURL, "http://") && !strings.HasPrefix(c.ServerURL, "https://"):
		return errors.New("SERVER_URL phải bắt đầu bằng http:// hoặc https://")
	case len(c.Token) < 16:
		return errors.New("SERVER_TOKEN phải có ít nhất 16 ký tự")
	case c.BatchSize < 1:
		return errors.New("SEND_BATCH_SIZE phải >= 1")
	}
	return nil
}

// ParseList tách danh sách cách nhau bằng dấu phẩy thành tập hợp.
func ParseList(s string) map[string]bool {
	out := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out[p] = true
		}
	}
	return out
}
