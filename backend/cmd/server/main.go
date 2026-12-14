package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/config"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/handler"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/schema"
)

func main() {
	if len(os.Args) > 1 {
		if len(os.Args) == 2 && os.Args[1] == "healthcheck" && healthy() {
			return
		}
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := serve(ctx); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

func healthy() bool {
	client := http.Client{
		Timeout: 3 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	response, err := client.Get("http://127.0.0.1:" + config.Port + handler.HealthPath)
	if err != nil {
		return false
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			slog.Warn("could not close healthcheck response body")
		}
	}()
	return response.StatusCode == http.StatusOK
}

func serve(ctx context.Context) error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg.Database)
	if err != nil {
		return errors.New("could not initialize database pool")
	}
	defer pool.Close()

	listener, err := net.Listen("tcp", ":"+config.Port)
	if err != nil {
		return errors.New("could not bind HTTP listener")
	}
	server := &http.Server{
		Handler: handler.Router(cfg.Version, func(ctx context.Context) error {
			_, err := schema.Check(ctx, func(ctx context.Context, query string) pgx.Row {
				return pool.QueryRow(ctx, query)
			})
			return err
		}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	slog.Info("HTTP server listening", "port", config.Port)

	select {
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			return errors.New("HTTP server stopped unexpectedly")
		}
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if server.Shutdown(shutdown) != nil {
			_ = server.Close()
			return errors.New("HTTP server shutdown timed out")
		}
	}
	return nil
}
