package migration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func TestRunWithCanceledContext(t *testing.T) {
	cfg, err := pgx.ParseConfig("postgres://finance@localhost:5432/finance?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	db := stdlib.OpenDB(*cfg)
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	result, stage, err := Run(ctx, db)
	if !errors.Is(err, context.Canceled) || stage != "up" || len(result.Applied) != 0 || result.Version != 0 {
		t.Fatalf("Run returned (%+v, %q, %v)", result, stage, err)
	}
}

func TestConnectionCleanup(t *testing.T) {
	closed, pending := make(chan struct{}), make(chan struct{})
	close(closed)
	cleanup := ConnectionCleanup{done: []<-chan struct{}{closed, pending}}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := cleanup.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait with pending physical cleanup returned %v", err)
	}
	close(pending)
	if err := cleanup.Wait(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait after the budget expired returned %v", err)
	}
	if err := cleanup.Wait(context.Background()); err != nil {
		t.Fatalf("Wait with all connections closed returned %v", err)
	}
}
