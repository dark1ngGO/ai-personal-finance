//go:build postgres_integration

package postgres_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/migration"
)

const serverVersion = 170012

var hexToken = regexp.MustCompile(`^[0-9a-f]{32}$`)

type environment struct {
	port                            uint16
	user, password, control, marker string
}

type database struct {
	env  environment
	name string
}

func TestPostgres(t *testing.T) {
	env := loadEnvironment(t)
	// pgx can inherit connection and service settings from PG* variables.
	for _, entry := range os.Environ() {
		key, value, _ := strings.Cut(entry, "=")
		if strings.HasPrefix(key, "PG") || key == "DATABASE_URL" {
			check(t, "clear inherited connection settings", os.Unsetenv(key))
			t.Cleanup(func() { check(t, "restore inherited connection settings", os.Setenv(key, value)) })
		}
	}
	control := database{env, env.control}
	checkConn := control.connect(t, "control")
	t.Logf("verified PostgreSQL server_version_num=%d", serverVersion)
	check(t, "close initial connection", checkConn.Close(t.Context()))

	t.Run("migrations", func(t *testing.T) { testMigrations(t, control) })
	t.Run("sql_invariants", func(t *testing.T) { testInvariants(t, control.create(t, "invariants")) })
	t.Run("bank_concurrency", func(t *testing.T) { testBankConcurrency(t, control) })
	t.Run("goose_concurrency", func(t *testing.T) { testGooseConcurrency(t, control.create(t, "goose_race")) })
	t.Run("cancel_ddl", func(t *testing.T) { testCancelDDL(t, control.create(t, "cancel_ddl")) })
	t.Run("auth_repository", func(t *testing.T) { testAuthRepository(t, control.create(t, "auth_repository")) })
	t.Run("auth_http", func(t *testing.T) { testAuthHTTP(t, control.create(t, "auth_http")) })
}

func loadEnvironment(t *testing.T) environment {
	t.Helper()
	path := os.Getenv("FINANCE_POSTGRES_CONFIG")
	if path == "" {
		t.Fatal("FINANCE_POSTGRES_CONFIG is required; run make test-postgres")
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 512 {
		t.Fatal("integration configuration must be a private regular file")
	}
	raw, err := os.ReadFile(path)
	check(t, "read integration configuration", err)
	fields := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(fields) != 5 {
		t.Fatal("invalid integration configuration")
	}
	port, err := strconv.ParseUint(fields[0], 10, 16)
	if err != nil || port == 0 ||
		!hexToken.MatchString(fields[2]) || !hexToken.MatchString(fields[4]) ||
		fields[1] != "suite_"+fields[4] || fields[3] != "control_"+fields[4] {
		t.Fatal("invalid integration endpoint or run credentials")
	}
	return environment{uint16(port), fields[1], fields[2], fields[3], fields[4]}
}

func (d database) config(t *testing.T, application string) *pgx.ConnConfig {
	t.Helper()
	config, err := pgx.ParseConfig(fmt.Sprintf(
		"host=127.0.0.1 port=%d user=%s password=%s dbname=%s sslmode=disable connect_timeout=5 application_name=%s statement_timeout=25000 search_path=public,pg_catalog",
		d.env.port, d.env.user, d.env.password, d.name, application))
	check(t, "build integration connection configuration", err)
	return config
}

func (d database) verify(ctx context.Context, conn *pgx.Conn) error {
	peer, ok := conn.PgConn().Conn().RemoteAddr().(*net.TCPAddr)
	if !ok || !peer.IP.Equal(net.IPv4(127, 0, 0, 1)) || peer.Port != int(d.env.port) {
		return errors.New("connection endpoint mismatch")
	}
	var db, user, marker string
	var version int
	err := conn.QueryRow(ctx, `
		SELECT current_database(), current_user, current_setting('server_version_num')::integer,
			coalesce(shobj_description(oid, 'pg_database'), '')
		FROM pg_database WHERE datname=current_database()`).Scan(&db, &user, &version, &marker)
	if err != nil {
		return fmt.Errorf("read integration database identity: %w", err)
	}
	if db != d.name || user != d.env.user || version != serverVersion || marker != d.env.marker {
		return errors.New("integration database identity or marker mismatch")
	}
	return nil
}

func (d database) connect(t *testing.T, application string) *pgx.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := pgx.ConnectConfig(ctx, d.config(t, application))
	check(t, "connect to integration PostgreSQL", err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		check(t, "close PostgreSQL connection", conn.Close(ctx))
	})
	if err := d.verify(ctx, conn); err != nil {
		t.Fatalf("PostgreSQL identity verification failed: %s", identityFailure(err))
	}
	return conn
}

