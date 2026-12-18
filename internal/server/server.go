// Package server là API HTTP nhận và trả tin nhắn.
package server

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/truongnhan0311/zalo-collector/internal/msg"
	"github.com/truongnhan0311/zalo-collector/internal/store"
)

const (
	// MaxBodyBytes giới hạn kích thước một yêu cầu gửi tin.
	MaxBodyBytes = 16 << 20
	// MaxBatch là số tin tối đa trong một yêu cầu.
	MaxBatch = 1000
)

// Server giữ các phụ thuộc của API.
type Server struct {
	Store *store.Store
	Token string
	Log   *slog.Logger
	Now   func() time.Time // đổi được trong test
}

// Handler trả bộ định tuyến HTTP.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("POST /v1/messages", s.auth(http.HandlerFunc(s.postMessages)))
	mux.Handle("GET /v1/messages", s.auth(http.HandlerFunc(s.getMessages)))
	mux.Handle("GET /v1/groups", s.auth(http.HandlerFunc(s.getGroups)))
	return mux
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) auth(next http.Handler) http.Handler {
	want := []byte("Bearer " + s.Token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got := []byte(r.Header.Get("Authorization"))
		if s.Token == "" || subtle.ConstantTimeCompare(got, want) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) postMessages(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
	var batch []msg.Message
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&batch); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "invalid JSON: expected an array of messages")
		return
	}
	if len(batch) > MaxBatch {
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("at most %d messages per request", MaxBatch))
		return
	}
	for i := range batch {
		if err := batch[i].Validate(); err != nil {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("message %d: %v", i, err))
			return
		}
	}
	n, err := s.Store.Insert(r.Context(), batch, s.now())
	if err != nil {
		s.Log.Error("store insert failed", "error", err, "count", len(batch))
		writeError(w, http.StatusInternalServerError, "storage error")
		return
	}
	s.Log.Info("messages received", "count", len(batch), "inserted", n)
	writeJSON(w, http.StatusOK, map[string]int{"received": len(batch), "inserted": n})
}

func (s *Server) getMessages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.Filter{
		GroupID:  q.Get("group_id"),
		SenderID: q.Get("sender_id"),
		Query:    q.Get("q"),
		WithRaw:  q.Get("raw") == "1",
	}
	var err error
	if f.Before, err = parseTime(q.Get("before")); err != nil {
		writeError(w, http.StatusBadRequest, "before: "+err.Error())
		return
	}
	if f.Since, err = parseTime(q.Get("since")); err != nil {
		writeError(w, http.StatusBadRequest, "since: "+err.Error())
		return
	}
	if v := q.Get("limit"); v != "" {
		if f.Limit, err = strconv.Atoi(v); err != nil || f.Limit < 1 {
			writeError(w, http.StatusBadRequest, "limit must be a positive integer")
			return
		}
	} else {
		f.Limit = 100
	}
	msgs, err := s.Store.List(r.Context(), f)
	if err != nil {
		s.Log.Error("store list failed", "error", err)
		writeError(w, http.StatusInternalServerError, "storage error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"messages": msgs})
}

func (s *Server) getGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.Store.Groups(r.Context())
	if err != nil {
		s.Log.Error("store groups failed", "error", err)
		writeError(w, http.StatusInternalServerError, "storage error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

// parseTime nhận RFC3339 hoặc số mili giây Unix; chuỗi rỗng là "không lọc".
func parseTime(v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	if ms, err := strconv.ParseInt(v, 10, 64); err == nil {
		return time.UnixMilli(ms).UTC(), nil
	}
	t, err := time.Parse(time.RFC3339Nano, strings.ReplaceAll(v, " ", "+"))
	if err != nil {
		return time.Time{}, errors.New("expected RFC3339 time or unix milliseconds")
	}
	return t.UTC(), nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, code int, m string) {
	writeJSON(w, code, map[string]string{"error": m})
}
