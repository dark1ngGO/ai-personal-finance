package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/config"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/handler"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/middleware"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/schema"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/transport"
	"github.com/go-chi/chi/v5"
)

func main() {
	if len(os.Args) > 1 {
		if len(os.Args) == 2 && os.Args[1] == "healthcheck" && healthy() {
			return
		}
		os.Exit(1)
	}

	// Restrict newly created sockets until their final group mode is set.
	syscall.Umask(0077)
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

func serve(ctx context.Context) (result error) {
	cfg, err := config.LoadBackend(os.LookupEnv)
	if err != nil {
		return err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg.Database)
	if err != nil {
		return errors.New("could not initialize database pool")
	}
	defer pool.Close()

	unix, err := transport.Open(cfg.Socket)
	if err != nil {
		return err
	}
	defer func() { result = errors.Join(result, unix.Release()) }()
	tcp, err := net.Listen("tcp4", "127.0.0.1:"+config.Port)
	if err != nil {
		return errors.New("could not bind TCP health listener")
	}
	health := handler.Health(cfg.Version, func(ctx context.Context) error {
		_, err := schema.Check(ctx, func(ctx context.Context, query string) pgx.Row {
			return pool.QueryRow(ctx, query)
		})
		return err
	})
	public := httpServer(health)
	public.ConnContext = middleware.UnixConnContext
	return runHTTP(ctx, []endpoint{{public, unix}, {httpServer(health), tcp}}, 10*time.Second)
}

func httpServer(health http.HandlerFunc) *http.Server {
	router := chi.NewRouter()
	router.Get(handler.HealthPath, health)
	return &http.Server{
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
}

type endpoint struct {
	server   *http.Server
	listener net.Listener
}

func runHTTP(ctx context.Context, endpoints []endpoint, budget time.Duration) error {
	served := make(chan error, len(endpoints))
	for _, e := range endpoints {
		go func() { served <- e.server.Serve(e.listener) }()
	}
	pending := len(endpoints)
	var primary error
	select {
	case err := <-served:
		pending--
		primary = errors.Join(errors.New("HTTP listener stopped unexpectedly"), err)
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	stopped := make(chan error, len(endpoints))
	var group sync.WaitGroup
	for _, e := range endpoints {
		group.Go(func() {
			err := e.server.Shutdown(shutdown)
			if err != nil {
				err = errors.Join(err, e.server.Close())
			}
			stopped <- err
		})
	}
	group.Wait()
	close(stopped)
	for err := range stopped {
		primary = errors.Join(primary, err)
	}
	for range pending {
		if err := <-served; !errors.Is(err, http.ErrServerClosed) {
			primary = errors.Join(primary, err)
		}
	}
	return primary
}
