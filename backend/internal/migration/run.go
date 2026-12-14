// Package migration applies the embedded PostgreSQL migrations.
package migration

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/schema"
	"github.com/dark1ngGO/ai-personal-finance/backend/migrations"
)

type Result struct {
	Applied []int64
	Version int64
}

func Run(ctx context.Context, db *sql.DB) (result Result, stage string, err error) {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return result, "configure_lock", err
	}
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.SQL,
		goose.WithSessionLocker(boundedUnlock{locker}), goose.WithVerbose(false))
	if err != nil {
		return result, "configure_goose", err
	}

	applied, err := provider.Up(ctx)
	for _, migration := range applied {
		result.Applied = append(result.Applied, migration.Source.Version)
	}
	if err != nil {
		return result, "up", err
	}
	result.Version, err = schema.Check(ctx, func(ctx context.Context, query string) pgx.Row {
		return db.QueryRowContext(ctx, query)
	})
	return result, "schema", err
}

// Goose detaches unlock from the canceled migration context. Give the
// standard locker a fresh, bounded grace period on the same connection.
type boundedUnlock struct {
	lock.SessionLocker
}

func (l boundedUnlock) SessionUnlock(ctx context.Context, conn *sql.Conn) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return l.SessionLocker.SessionUnlock(ctx, conn)
}

// ConnectionCleanup retains notification channels even when database/sql
// discards a physical connection before pgx has finished closing it.
type ConnectionCleanup struct {
	mu   sync.Mutex
	done []<-chan struct{}
}

// Track is called for every physical connection opened by pgx stdlib.
func (c *ConnectionCleanup) Track(_ context.Context, conn *pgx.Conn) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.done = append(c.done, conn.PgConn().CleanupDone())
	return nil
}

// Wait is called after the pool is closed and no more connections can be used.
// All connections share the caller's cleanup deadline.
func (c *ConnectionCleanup) Wait(ctx context.Context) error {
	c.mu.Lock()
	done := c.done
	c.mu.Unlock()

	for _, ch := range done {
		select {
		case <-ch:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return ctx.Err()
}
