//go:build postgres_integration

package postgres_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3/lock"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/migration"
)

func uuid(suffix int) string {
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", suffix)
}

func bankFixture(t *testing.T, conn executor) {
	t.Helper()
	exec(t, conn, "INSERT INTO users VALUES ($1,'race@example.test','fixture','2026-01-01')", uuid(1))
	exec(t, conn, "INSERT INTO accounts VALUES ($1,$2,'Checking','RUB',0,NULL)", uuid(11), uuid(1))
	exec(t, conn, "INSERT INTO import_batches VALUES ($1,$2,$3,'2026-01-01','2026-01-01','2026-01-01',0,0)",
		uuid(31), uuid(1), uuid(11))
}

const bankInsert = `INSERT INTO transactions VALUES (
	$1,'00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',
	NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL)`

func waitForSQL(t *testing.T, observe *pgx.Conn, limit time.Duration, label, query string, args ...any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), limit)
	defer cancel()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		var ready bool
		err := observe.QueryRow(ctx, query, args...).Scan(&ready)
		if ctx.Err() != nil {
			t.Fatalf("deadline awaiting %s", label)
		}
		check(t, "observe "+label, err)
		if ready {
			t.Log("observed " + label)
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("deadline awaiting %s", label)
		case <-tick.C:
		}
	}
}

