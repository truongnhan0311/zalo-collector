// Lệnh collector: đăng nhập Zalo, nghe tin nhắn nhóm, xếp vào hàng đợi trên đĩa và gửi về server.
package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/amrakk/zcago/model"
	"golang.org/x/sync/errgroup"

	"github.com/truongnhan0311/zalo-collector/internal/config"
	"github.com/truongnhan0311/zalo-collector/internal/normalize"
	"github.com/truongnhan0311/zalo-collector/internal/queue"
	"github.com/truongnhan0311/zalo-collector/internal/sender"
	"github.com/truongnhan0311/zalo-collector/internal/source"
)

func main() {
	envFile := flag.String("env", ".env", "file .env")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(*envFile, log); err != nil && err != context.Canceled {
		log.Error("collector stopped", "error", err)
		os.Exit(1)
	}
}

func run(envFile string, log *slog.Logger) error {
	if err := config.LoadDotEnv(envFile); err != nil {
		return err
	}
	cfg, err := config.LoadCollector()
	if err != nil {
		return err
	}
	q, err := queue.Open(cfg.QueueDir)
	if err != nil {
		return err
	}
	if n, err := q.Len(); err == nil && n > 0 {
		log.Info("resuming queued messages", "count", n)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	src := &source.Zalo{
		SessionFile: cfg.SessionFile,
		QRPath:      cfg.QRPath,
		Allow:       cfg.GroupAllowlist,
		MinBackoff:  5 * time.Second,
		MaxBackoff:  cfg.MaxBackoff,
		Log:         log.With("part", "zalo"),
		Emit: func(gm model.GroupMessage, groupName string) error {
			m, err := normalize.Group(gm, groupName, time.Now())
			if err != nil {
				log.Warn("skip message that cannot be normalized", "error", err, "group", gm.ThreadID())
				return nil
			}
			return q.Put(m)
		},
	}
	snd := &sender.Sender{
		Queue:      q,
		URL:        cfg.ServerURL,
		Token:      cfg.Token,
		Client:     &http.Client{Timeout: 60 * time.Second},
		BatchSize:  cfg.BatchSize,
		Interval:   cfg.SendInterval,
		MinBackoff: time.Second,
		MaxBackoff: cfg.MaxBackoff,
		Log:        log.With("part", "sender"),
	}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error { return src.Run(gctx) })
	g.Go(func() error { return snd.Run(gctx) })
	return g.Wait()
}
