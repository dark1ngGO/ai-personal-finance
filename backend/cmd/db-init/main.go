package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/config"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/migration"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/schema"
)

func main() {
	os.Exit(run())
}

func run() (exitCode int) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load(os.Getenv)
	if err != nil {
		slog.Error("db-init failed", "stage", "config", "error_type", "invalid_config")
		return 1
	}
	logger := slog.Default().With("app_version", cfg.Version)

	connConfig := cfg.Database.ConnConfig
	connConfig.ConnectTimeout = 5 * time.Second
	// Cancel blocked PostgreSQL statements before closing their session.
	// A socket deadline by itself can leave the server waiting on a lock.
	connConfig.BuildContextWatcherHandler = func(conn *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{
			Conn:          conn,
			DeadlineDelay: time.Second,
		}
	}
	var cleanup migration.ConnectionCleanup
	db := stdlib.OpenDB(*connConfig, stdlib.OptionAfterConnect(cleanup.Track))
	// The init uses a single physical connection at a time. database/sql
	// can replace a broken connection while pgx is still cleaning it up.
	db.SetMaxOpenConns(1)
	var result migration.Result
	defer func() {
		if err := db.Close(); err != nil {
			logFailure(logger, "close", err)
			exitCode = 1
		}
		// The driver may have discarded the connection before db.Close.
		// Wait with a fresh budget, including after SIGINT or SIGTERM.
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
		defer cancel()
		if err := cleanup.Wait(cleanupCtx); err != nil {
			logFailure(logger, "connection_cleanup", err)
			exitCode = 1
		}
		if exitCode == 0 {
			logger.Info("schema ready", "stage", "schema", "schema_version", result.Version,
				"seed", "planned in TASK-014")
		}
	}()

	if err := ping(ctx, db); err != nil {
		logFailure(logger, "connect", err)
		return 1
	}
	logger.Info("database connected", "stage", "connect")

	work, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var stage string
	result, stage, err = migration.Run(work, db)
	if stage == "schema" {
		logger.Info("migration Up completed", "stage", "up", "applied_versions", result.Applied)
	}
	if err != nil {
		logFailure(logger.With("schema_version", result.Version), stage, errors.Join(work.Err(), err))
		return 1
	}

	return 0
}

func ping(ctx context.Context, db *sql.DB) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return db.PingContext(ctx)
}

func logFailure(logger *slog.Logger, stage string, err error) {
	var postgresError *pgconn.PgError
	switch {
	case errors.Is(err, context.Canceled):
		logger.Error("db-init failed", "stage", stage, "error_type", "canceled")
	case errors.Is(err, context.DeadlineExceeded):
		logger.Error("db-init failed", "stage", stage, "error_type", "timeout")
	case errors.As(err, &postgresError):
		logger.Error("db-init failed", "stage", stage, "error_type", "postgres", "sqlstate", postgresError.Code)
	case errors.Is(err, schema.ErrUnexpectedVersion):
		logger.Error("db-init failed", "stage", stage, "error_type", "unexpected_schema_version")
	default:
		logger.Error("db-init failed", "stage", stage, "error_type", "operation_failed")
	}
}
