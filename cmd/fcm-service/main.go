// Command fcm-service turns messages on the FCM queue into push notifications.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/efangly/smtrack-fcm-service/internal/config"
	"github.com/efangly/smtrack-fcm-service/internal/consumer"
	"github.com/efangly/smtrack-fcm-service/internal/push"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("startup failed", "error", err.Error())
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// Not ctx: the client's token source must outlive the shutdown signal.
	sender, err := push.NewFCM(context.Background(), cfg.ProjectID, cfg.DevTenantID)
	if err != nil {
		return err
	}
	c := &consumer.Consumer{
		URL:             cfg.RabbitMQURL,
		Queue:           cfg.Queue,
		DeadLetterQueue: cfg.DeadLetterQueue,
		Prefetch:        cfg.Prefetch,
		Handler:         consumer.NewHandler(sender, log),
		Log:             log,
	}

	// /healthz: the process is alive. /readyz: it is consuming the queue.
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(http.ResponseWriter, *http.Request) {})
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !c.Ready() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	server := &http.Server{Addr: cfg.HealthAddr, Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("health server failed", "error", err.Error())
			stop()
		}
	}()

	c.Run(ctx)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return server.Shutdown(shutdownCtx)
}