func identityFailure(err error) string {
	switch err.Error() {
	case "connection endpoint mismatch", "integration database identity or marker mismatch":
		return err.Error()
	default:
		return fmt.Sprintf("%T", err)
	}
}

func (d database) create(t *testing.T, name string) database {
	t.Helper()
	conn := d.connect(t, "create_database")
	target := database{d.env, name + "_" + d.env.marker}
	identifier := pgx.Identifier{target.name}.Sanitize()
	exec(t, conn, "CREATE DATABASE "+identifier)
	// The marker is validated hex. The database identifier is quoted by pgx.
	exec(t, conn, "COMMENT ON DATABASE "+identifier+" IS '"+d.env.marker+"'")
	check(t, "close database creator", conn.Close(t.Context()))
	return target
}

type migrationPool struct {
	db      *sql.DB
	cleanup migration.ConnectionCleanup
}

func (d database) pool(t *testing.T, application string) *migrationPool {
	t.Helper()
	pool := &migrationPool{}
	pool.db = stdlib.OpenDB(*d.config(t, application), stdlib.OptionAfterConnect(
		func(ctx context.Context, conn *pgx.Conn) error {
			if err := pool.cleanup.Track(ctx, conn); err != nil {
				return err
			}
			return d.verify(ctx, conn)
		},
	))
	pool.db.SetMaxOpenConns(2)
	t.Cleanup(func() { pool.close(t) })
	return pool
}

func (p *migrationPool) close(t *testing.T) {
	t.Helper()
	check(t, "close migration pool", p.db.Close())
	ctx, cancel := context.WithTimeout(context.Background(), 16*time.Second)
	defer cancel()
	check(t, "wait for pgx connection cleanup", p.cleanup.Wait(ctx))
}

func check(t *testing.T, operation string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		t.Fatalf("%s: SQLSTATE=%s constraint=%s table=%s column=%s", operation, pgErr.Code,
			pgErr.ConstraintName, pgErr.TableName, pgErr.ColumnName)
	}
	t.Fatalf("%s: %T", operation, err)
}

func expectSQL(t *testing.T, err error, code, constraint, table, column string) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		t.Fatalf("expected SQLSTATE=%s, got %T", code, err)
	}
	if pgErr.Code != code || constraint != "" && pgErr.ConstraintName != constraint ||
		table != "" && pgErr.TableName != table || column != "" && pgErr.ColumnName != column {
		t.Fatalf("expected %s %s %s %s, got %s %s %s %s", code, constraint, table, column,
			pgErr.Code, pgErr.ConstraintName, pgErr.TableName, pgErr.ColumnName)
	}
}

type executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}

func exec(t *testing.T, conn executor, query string, args ...any) {
	t.Helper()
	_, err := conn.Exec(t.Context(), query, args...)
	check(t, "execute fixture SQL", err)
}

func scalar[T comparable](t *testing.T, conn querier, query string, args ...any) T {
	t.Helper()
	var value T
	check(t, "read fixture SQL", conn.QueryRow(t.Context(), query, args...).Scan(&value))
	return value
}

func equal[T comparable](t *testing.T, label string, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("%s: got %v, want %v", label, got, want)
	}
}

func begin(t *testing.T, conn *pgx.Conn) pgx.Tx {
	t.Helper()
	tx, err := conn.Begin(t.Context())
	check(t, "begin SQL transaction", err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := tx.Rollback(ctx); !errors.Is(err, pgx.ErrTxClosed) {
			check(t, "roll back SQL transaction", err)
		}
	})
	return tx
}
