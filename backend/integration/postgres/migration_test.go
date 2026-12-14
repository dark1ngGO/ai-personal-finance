//go:build postgres_integration

package postgres_test

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pressly/goose/v3"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/migration"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/schema"
	"github.com/dark1ngGO/ai-personal-finance/backend/migrations"
)

const gooseHistory = "SELECT coalesce(jsonb_agg(to_jsonb(g) ORDER BY id)::text,'[]') FROM goose_db_version g"

func runUp(t *testing.T, d database, applied ...int64) {
	t.Helper()
	pool := d.pool(t, "up")
	defer pool.close(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	result, stage, err := migration.Run(ctx, pool.db)
	check(t, "migration "+stage, err)
	equal(t, "ready schema version", result.Version, int64(1))
	if !slices.Equal(result.Applied, applied) {
		t.Fatalf("applied versions: got %v, want %v", result.Applied, applied)
	}
}

func versionOne(t *testing.T, conn querier) {
	t.Helper()
	version, err := schema.Check(t.Context(), func(ctx context.Context, query string) pgx.Row {
		return conn.QueryRow(ctx, query)
	})
	check(t, "readiness of migrated database", err)
	equal(t, "readiness version", version, int64(1))
	equal(t, "applied v1 rows", scalar[int](t, conn,
		"SELECT count(*) FROM goose_db_version WHERE version_id=1 AND is_applied"), 1)
}

func expectEmpty(t *testing.T, conn querier, history bool) {
	t.Helper()
	var tables, indexes, functions, triggers, constraints, v1Count int
	check(t, "read intermediate catalog", conn.QueryRow(t.Context(), `
		SELECT
		  (SELECT count(*) FROM pg_class WHERE relnamespace='public'::regnamespace
		    AND relkind='r' AND relname <> 'goose_db_version'),
		  (SELECT count(*) FROM pg_index i JOIN pg_class c ON c.oid=i.indrelid
		    WHERE c.relnamespace='public'::regnamespace AND c.relname <> 'goose_db_version'),
		  (SELECT count(*) FROM pg_proc WHERE pronamespace='public'::regnamespace),
		  (SELECT count(*) FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid
		    WHERE c.relnamespace='public'::regnamespace AND NOT t.tgisinternal),
		  (SELECT count(*) FROM pg_constraint c
		    WHERE connamespace='public'::regnamespace AND conrelid IS DISTINCT FROM
		      coalesce(to_regclass('goose_db_version')::oid,0))`).Scan(&tables, &indexes, &functions, &triggers, &constraints))
	if history {
		v1Count = scalar[int](t, conn, "SELECT count(*) FROM goose_db_version WHERE version_id=1 AND is_applied")
		equal(t, "latest Goose version after rollback", scalar[int](t, conn,
			"SELECT coalesce(max(version_id),0) FROM goose_db_version WHERE is_applied"), 0)
	} else {
		equal(t, "cold database has Goose history", scalar[bool](t, conn,
			"SELECT to_regclass('goose_db_version') IS NOT NULL"), false)
	}
	t.Logf("intermediate state: tables=%d indexes=%d functions=%d triggers=%d constraints=%d applied_v1=%d",
		tables, indexes, functions, triggers, constraints, v1Count)
	equal(t, "intermediate catalog and applied v1", [6]int{tables, indexes, functions, triggers, constraints, v1Count}, [6]int{})
}

// Catalog checks use object identities, not the server's rendering of DDL.
func catalog(t *testing.T, conn querier) string {
	t.Helper()
	var tables, constraints, indexes, routines, triggers []string
	check(t, "read migration structure", conn.QueryRow(t.Context(), `
		SELECT
		  ARRAY(SELECT relname::text FROM pg_class WHERE relnamespace='public'::regnamespace
		    AND relkind='r' AND relname <> 'goose_db_version' ORDER BY relname),
		  ARRAY(SELECT conname::text FROM pg_constraint WHERE connamespace='public'::regnamespace
		    AND conrelid <> 'goose_db_version'::regclass ORDER BY conname),
		  ARRAY(SELECT i.relname::text FROM pg_index x JOIN pg_class i ON i.oid=x.indexrelid
		    WHERE i.relnamespace='public'::regnamespace AND x.indrelid <> 'goose_db_version'::regclass ORDER BY i.relname),
		  ARRAY(SELECT proname::text FROM pg_proc WHERE pronamespace='public'::regnamespace ORDER BY proname),
		  ARRAY(SELECT tgname::text FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid
		    WHERE c.relnamespace='public'::regnamespace AND NOT t.tgisinternal ORDER BY tgname)`).
		Scan(&tables, &constraints, &indexes, &routines, &triggers))
	for _, objects := range []struct {
		kind string
		got  []string
		want string
	}{
		{"tables", tables, expectedTables},
		{"constraints", constraints, expectedConstraints},
		{"indexes", indexes, expectedIndexes},
		{"functions", routines, "enforce_category_kind_immutability enforce_transaction_immutability"},
		{"triggers", triggers, "categories_enforce_kind_immutability transactions_enforce_immutability"},
	} {
		equal(t, objects.kind, strings.Join(objects.got, " "), strings.Join(strings.Fields(objects.want), " "))
	}
	return scalar[string](t, conn, `
		SELECT jsonb_build_array(
		  (SELECT jsonb_agg(jsonb_build_array(c.relname,a.attname,format_type(a.atttypid,a.atttypmod),
		    a.attnotnull,coalesce(l.collname,'')) ORDER BY c.relname,a.attnum)
		   FROM pg_attribute a JOIN pg_class c ON c.oid=a.attrelid LEFT JOIN pg_collation l ON l.oid=a.attcollation
		   WHERE c.relnamespace='public'::regnamespace AND c.relkind='r' AND c.relname <> 'goose_db_version'
		     AND a.attnum>0 AND NOT a.attisdropped),
		  (SELECT jsonb_agg(jsonb_build_array(conname,contype,conkey,confkey,
		    confrelid::regclass::text,confdeltype,convalidated) ORDER BY conname)
		   FROM pg_constraint WHERE connamespace='public'::regnamespace AND conrelid <> 'goose_db_version'::regclass),
		  (SELECT jsonb_agg(jsonb_build_array(i.relname,x.indkey::text,x.indisunique,x.indpred IS NOT NULL,
		    x.indcollation::text,x.indisvalid) ORDER BY i.relname)
		   FROM pg_index x JOIN pg_class i ON i.oid=x.indexrelid
		   WHERE i.relnamespace='public'::regnamespace AND x.indrelid <> 'goose_db_version'::regclass),
		  (SELECT jsonb_agg(jsonb_build_array(tgname,c.relname,p.proname,tgenabled,tgtype) ORDER BY tgname)
		   FROM pg_trigger t JOIN pg_class c ON c.oid=t.tgrelid JOIN pg_proc p ON p.oid=t.tgfoid
		   WHERE c.relnamespace='public'::regnamespace AND NOT t.tgisinternal)
		)::text`)
}

func testMigrations(t *testing.T, control database) {
	clean := control.create(t, "clean")
	conn := clean.connect(t, "observe_up")
	var structure string

	if !t.Run("M01_clean_up", func(t *testing.T) {
		expectEmpty(t, conn, false)
		runUp(t, clean, 1)
		versionOne(t, conn)
		structure = catalog(t, conn)
	}) {
		t.FailNow()
	}

	t.Run("M02_repeat_up_preserves_rows_and_history", func(t *testing.T) {
		bankFixture(t, conn)
		exec(t, conn, bankInsert, uuid(41))
		exec(t, conn, "INSERT INTO seed_state VALUES ('demo_v1','2026-01-01')")
		before := migrationData(t, conn)
		history := scalar[string](t, conn, gooseHistory)
		usersOID := scalar[int64](t, conn, "SELECT 'users'::regclass::oid::bigint")
		runUp(t, clean)
		versionOne(t, conn)
		equal(t, "unchanged history", scalar[string](t, conn, gooseHistory), history)
		equal(t, "unchanged persisted rows", migrationData(t, conn), before)
		equal(t, "unchanged table OID", scalar[int64](t, conn, "SELECT 'users'::regclass::oid::bigint"), usersOID)
		equal(t, "unchanged catalog attributes", catalog(t, conn), structure)
	})

	fault := control.create(t, "fault")
	observer := fault.connect(t, "observe_fault")
	if t.Run("M03_transactional_rollback", func(t *testing.T) {
		expectEmpty(t, observer, false)
		pool := fault.pool(t, "fault_up")
		provider, err := goose.NewProvider(goose.DialectPostgres, pool.db, faultMigration(t))
		check(t, "configure fault migration", err)
		_, err = provider.Up(t.Context())
		expectSQL(t, err, "22012", "", "", "")
		expectEmpty(t, observer, true)
	}) {
		t.Run("M04_recovery", func(t *testing.T) {
			runUp(t, fault, 1)
			versionOne(t, observer)
			equal(t, "recovered catalog attributes", catalog(t, observer), structure)
			bankFixture(t, observer)
			exec(t, observer, bankInsert, uuid(41))
			equal(t, "persisted recovery transaction", scalar[string](t, observer,
				"SELECT id::text FROM transactions"), uuid(41))
		})
	}

	t.Run("M05_down_then_up", func(t *testing.T) {
		down := control.create(t, "down")
		conn := down.connect(t, "observe_down")
		runUp(t, down, 1)
		bankFixture(t, conn)
		exec(t, conn, bankInsert, uuid(41))
		pool := down.pool(t, "down")
		provider, err := goose.NewProvider(goose.DialectPostgres, pool.db, migrations.SQL)
		check(t, "configure Goose Down", err)
		result, err := provider.Down(t.Context())
		check(t, "Goose Down", err)
		equal(t, "rolled back version", result.Source.Version, int64(1))
		expectEmpty(t, conn, true)
		runUp(t, down, 1)
		versionOne(t, conn)
		equal(t, "rebuilt catalog attributes", catalog(t, conn), structure)
		equal(t, "old transactions gone", scalar[int](t, conn, "SELECT count(*) FROM transactions"), 0)
		bankFixture(t, conn)
		exec(t, conn, bankInsert, uuid(42))
		equal(t, "persisted new transaction", scalar[string](t, conn,
			"SELECT id::text FROM transactions"), uuid(42))
	})
}

func migrationData(t *testing.T, conn querier) string {
	t.Helper()
	return scalar[string](t, conn, `
		SELECT jsonb_build_array(
		  (SELECT to_jsonb(u) FROM users u), (SELECT to_jsonb(a) FROM accounts a),
		  (SELECT to_jsonb(b) FROM import_batches b), (SELECT to_jsonb(t) FROM transactions t),
		  (SELECT to_jsonb(s) FROM seed_state s))::text`)
}

func faultMigration(t *testing.T) fs.FS {
	t.Helper()
	const migrationFile = "00001_initial_schema.sql"
	const down = "-- +goose Down"
	original, err := fs.ReadFile(migrations.SQL, migrationFile)
	check(t, "read embedded migration", err)
	upSQL, downSQL, found := bytes.Cut(original, []byte(down))
	if !found || bytes.Contains(downSQL, []byte(down)) ||
		!bytes.HasSuffix(bytes.TrimSpace(upSQL), []byte("FOR EACH ROW EXECUTE FUNCTION enforce_category_kind_immutability();")) {
		t.Fatal("invalid insertion point for the migration fault")
	}
	copied := fmt.Sprintf("%sSELECT 1 / 0;\n\n%s%s", upSQL, down, downSQL)
	return fstest.MapFS{migrationFile: {Data: []byte(copied)}}
}

const expectedTables = `
accounts budgets categories import_batches rejected_transfer_pairs seed_state sessions
transactions transfer_members transfers users
`

const expectedConstraints = `
accounts_currency_rub accounts_name_nonblank accounts_opening_balance_range accounts_pkey
accounts_user_fkey accounts_user_id_key budgets_category_fkey budgets_limit_range
budgets_month_first_day budgets_month_range budgets_pkey budgets_user_category_month_key
budgets_user_fkey categories_kind_allowed categories_name_nonblank categories_pkey
categories_user_fkey categories_user_id_key import_batches_account_fkey
import_batches_counts_nonnegative import_batches_period_valid import_batches_pkey
import_batches_user_account_id_key import_batches_user_fkey import_batches_user_id_key
rejected_transfer_pairs_credit_fkey rejected_transfer_pairs_debit_fkey
rejected_transfer_pairs_distinct rejected_transfer_pairs_pkey rejected_transfer_pairs_user_fkey
seed_state_demo_key seed_state_pkey sessions_csrf_token_length sessions_expiry_order
sessions_pkey sessions_token_hash_length sessions_user_fkey transactions_account_fkey
transactions_amount_nonzero transactions_amount_range transactions_bank_description_length
transactions_category_fkey transactions_import_batch_fkey transactions_operation_date_range
transactions_pkey transactions_source_allowed transactions_source_fields transactions_user_fkey
transactions_user_id_key transfer_members_pkey transfer_members_side_allowed
transfer_members_transaction_fkey transfer_members_transaction_key
transfer_members_transfer_fkey transfer_members_user_fkey transfers_pkey transfers_user_fkey
transfers_user_id_key users_email_key users_email_normalized users_pkey
`

const expectedIndexes = `
accounts_list_idx accounts_pkey accounts_user_id_key budgets_month_idx budgets_pkey
budgets_user_category_month_key categories_list_idx categories_pkey categories_user_id_key
import_batches_coverage_idx import_batches_pkey import_batches_user_account_id_key
import_batches_user_id_key rejected_transfer_pairs_credit_idx rejected_transfer_pairs_pkey
seed_state_pkey sessions_expires_idx sessions_pkey sessions_user_idx
transactions_active_account_date_idx transactions_active_amount_date_idx
transactions_active_category_date_idx transactions_active_date_idx
transactions_bank_identity_uidx transactions_pkey transactions_user_id_key
transfer_members_pkey transfer_members_transaction_key transfer_members_transfer_idx
transfers_list_idx transfers_pkey transfers_user_id_key users_email_key users_pkey
`