// A buffered result channel allows the worker to exit even if an observation
// fails. Cleanup cancels and joins the worker before closing its connections.
func worker[T any](t *testing.T, ctx context.Context, cancel context.CancelFunc, f func(context.Context) T) <-chan T {
	t.Helper()
	result := make(chan T, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		result <- f(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return result
}

func receive[T any](t *testing.T, ctx context.Context, result <-chan T) T {
	t.Helper()
	select {
	case value := <-result:
		return value
	case <-ctx.Done():
		t.Fatal("deadline awaiting SQL worker result")
		var zero T
		return zero
	}
}

const blockingSQL = "SELECT $1::integer = ANY(pg_blocking_pids($2::integer))"

func testBankConcurrency(t *testing.T, control database) {
	for _, scenario := range []struct {
		name        string
		commitFirst bool
	}{
		{"commit_first", true},
		{"rollback_first", false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			d := control.create(t, scenario.name)
			runUp(t, d, 1)
			observe := d.connect(t, "observe_bank")
			bankFixture(t, observe)
			a, b := d.connect(t, "bank_a"), d.connect(t, "bank_b")
			txA, txB := begin(t, a), begin(t, b)
			exec(t, txA, bankInsert, uuid(41))
			pidA, pidB := int32(a.PgConn().PID()), int32(b.PgConn().PID())
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			insert := worker(t, ctx, cancel, func(ctx context.Context) error {
				_, err := txB.Exec(ctx, bankInsert, uuid(42))
				return err
			})
			waitForSQL(t, observe, 8*time.Second, "bank B blocked by A", blockingSQL, pidA, pidB)
			equal(t, "uncommitted insert not visible", scalar[int](t, observe, "SELECT count(*) FROM transactions"), 0)

			winner := uuid(42)
			if scenario.commitFirst {
				check(t, "commit A", txA.Commit(t.Context()))
				expectSQL(t, receive(t, ctx, insert), "23505", "transactions_bank_identity_uidx", "", "")
				check(t, "roll back duplicate B", txB.Rollback(t.Context()))
				winner = uuid(41)
			} else {
				check(t, "roll back A", txA.Rollback(t.Context()))
				check(t, "insert B after A rollback", receive(t, ctx, insert))
				check(t, "commit B", txB.Commit(t.Context()))
			}
			equal(t, "sole persisted bank transaction", scalar[string](t, observe,
				"SELECT string_agg(id::text, ',' ORDER BY id) FROM transactions"), winner)
			equal(t, "remaining bank transaction locks", scalar[int](t, observe,
				"SELECT count(*) FROM pg_locks WHERE pid IN ($1,$2)", pidA, pidB), 0)
			t.Logf("bank transaction outcome: winner=%s, remaining locks=0", winner)
		})
	}
}

const advisoryLocks = `SELECT count(*) FROM pg_locks
	WHERE database=(SELECT oid FROM pg_database WHERE datname=current_database()) AND locktype='advisory'`

type runResult struct {
	result migration.Result
	stage  string
	err    error
}

func migrateWorker(t *testing.T, ctx context.Context, cancel context.CancelFunc, pool *migrationPool) <-chan runResult {
	t.Helper()
	return worker(t, ctx, cancel, func(ctx context.Context) runResult {
		result, stage, err := migration.Run(ctx, pool.db)
		return runResult{result, stage, err}
	})
}

func testGooseConcurrency(t *testing.T, d database) {
	holder := d.connect(t, "goose_holder")
	observe := d.connect(t, "observe_goose")
	expectEmpty(t, observe, false)
	exec(t, holder, "SELECT pg_advisory_lock($1)", lock.DefaultLockID)
	poolA, poolB := d.pool(t, "goose_a"), d.pool(t, "goose_b")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	a := migrateWorker(t, ctx, cancel, poolA)
	b := migrateWorker(t, ctx, cancel, poolB)
	waitForSQL(t, observe, 12*time.Second, "both Goose lock attempts", `
		SELECT count(DISTINCT application_name)=2 FROM pg_stat_activity
		WHERE datname=current_database() AND application_name IN ('goose_a','goose_b')
		  AND query='SELECT pg_try_advisory_lock($1)'`)
	// HasPending initializes the Goose history before acquiring the session lock.
	expectEmpty(t, observe, true)
	equal(t, "only the fixture holds an advisory lock", scalar[int](t, observe, advisoryLocks), 1)
	equal(t, "released fixture advisory lock", scalar[bool](t, holder,
		"SELECT pg_advisory_unlock($1)", lock.DefaultLockID), true)
	applied := 0
	for _, ch := range []<-chan runResult{a, b} {
		result := receive(t, ctx, ch)
		check(t, "concurrent migration "+result.stage, result.err)
		equal(t, "concurrent ready version", result.result.Version, int64(1))
		for _, version := range result.result.Applied {
			equal(t, "concurrently applied version", version, int64(1))
			applied++
		}
	}
	equal(t, "exactly one application across both migrators", applied, 1)
	versionOne(t, observe)
	catalog(t, observe)
	equal(t, "remaining Goose advisory locks", scalar[int](t, observe, advisoryLocks), 0)
	t.Log("both migrators completed; one v1 application; remaining advisory locks=0")
}

func testCancelDDL(t *testing.T, d database) {
	holder := d.connect(t, "ddl_holder")
	observe := d.connect(t, "observe_cancel")
	blocker := begin(t, holder)
	exec(t, blocker, "CREATE TABLE users (fixture integer)")
	pool := d.pool(t, "cancel_migrator")
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	result := migrateWorker(t, ctx, cancel, pool)
	waitForSQL(t, observe, 8*time.Second, "Goose DDL blocked by open fixture transaction", `
		SELECT EXISTS (
		  SELECT FROM pg_stat_activity WHERE datname=current_database() AND application_name='cancel_migrator'
		    AND query LIKE 'CREATE TABLE users%' AND $1::integer=ANY(pg_blocking_pids(pid))
		)`, int32(holder.PgConn().PID()))
	equal(t, "advisory lock before cancellation", scalar[int](t, observe, advisoryLocks), 1)
	cancel()
	join, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	outcome := receive(t, join, result)
	equal(t, "cancelled at Up", outcome.stage, "up")
	if outcome.err == nil {
		t.Fatal("cancelled migration returned success")
	}
	pool.close(t)
	equal(t, "cancelled migration sessions", scalar[int](t, observe,
		"SELECT count(*) FROM pg_stat_activity WHERE datname=current_database() AND application_name='cancel_migrator'"), 0)
	equal(t, "advisory locks after cancellation", scalar[int](t, observe, advisoryLocks), 0)
	equal(t, "fixture transaction still open", scalar[bool](t, blocker, "SELECT to_regclass('users') IS NOT NULL"), true)
	expectEmpty(t, observe, true)
	t.Log("cancelled session and advisory lock absent before releasing fixture")
	check(t, "release blocking DDL", blocker.Rollback(t.Context()))
	runUp(t, d, 1)
	versionOne(t, observe)
	catalog(t, observe)
	equal(t, "remaining advisory locks after recovery", scalar[int](t, observe, advisoryLocks), 0)
}
