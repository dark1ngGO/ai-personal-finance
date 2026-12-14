//go:build postgres_integration

package postgres_test

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func testInvariants(t *testing.T, d database) {
	runUp(t, d, 1)
	conn := d.connect(t, "invariants")
	catalog(t, conn)
	tx := begin(t, conn)

	// Preserve the TASK-008.1 fixture order while splitting named assertions
	// into Go tests with typed diagnostics and a savepoint per rejected write.
	if !t.Run("users_and_sessions", func(t *testing.T) {
		exec(t, tx, `INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000001', 'one@example.test', 'fixture',
			'2026-01-01'), ('00000000-0000-0000-0000-000000000002', 'two@example.test', 'fixture', '2026-01-01');`)
		rejectCase(t, tx, "user email duplicate", `INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000003','one@example.test','fixture','2026-01-01')`, "23505", "users_email_key", "users", "")
		rejectCase(t, tx, "email invalid 0", `INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000003','','fixture','2026-01-01')`, "23514", "users_email_normalized", "users", "")
		rejectCase(t, tx, "email invalid 1", `INSERT INTO users VALUES
			('00000000-0000-0000-0000-000000000003',' UP@example.test ','fixture','2026-01-01')`, "23514", "users_email_normalized", "users", "")
		rejectCase(t, tx, "email invalid 2", `INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000003',E'\t','fixture','2026-01-01')`, "23514", "users_email_normalized", "users", "")
		rejectCase(t, tx, "email NULL", `INSERT INTO users VALUES ('00000000-0000-0000-0000-000000000003',NULL,'fixture','2026-01-01')`, "23502", "", "users", "email")
		assertCase(t, tx, "two valid users", `SELECT coalesce(((SELECT count(*)=2 FROM users)),false)`)
		exec(t, tx, `INSERT INTO sessions VALUES
			(decode(repeat('00',32),'hex'),'00000000-0000-0000-0000-000000000001',decode(repeat('11',32),'hex'),'2026-01-01','2026-01-02');`)
		rejectCase(t, tx, "session duplicate", `INSERT INTO sessions SELECT * FROM sessions`, "23505", "sessions_pkey", "sessions", "")
		rejectCase(t, tx, "session hash length", `UPDATE sessions SET token_hash = decode('ff','hex')`, "23514", "sessions_token_hash_length", "sessions", "")
		rejectCase(t, tx, "session csrf length", `UPDATE sessions SET csrf_token = decode('ff','hex')`, "23514", "sessions_csrf_token_length", "sessions", "")
		rejectCase(t, tx, "session csrf NULL", `UPDATE sessions SET csrf_token = NULL`, "23502", "", "sessions", "csrf_token")
		rejectCase(t, tx, "session expiry", `UPDATE sessions SET expires_at = created_at`, "23514", "sessions_expiry_order", "sessions", "")
		rejectCase(t, tx, "session missing owner", `UPDATE sessions SET user_id = '00000000-0000-0000-0000-000000000009'`, "23503", "sessions_user_fkey", "sessions", "")
	}) {
		t.FailNow()
	}
	if !t.Run("accounts_and_categories", func(t *testing.T) {
		exec(t, tx, `INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000001','Account','RUB',0,NULL);
			INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000012','00000000-0000-0000-0000-000000000001','Account','RUB',100000000000000,NULL);
			INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000013','00000000-0000-0000-0000-000000000002','Account','RUB',-100000000000000,NULL);`)
		exec(t, tx, `INSERT INTO categories VALUES
			('00000000-0000-0000-0000-000000000021','00000000-0000-0000-0000-000000000001','Category','expense',NULL);
			INSERT INTO categories VALUES
			('00000000-0000-0000-0000-000000000022','00000000-0000-0000-0000-000000000002','Category','expense',NULL);
			INSERT INTO categories VALUES
			('00000000-0000-0000-0000-000000000023','00000000-0000-0000-0000-000000000001','Category','income',NULL);`)
		assertCase(t, tx, "accounts and categories accepted", `SELECT coalesce(((SELECT count(*)=3 AND sum(opening_balance_minor)=0 FROM accounts) AND (SELECT count(*)=3
			FROM categories)),false)`)
		rejectCase(t, tx, "account blank", `INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000001','   ','RUB',0,NULL)`, "23514", "accounts_name_nonblank", "accounts", "")
		rejectCase(t, tx, "account currency", `INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000001','Account','USD',0,NULL)`, "23514", "accounts_currency_rub", "accounts", "")
		rejectCase(t, tx, "account missing owner", `INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000009','Account','RUB',0,NULL)`, "23503", "accounts_user_fkey", "accounts", "")
		rejectCase(t, tx, "category blank", `INSERT INTO categories VALUES
			('00000000-0000-0000-0000-000000000024','00000000-0000-0000-0000-000000000001','   ','expense',NULL)`, "23514", "categories_name_nonblank", "categories", "")
		rejectCase(t, tx, "category kind invalid", `INSERT INTO categories VALUES
			('00000000-0000-0000-0000-000000000024','00000000-0000-0000-0000-000000000001','Category','other',NULL)`, "23514", "categories_kind_allowed", "categories", "")
		rejectCase(t, tx, "category kind immutable", `UPDATE categories SET kind='income' WHERE id='00000000-0000-0000-0000-000000000021'`, "23514", "categories_kind_immutable", "categories", "")
	}) {
		t.FailNow()
	}
	if !t.Run("import_batches", func(t *testing.T) {
		exec(t, tx, `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000031','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','2026-01-01','2026-01-01','2026-01-01',0,0);
			INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000032','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','2026-01-01','2026-01-01','2026-01-01',0,2);
			INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000033','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000012','2026-01-01','2026-01-01','2026-01-01',0,0);
			INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000034','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000013','2026-01-01','2026-01-01','2026-01-01',0,0);`)
		exec(t, tx, `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000035','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','0001-01-01','9999-12-31','2026-01-01',0,0);`)
		assertCase(t, tx, "valid empty and repeat batches", `SELECT coalesce(((SELECT count(*)=5 AND sum(known_count)=2 FROM import_batches)),false)`)
		rejectCase(t, tx, "batch foreign account", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000013','2026-01-01','2026-01-01','2026-01-01',0,0)`, "23503", "import_batches_account_fkey", "import_batches", "")
		rejectCase(t, tx, "batch missing account", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000019','2026-01-01','2026-01-01','2026-01-01',0,0)`, "23503", "import_batches_account_fkey", "import_batches", "")
		rejectCase(t, tx, "reversed import period", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','2026-01-02','2026-01-01','2026-01-01',0,0)`, "23514", "import_batches_period_valid", "import_batches", "")
		rejectCase(t, tx, "infinite import period", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','2026-01-01','infinity','2026-01-01',0,0)`, "23514", "import_batches_period_valid", "import_batches", "")
		rejectCase(t, tx, "negative added", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','2026-01-01','2026-01-01','2026-01-01',-1,0)`, "23514", "import_batches_counts_nonnegative", "import_batches", "")
		rejectCase(t, tx, "negative known", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','2026-01-01','2026-01-01','2026-01-01',0,-1)`, "23514", "import_batches_counts_nonnegative", "import_batches", "")
		rejectCase(t, tx, "NULL batch date", `INSERT INTO import_batches VALUES
			('00000000-0000-0000-0000-000000000036','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01','2026-01-01',0,0)`, "23502", "", "import_batches", "period_start")
	}) {
		t.FailNow()
	}
	if !t.Run("transaction_shape", func(t *testing.T) {
		rejectCase(t, tx, "foreign transaction account", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000013',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23503", "transactions_account_fkey", "transactions", "")
		rejectCase(t, tx, "missing transaction account", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000019',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23503", "transactions_account_fkey", "transactions", "")
		rejectCase(t, tx, "foreign transaction category", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000022','2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23503", "transactions_category_fkey", "transactions", "")
		rejectCase(t, tx, "missing transaction category", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000029','2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23503", "transactions_category_fkey", "transactions", "")
		rejectCase(t, tx, "foreign transaction batch", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000034',1,NULL)`, "23503", "transactions_import_batch_fkey", "transactions", "")
		rejectCase(t, tx, "missing transaction batch", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000039',1,NULL)`, "23503", "transactions_import_batch_fkey", "transactions", "")
		rejectCase(t, tx, "wrong account batch same owner", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000033',1,NULL)`, "23503", "transactions_import_batch_fkey", "transactions", "")
		rejectCase(t, tx, "unknown source", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'other','00000000-0000-0000-0000-000000000031',1,NULL)`, "23514", "transactions_source_allowed", "transactions", "")
		rejectCase(t, tx, "NULL source", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,NULL,'00000000-0000-0000-0000-000000000031',1,NULL)`, "23502", "", "transactions", "source")
		rejectCase(t, tx, "NULL owner", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080',NULL,'00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23502", "", "transactions", "user_id")
		rejectCase(t, tx, "bank NULL batch", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank',NULL,1,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "bank NULL occurrence", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',NULL,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "bank both fields NULL", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank',NULL,NULL,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "bank zero occurrence", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',0,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "bank negative occurrence", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',-1,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "manual with batch", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'manual','00000000-0000-0000-0000-000000000031',NULL,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "manual with occurrence", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,1,NULL)`, "23514", "transactions_source_fields", "transactions", "")
		rejectCase(t, tx, "manual with deleted_at", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,'2026-01-01')`, "23514", "transactions_source_fields", "transactions", "")
	}) {
		t.FailNow()
	}
	if !t.Run("bank_identity", func(t *testing.T) {
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000041','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);
			INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000042','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',2,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL);
			INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000044','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000012',NULL,'2026-01-01',100,'Coffee',NULL,'manual',NULL,NULL,NULL);
			INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000045','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000013',NULL,'2026-01-01',100,'Coffee',NULL,'manual',NULL,NULL,NULL);
			INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000046','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL);`)
		assertCase(t, tx, "two identical bank purchases", `SELECT coalesce(((SELECT array_agg(occurrence_no ORDER BY occurrence_no) = ARRAY[1,2] FROM transactions
			WHERE source='bank' AND description='Coffee')),false)`)
		rejectCase(t, tx, "duplicate in other batch", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000032',1,NULL)`, "23505", "transactions_bank_identity_uidx", "transactions", "")
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000050','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000051','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee ',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000052','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,' Coffee',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000053','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,U&'caf\00E9',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000054','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,U&'cafe\0301',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000055','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000056','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,E'line1\nline2',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000057','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,repeat('a',512),NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000058','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,repeat('é',256),NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL);`)
		rejectCase(t, tx, "513 ASCII bytes", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,repeat('a',513),NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL)`, "23514", "transactions_bank_description_length", "transactions", "")
		rejectCase(t, tx, "513 UTF8 bytes", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,repeat('é',256)||'x',NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL)`, "23514", "transactions_bank_description_length", "transactions", "")
		rejectCase(t, tx, "LF key after test CRLF conversion", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,replace(E'line1\r\nline2',E'\r\n',E'\n'),NULL,'bank','00000000-0000-0000-0000-000000000031',1,NULL)`, "23505", "transactions_bank_identity_uidx", "transactions", "")
		assertCase(t, tx, "C byte comparison and max key", `SELECT coalesce(((SELECT count(*)=11 AND count(DISTINCT description)=10 AND
			max(octet_length(description))=512 FROM transactions WHERE source='bank')),false)`)
		rejectCase(t, tx, "protected id", `UPDATE transactions SET id='00000000-0000-0000-0000-000000000080' WHERE
			id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		// Changing just the owner or account also breaks the batch reference.
		// PostgreSQL runs the identity trigger before checking the composite FK.
		rejectCase(t, tx, "protected user_id", `UPDATE transactions SET user_id='00000000-0000-0000-0000-000000000002' WHERE
			id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "protected account_id", `UPDATE transactions SET account_id='00000000-0000-0000-0000-000000000012' WHERE
			id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "protected operation_date", `UPDATE transactions SET operation_date='2026-01-02' WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "protected amount_minor", `UPDATE transactions SET amount_minor=-200 WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "protected description", `UPDATE transactions SET description='coffee' WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "protected import_batch_id", `UPDATE transactions SET import_batch_id='00000000-0000-0000-0000-000000000032' WHERE
			id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "protected occurrence_no", `UPDATE transactions SET occurrence_no=3 WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_identity_immutable", "transactions", "")
		rejectCase(t, tx, "bank to manual with valid manual shape", `UPDATE transactions SET source='manual',import_batch_id=NULL,occurrence_no=NULL WHERE
			id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_source_immutable", "transactions", "")
		rejectCase(t, tx, "manual to bank with valid bank shape", `UPDATE transactions SET
			source='bank',import_batch_id='00000000-0000-0000-0000-000000000031',occurrence_no=3 WHERE
			id='00000000-0000-0000-0000-000000000043'`, "23514", "transactions_source_immutable", "transactions", "")
		rejectCase(t, tx, "physical bank deletion", `DELETE FROM transactions WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_delete_forbidden", "transactions", "")
		exec(t, tx, `UPDATE transactions SET category_id='00000000-0000-0000-0000-000000000021',note='before deletion' WHERE
			id='00000000-0000-0000-0000-000000000041';`)
		assertCase(t, tx, "valid bank category note and unchanged identity", `SELECT coalesce(((SELECT category_id='00000000-0000-0000-0000-000000000021' AND note='before deletion' AND
			source='bank' AND user_id='00000000-0000-0000-0000-000000000001' AND
			account_id='00000000-0000-0000-0000-000000000011' AND operation_date='2026-01-01'::date AND
			amount_minor=-100 AND description='Coffee' AND import_batch_id='00000000-0000-0000-0000-000000000031' AND
			occurrence_no=1 AND deleted_at IS NULL FROM transactions WHERE
			id='00000000-0000-0000-0000-000000000041')),false)`)
		exec(t, tx, `UPDATE categories SET name='Archived renamed', archived_at='2026-01-01' WHERE
			id='00000000-0000-0000-0000-000000000021';`)
		exec(t, tx, `UPDATE accounts SET name='Archived renamed', archived_at='2026-01-01' WHERE
			id='00000000-0000-0000-0000-000000000011';`)
		assertCase(t, tx, "archive preserves links", `SELECT coalesce(((SELECT c.archived_at IS NOT NULL AND a.archived_at IS NOT NULL AND
			c.name='Archived renamed' FROM transactions t JOIN categories c ON c.id=t.category_id JOIN accounts a ON
			a.id=t.account_id WHERE t.id='00000000-0000-0000-0000-000000000041')),false)`)
		exec(t, tx, `UPDATE transactions SET deleted_at='2026-01-01' WHERE id='00000000-0000-0000-0000-000000000041';`)
		rejectCase(t, tx, "duplicate after soft deletion", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000080','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100,'Coffee',NULL,'bank','00000000-0000-0000-0000-000000000032',1,NULL)`, "23505", "transactions_bank_identity_uidx", "transactions", "")
		rejectCase(t, tx, "restore bank transaction", `UPDATE transactions SET deleted_at=NULL WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_deleted_at_immutable", "transactions", "")
		rejectCase(t, tx, "replace deleted timestamp", `UPDATE transactions SET deleted_at='2026-01-02' WHERE id='00000000-0000-0000-0000-000000000041'`, "23514", "transactions_bank_deleted_at_immutable", "transactions", "")
		exec(t, tx, `UPDATE transactions SET deleted_at=deleted_at, note='after deletion', category_id=NULL WHERE
			id='00000000-0000-0000-0000-000000000041';`)
		assertCase(t, tx, "reconciliation sees unchanged deleted row", `SELECT coalesce(((SELECT id='00000000-0000-0000-0000-000000000041' AND deleted_at='2026-01-01'::timestamptz
			AND note='after deletion' AND category_id IS NULL AND occurrence_no=1 FROM transactions WHERE
			user_id='00000000-0000-0000-0000-000000000001' AND account_id='00000000-0000-0000-0000-000000000011' AND
			operation_date='2026-01-01' AND source='bank' AND description='Coffee' AND occurrence_no=1)),false)`)
	}) {
		t.FailNow()
	}
	if !t.Run("transfers", func(t *testing.T) {
		exec(t, tx, `INSERT INTO transfers VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','2026-01-01'),('00000000-0000-0000-0000-000000000062','00000000-0000-0000-0000-000000000001','2026-01-01'),('00000000-0000-0000-0000-000000000063','00000000-0000-0000-0000-000000000002','2026-01-01');`)
		rejectCase(t, tx, "invalid transfer side", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','other')`, "23514", "transfer_members_side_allowed", "transfer_members", "")
		rejectCase(t, tx, "foreign transfer header", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000063','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','debit')`, "23503", "transfer_members_transfer_fkey", "transfer_members", "")
		rejectCase(t, tx, "unknown transfer header", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000069','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','debit')`, "23503", "transfer_members_transfer_fkey", "transfer_members", "")
		rejectCase(t, tx, "foreign transfer transaction", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000045','debit')`, "23503", "transfer_members_transaction_fkey", "transfer_members", "")
		rejectCase(t, tx, "unknown transfer transaction", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000049','debit')`, "23503", "transfer_members_transaction_fkey", "transfer_members", "")
		exec(t, tx, `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','debit');
			INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000044','credit');`)
		assertCase(t, tx, "valid transfer pair", `SELECT coalesce(((SELECT array_agg(side ORDER BY side)=ARRAY['credit','debit'] FROM transfer_members WHERE
			transfer_id='00000000-0000-0000-0000-000000000061')),false)`)
		rejectCase(t, tx, "duplicate side", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000061','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000046','debit')`, "23505", "transfer_members_pkey", "transfer_members", "")
		rejectCase(t, tx, "double participation", `INSERT INTO transfer_members VALUES
			('00000000-0000-0000-0000-000000000062','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','debit')`, "23505", "transfer_members_transaction_key", "transfer_members", "")
		rejectCase(t, tx, "delete linked manual", `DELETE FROM transactions WHERE id='00000000-0000-0000-0000-000000000043'`, "23503", "transfer_members_transaction_fkey", "transactions", "")
		// Isolate each RESTRICT relationship so trigger order cannot select a
		// different FK when deleting a parent with multiple kinds of children.
		exec(t, tx, "INSERT INTO users VALUES ($1,'restrict@example.test','fixture','2026-01-01')", uuid(120))
		exec(t, tx, "INSERT INTO accounts VALUES ($1,$2,'Owner restriction','RUB',0,NULL)", uuid(121), uuid(120))
		rejectCase(t, tx, "delete used owner", "DELETE FROM users WHERE id=$1", "23503", "accounts_user_fkey", "users", "", uuid(120))
		exec(t, tx, "INSERT INTO accounts VALUES ($1,$2,'Batch restriction','RUB',0,NULL)", uuid(122), uuid(1))
		exec(t, tx, "INSERT INTO import_batches VALUES ($1,$2,$3,'2026-01-01','2026-01-01','2026-01-01',0,0)",
			uuid(123), uuid(1), uuid(122))
		rejectCase(t, tx, "delete used account", "DELETE FROM accounts WHERE id=$1", "23503", "import_batches_account_fkey", "accounts", "", uuid(122))
		rejectCase(t, tx, "delete used batch", `DELETE FROM import_batches WHERE id='00000000-0000-0000-0000-000000000031'`, "23503", "transactions_import_batch_fkey", "import_batches", "")
		transferRollback(t, tx)
		assertCase(t, tx, "second member failure rolls back header and first row", `SELECT coalesce((NOT EXISTS (SELECT FROM transfers WHERE id='00000000-0000-0000-0000-000000000064') AND NOT
			EXISTS (SELECT FROM transfer_members WHERE transfer_id='00000000-0000-0000-0000-000000000064')),false)`)
		exec(t, tx, `DELETE FROM transfers WHERE id='00000000-0000-0000-0000-000000000061';`)
		assertCase(t, tx, "transfer cascade preserves two transactions", `SELECT coalesce((NOT EXISTS (SELECT FROM transfer_members WHERE
			transfer_id='00000000-0000-0000-0000-000000000061') AND (SELECT count(*)=2 FROM transactions WHERE id IN
			('00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000044'))),false)`)
	}) {
		t.FailNow()
	}
	if !t.Run("rejected_pairs", func(t *testing.T) {
		exec(t, tx, `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000044','2026-01-01');
			INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000042','00000000-0000-0000-0000-000000000044','2026-01-01');`)
		rejectCase(t, tx, "duplicate rejected pair", `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000044','2026-01-01')`, "23505", "rejected_transfer_pairs_pkey", "rejected_transfer_pairs", "")
		rejectCase(t, tx, "same operation on both sides", `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000043','2026-01-01')`, "23514", "rejected_transfer_pairs_distinct", "rejected_transfer_pairs", "")
		rejectCase(t, tx, "foreign rejected debit", `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000045','00000000-0000-0000-0000-000000000044','2026-01-01')`, "23503", "rejected_transfer_pairs_debit_fkey", "rejected_transfer_pairs", "")
		rejectCase(t, tx, "foreign rejected credit", `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000045','2026-01-01')`, "23503", "rejected_transfer_pairs_credit_fkey", "rejected_transfer_pairs", "")
		rejectCase(t, tx, "missing rejected debit", `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000049','00000000-0000-0000-0000-000000000044','2026-01-01')`, "23503", "rejected_transfer_pairs_debit_fkey", "rejected_transfer_pairs", "")
		rejectCase(t, tx, "missing rejected credit", `INSERT INTO rejected_transfer_pairs VALUES
			('00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000043','00000000-0000-0000-0000-000000000049','2026-01-01')`, "23503", "rejected_transfer_pairs_credit_fkey", "rejected_transfer_pairs", "")
		exec(t, tx, `UPDATE transactions SET deleted_at='2026-01-01' WHERE id='00000000-0000-0000-0000-000000000042';`)
		assertCase(t, tx, "bank soft deletion preserves rejected pair", `SELECT coalesce((EXISTS (SELECT FROM rejected_transfer_pairs WHERE
			debit_id='00000000-0000-0000-0000-000000000042' AND
			credit_id='00000000-0000-0000-0000-000000000044')),false)`)
		exec(t, tx, `DELETE FROM transactions WHERE id='00000000-0000-0000-0000-000000000043';`)
		assertCase(t, tx, "manual debit deletion cascades precisely", `SELECT coalesce((NOT EXISTS (SELECT FROM rejected_transfer_pairs WHERE
			debit_id='00000000-0000-0000-0000-000000000043') AND EXISTS (SELECT FROM rejected_transfer_pairs WHERE
			debit_id='00000000-0000-0000-0000-000000000042')),false)`)
		exec(t, tx, `DELETE FROM transactions WHERE id='00000000-0000-0000-0000-000000000044';`)
		assertCase(t, tx, "manual credit deletion cascades", `SELECT coalesce((NOT EXISTS (SELECT FROM rejected_transfer_pairs)),false)`)
	}) {
		t.FailNow()
	}
	if !t.Run("budgets_and_seed", func(t *testing.T) {
		exec(t, tx, `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000071','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','2026-01-01',0);
			INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000072','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','2026-02-01',100000000000000);
			INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000073','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','0001-01-01',100);
			INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000074','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','9999-12-01',100);`)
		assertCase(t, tx, "budget boundaries accepted", `SELECT coalesce(((SELECT count(*)=4 AND min(limit_minor)=0 AND max(limit_minor)=100000000000000 FROM
			budgets)),false)`)
		rejectCase(t, tx, "duplicate monthly budget", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','2026-01-01',0)`, "23505", "budgets_user_category_month_key", "budgets", "")
		rejectCase(t, tx, "foreign budget category", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000022','2026-01-01',0)`, "23503", "budgets_category_fkey", "budgets", "")
		rejectCase(t, tx, "missing budget category", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000029','2026-01-01',0)`, "23503", "budgets_category_fkey", "budgets", "")
		rejectCase(t, tx, "budget mid-month", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','2026-02-02',0)`, "23514", "budgets_month_first_day", "budgets", "")
		rejectCase(t, tx, "budget month out of range", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','10000-01-01',0)`, "23514", "budgets_month_range", "budgets", "")
		rejectCase(t, tx, "budget negative", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','2026-01-01',-1)`, "23514", "budgets_limit_range", "budgets", "")
		rejectCase(t, tx, "budget too large", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000021','2026-01-01',9223372036854775807)`, "23514", "budgets_limit_range", "budgets", "")
		rejectCase(t, tx, "budget NULL category", `INSERT INTO budgets VALUES
			('00000000-0000-0000-0000-000000000075','00000000-0000-0000-0000-000000000001',NULL,'2026-01-01',0)`, "23502", "", "budgets", "category_id")
		exec(t, tx, "INSERT INTO categories VALUES ($1,$2,'Budget restriction','expense',NULL)", uuid(124), uuid(1))
		exec(t, tx, "INSERT INTO budgets VALUES ($1,$2,$3,'2026-01-01',0)", uuid(125), uuid(1), uuid(124))
		rejectCase(t, tx, "delete used category", "DELETE FROM categories WHERE id=$1", "23503", "budgets_category_fkey", "categories", "", uuid(124))
		exec(t, tx, `INSERT INTO seed_state VALUES ('demo_v1','2026-01-01');`)
		assertCase(t, tx, "seed marker demo_v1", `SELECT coalesce(((SELECT seed_key='demo_v1' AND completed_at='2026-01-01'::timestamptz FROM
			seed_state)),false)`)
		rejectCase(t, tx, "seed unknown key", `INSERT INTO seed_state VALUES ('other','2026-01-01')`, "23514", "seed_state_demo_key", "seed_state", "")
		rejectCase(t, tx, "seed duplicate", `INSERT INTO seed_state VALUES ('demo_v1','2026-01-01')`, "23505", "seed_state_pkey", "seed_state", "")
		rejectCase(t, tx, "seed NULL key", `INSERT INTO seed_state VALUES (NULL,'2026-01-01')`, "23502", "", "seed_state", "seed_key")
		assertCase(t, tx, "single persisted seed marker", `SELECT coalesce(((SELECT count(*)=1 FROM seed_state)),false)`)
	}) {
		t.FailNow()
	}
	if !t.Run("historical_calendar_and_money", func(t *testing.T) {
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000091','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'0001-01-01',100000000000000,'Coffee',NULL,'manual',NULL,NULL,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000092','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'9999-12-31',-100000000000000,'Coffee',NULL,'manual',NULL,NULL,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000093','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2000-02-29',-100,'Coffee',NULL,'manual',NULL,NULL,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000094','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'9999-11-30',-90000,'Coffee',NULL,'manual',NULL,NULL,NULL);`)
		exec(t, tx, `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000095','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'9999-12-01',-10000,'Coffee',NULL,'manual',NULL,NULL,NULL);`)
		assertCase(t, tx, "exact stored date and amount edges", `SELECT coalesce(((SELECT count(*)=2 AND min(amount_minor)=-100000000000000 AND
			max(amount_minor)=100000000000000 FROM transactions WHERE id IN
			('00000000-0000-0000-0000-000000000091','00000000-0000-0000-0000-000000000092'))),false)`)
		assertCase(t, tx, "December exclusive cutoff", `SELECT coalesce(((SELECT array_agg(id ORDER BY
			operation_date)=ARRAY['00000000-0000-0000-0000-000000000095'::uuid,'00000000-0000-0000-0000-000000000092'::uuid]
			AND sum(amount_minor)=-100000000010000 FROM transactions WHERE operation_date >= DATE '9999-12-01' AND
			operation_date < DATE '10000-01-01')),false)`)
		rejectCase(t, tx, "invalid calendar 10000-01-01", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'10000-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_operation_date_range", "transactions", "")
		rejectCase(t, tx, "invalid calendar infinity", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'infinity',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_operation_date_range", "transactions", "")
		rejectCase(t, tx, "invalid calendar -infinity", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'-infinity',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_operation_date_range", "transactions", "")
		rejectCase(t, tx, "invalid calendar 0000-01-01", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'0000-01-01',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "22008", "", "transactions", "")
		rejectCase(t, tx, "invalid calendar 1900-02-29", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'1900-02-29',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "22008", "", "transactions", "")
		rejectCase(t, tx, "invalid calendar 2026-02-30", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-02-30',-100,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "22008", "", "transactions", "")
		rejectCase(t, tx, "invalid amount 0", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',0,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_amount_nonzero", "transactions", "")
		rejectCase(t, tx, "invalid amount 100000000000001", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',100000000000001,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_amount_range", "transactions", "")
		rejectCase(t, tx, "invalid amount -100000000000001", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-100000000000001,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_amount_range", "transactions", "")
		rejectCase(t, tx, "invalid amount 9223372036854775807", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',9223372036854775807,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_amount_range", "transactions", "")
		rejectCase(t, tx, "invalid amount -9223372036854775808", `INSERT INTO transactions VALUES
			('00000000-0000-0000-0000-000000000096','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000011',NULL,'2026-01-01',-9223372036854775808,'Coffee',NULL,'manual',NULL,NULL,NULL)`, "23514", "transactions_amount_range", "transactions", "")
		rejectCase(t, tx, "opening balance minimum BIGINT", `INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000001','Account','RUB',-9223372036854775808,NULL)`, "23514", "accounts_opening_balance_range", "accounts", "")
		rejectCase(t, tx, "opening balance maximum BIGINT", `INSERT INTO accounts VALUES
			('00000000-0000-0000-0000-000000000014','00000000-0000-0000-0000-000000000001','Account','RUB',9223372036854775807,NULL)`, "23514", "accounts_opening_balance_range", "accounts", "")
		assertCase(t, tx, "numeric aggregate outside int64", `SELECT coalesce(((SELECT pg_typeof(sum(t.amount_minor))='numeric'::regtype AND
			sum(t.amount_minor)=10000000000000000000::numeric AND -sum(t.amount_minor)=-10000000000000000000::numeric
			FROM transactions t CROSS JOIN generate_series(1,100000) WHERE
			id='00000000-0000-0000-0000-000000000091')),false)`)
	}) {
		t.FailNow()
	}
	t.Run("required_columns_and_primary_keys", func(t *testing.T) { requiredColumnsAndKeys(t, tx) })
	t.Run("ownership_and_bank_scope", func(t *testing.T) { ownershipAndBankScope(t, tx) })
	t.Run("approved_calendar_and_money", func(t *testing.T) { approvedCalendarAndMoney(t, tx) })
}

func assertCase(t *testing.T, tx pgx.Tx, name, query string) {
	t.Helper()
	if !t.Run(name, func(t *testing.T) {
		equal(t, "SQL assertion", scalar[bool](t, tx, query), true)
	}) {
		t.FailNow()
	}
}

func rejectCase(t *testing.T, tx pgx.Tx, name, query, code, constraint, table, column string, args ...any) {
	t.Helper()
	if !t.Run(name, func(t *testing.T) {
		target := pgx.Identifier{table}.Sanitize()
		snapshot := "SELECT coalesce(jsonb_agg(to_jsonb(r) ORDER BY to_jsonb(r))::text,'[]') FROM " + target + " r"
		before := scalar[string](t, tx, snapshot)
		exec(t, tx, "SAVEPOINT rejected_write")
		_, err := tx.Exec(t.Context(), query, args...)
		exec(t, tx, "ROLLBACK TO SAVEPOINT rejected_write")
		exec(t, tx, "RELEASE SAVEPOINT rejected_write")
		errorTable := ""
		if code == "23502" {
			errorTable = table
		}
		expectSQL(t, err, code, constraint, errorTable, column)
		equal(t, "target rows unchanged", scalar[string](t, tx, snapshot), before)
	}) {
		t.FailNow()
	}
}

func transferRollback(t *testing.T, tx pgx.Tx) {
	t.Helper()
	nested, err := tx.Begin(t.Context())
	check(t, "begin transfer savepoint", err)
	exec(t, nested, "INSERT INTO transfers VALUES ($1,$2,'2026-01-01')", uuid(64), uuid(1))
	exec(t, nested, "INSERT INTO transfer_members VALUES ($1,$2,$3,'debit')", uuid(64), uuid(1), uuid(46))
	_, err = nested.Exec(t.Context(), "INSERT INTO transfer_members VALUES ($1,$2,$3,'credit')", uuid(64), uuid(1), uuid(44))
	check(t, "roll back transfer savepoint", nested.Rollback(t.Context()))
	expectSQL(t, err, "23505", "transfer_members_transaction_key", "", "")
}

func requiredColumnsAndKeys(t *testing.T, tx pgx.Tx) {
	// The earlier cascade tests remove the rejected pairs; recreate a valid pair.
	exec(t, tx, "INSERT INTO rejected_transfer_pairs VALUES ($1,$2,$3,'2026-01-01')", uuid(1), uuid(91), uuid(92))
	// The original transfer was removed by the cascade fixture.
	exec(t, tx, "INSERT INTO transfer_members VALUES ($1,$2,$3,'debit')", uuid(62), uuid(1), uuid(91))
	for _, table := range []struct {
		name, required, duplicatePK string
	}{
		{"users", "id email password_hash created_at",
			"INSERT INTO users SELECT id,'duplicate-pk@example.test',password_hash,created_at FROM users LIMIT 1"},
		{"sessions", "token_hash user_id csrf_token created_at expires_at", ""},
		{"accounts", "id user_id name currency opening_balance_minor", "INSERT INTO accounts SELECT id,'00000000-0000-0000-0000-000000000002',name,currency,opening_balance_minor,archived_at FROM accounts WHERE user_id='00000000-0000-0000-0000-000000000001' LIMIT 1"},
		{"categories", "id user_id name kind", "INSERT INTO categories SELECT id,'00000000-0000-0000-0000-000000000002',name,kind,archived_at FROM categories WHERE user_id='00000000-0000-0000-0000-000000000001' LIMIT 1"},
		{"import_batches", "id user_id account_id period_start period_end created_at added_count known_count", ""},
		{"transactions", "id user_id account_id operation_date amount_minor description source",
			"INSERT INTO transactions SELECT id,'00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000013',NULL,operation_date,amount_minor,description,NULL,'manual',NULL,NULL,NULL FROM transactions WHERE user_id='00000000-0000-0000-0000-000000000001' LIMIT 1"},
		{"transfers", "id user_id created_at", ""},
		{"transfer_members", "transfer_id user_id transaction_id side", ""},
		{"rejected_transfer_pairs", "user_id debit_id credit_id created_at", ""},
		{"budgets", "id user_id category_id month_start limit_minor",
			"INSERT INTO budgets SELECT id,user_id,category_id,DATE '2027-01-01',limit_minor FROM budgets LIMIT 1"},
		{"seed_state", "seed_key completed_at", ""},
	} {
		target := pgx.Identifier{table.name}.Sanitize()
		if table.duplicatePK != "" {
			rejectCase(t, tx, table.name+"_duplicate_pk", table.duplicatePK, "23505", table.name+"_pkey", table.name, "")
		}
		for _, column := range strings.Fields(table.required) {
			query := "INSERT INTO " + target + " SELECT (jsonb_populate_record(NULL::" + target +
				", to_jsonb(r) || jsonb_build_object($1::text, NULL))).* FROM " + target + " r LIMIT 1"
			rejectCase(t, tx, table.name+"_null_"+column, query, "23502", "", table.name, column, column)
		}
	}

	// Test additional PKs in fixtures without competing enforcement. These
	// parents also have a UNIQUE constraint containing the primary key.
	for _, table := range []string{"import_batches", "transfers"} {
		target := pgx.Identifier{table}.Sanitize()
		query := "INSERT INTO " + target + " SELECT (jsonb_populate_record(NULL::" + target +
			", to_jsonb(r) || jsonb_build_object('user_id',$1::text"
		if table == "import_batches" {
			query += ",'account_id','00000000-0000-0000-0000-000000000013'"
		}
		query += "))).* FROM " + target + " r WHERE user_id=$2 LIMIT 1"
		rejectCase(t, tx, table+"_duplicate_pk", query, "23505", table+"_pkey", table, "", uuid(2), uuid(1))
	}

}

func approvedCalendarAndMoney(t *testing.T, tx pgx.Tx) {
	for _, bound := range []struct {
		name, start, end            string
		first, last, excluded       string
		firstID, lastID, excludedID int
	}{
		{"january_0001", "0001-01-01", "0001-02-01", "0001-01-01", "0001-01-31", "0001-02-01", 101, 102, 103},
		{"december_9999", "9999-12-01", "10000-01-01", "9999-12-01", "9999-12-31", "9999-11-30", 104, 105, 106},
	} {
		t.Run(bound.name, func(t *testing.T) {
			exec(t, tx, `INSERT INTO transactions
				(id,user_id,account_id,operation_date,amount_minor,description,source) VALUES
				($1,$4,$5,$6::text::date,-10000,$9,'manual'),
				($2,$4,$5,$7::text::date,-20000,$9,'manual'),
				($3,$4,$5,$8::text::date,-90000,$9,'manual')`,
				uuid(bound.firstID), uuid(bound.lastID), uuid(bound.excludedID), uuid(1), uuid(11),
				bound.first, bound.last, bound.excluded, bound.name)
			exec(t, tx, "UPDATE budgets SET limit_minor=50000 WHERE month_start=$1::text::date", bound.start)
			var ids, sum, spent, remaining string
			check(t, "read calendar fixture", tx.QueryRow(t.Context(), `
				SELECT string_agg(t.id::text, ',' ORDER BY operation_date),
				       sum(amount_minor)::text, (-sum(amount_minor))::text,
				       (b.limit_minor + sum(amount_minor))::text
				FROM transactions t JOIN budgets b ON b.user_id=t.user_id AND b.month_start=$1::text::date
				WHERE t.operation_date >= $1::text::date AND t.operation_date < $2::text::date
				  AND t.description=$3 GROUP BY b.limit_minor`, bound.start, bound.end, bound.name).
				Scan(&ids, &sum, &spent, &remaining))
			equal(t, "calendar selected IDs", ids, uuid(bound.firstID)+","+uuid(bound.lastID))
			equal(t, "signed sum", sum, "-30000")
			equal(t, "absolute expenses", spent, "30000")
			equal(t, "fixture limit minus expenses", remaining, "20000")
		})
	}
	t.Run("server_bigint_conversion", func(t *testing.T) {
		for _, overflow := range []string{"9223372036854775808", "-9223372036854775809"} {
			rejectCase(t, tx, overflow, "SELECT $1::text::bigint", "22003", "", "transactions", "", overflow)
		}
	})
	equal(t, "deleted bank row excluded by active SQL predicate", scalar[int](t, tx,
		"SELECT count(*) FROM transactions WHERE id=$1 AND deleted_at IS NULL", uuid(41)), 0)
}

func ownershipAndBankScope(t *testing.T, tx pgx.Tx) {
	// All owner links point to users(id). Some invalid owner fixtures would
	// also violate a composite FK, so inspect the standalone owner keys.
	equal(t, "standalone owner FKs", scalar[string](t, tx, `
		SELECT string_agg(c.conrelid::regclass::text, ',' ORDER BY c.conrelid::regclass::text)
		FROM pg_constraint c
		JOIN pg_attribute child ON child.attrelid=c.conrelid AND c.conkey=ARRAY[child.attnum]
		JOIN pg_attribute parent ON parent.attrelid=c.confrelid AND c.confkey=ARRAY[parent.attnum]
		WHERE c.contype='f' AND c.confrelid='users'::regclass AND c.confdeltype='r'
		  AND child.attname='user_id' AND parent.attname='id'`),
		"accounts,budgets,categories,import_batches,rejected_transfer_pairs,sessions,transactions,transfer_members,transfers")

	exec(t, tx, `INSERT INTO transactions
		(id,user_id,account_id,operation_date,amount_minor,description,source,import_batch_id,occurrence_no) VALUES
		($1,$3,$5,'2026-01-01',-100,'Coffee','bank',$7,1),
		($2,$4,$6,'2026-01-01',-100,'Coffee','bank',$8,1)`,
		uuid(111), uuid(112), uuid(1), uuid(2), uuid(12), uuid(13), uuid(33), uuid(34))
	equal(t, "bank key scoped to owner and account", scalar[string](t, tx,
		"SELECT string_agg(id::text, ',' ORDER BY id) FROM transactions WHERE id IN ($1,$2)", uuid(111), uuid(112)),
		uuid(111)+","+uuid(112))
}
