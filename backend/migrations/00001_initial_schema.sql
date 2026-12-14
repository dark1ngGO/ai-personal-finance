-- +goose Up
CREATE TABLE users (
    id UUID CONSTRAINT users_pkey PRIMARY KEY,
    email TEXT NOT NULL CONSTRAINT users_email_key UNIQUE,
    password_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT users_email_normalized CHECK (
        email <> '' AND email = lower(regexp_replace(email, '^[[:space:]]+|[[:space:]]+$', '', 'g'))
    )
);

CREATE TABLE sessions (
    token_hash BYTEA CONSTRAINT sessions_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT sessions_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    csrf_token BYTEA NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT sessions_token_hash_length CHECK (octet_length(token_hash) = 32),
    CONSTRAINT sessions_csrf_token_length CHECK (octet_length(csrf_token) = 32),
    CONSTRAINT sessions_expiry_order CHECK (expires_at > created_at)
);

CREATE TABLE accounts (
    id UUID CONSTRAINT accounts_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT accounts_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    name TEXT NOT NULL,
    currency CHAR(3) NOT NULL,
    opening_balance_minor BIGINT NOT NULL,
    archived_at TIMESTAMPTZ,
    CONSTRAINT accounts_user_id_key UNIQUE (user_id, id),
    CONSTRAINT accounts_name_nonblank CHECK (name ~ '[^[:space:]]'),
    CONSTRAINT accounts_currency_rub CHECK (currency = 'RUB'),
    CONSTRAINT accounts_opening_balance_range CHECK (opening_balance_minor BETWEEN -100000000000000 AND 100000000000000)
);

CREATE TABLE categories (
    id UUID CONSTRAINT categories_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT categories_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    name TEXT NOT NULL,
    kind TEXT NOT NULL,
    archived_at TIMESTAMPTZ,
    CONSTRAINT categories_user_id_key UNIQUE (user_id, id),
    CONSTRAINT categories_name_nonblank CHECK (name ~ '[^[:space:]]'),
    CONSTRAINT categories_kind_allowed CHECK (kind IN ('income', 'expense'))
);

CREATE TABLE import_batches (
    id UUID CONSTRAINT import_batches_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT import_batches_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    account_id UUID NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    added_count INTEGER NOT NULL,
    known_count INTEGER NOT NULL,
    CONSTRAINT import_batches_user_id_key UNIQUE (user_id, id),
    CONSTRAINT import_batches_user_account_id_key UNIQUE (user_id, account_id, id),
    CONSTRAINT import_batches_account_fkey FOREIGN KEY (user_id, account_id)
        REFERENCES accounts (user_id, id) ON DELETE RESTRICT,
    CONSTRAINT import_batches_period_valid CHECK (
        period_start >= DATE '0001-01-01'
        AND period_end <= DATE '9999-12-31'
        AND period_start <= period_end
    ),
    CONSTRAINT import_batches_counts_nonnegative CHECK (added_count >= 0 AND known_count >= 0)
);

CREATE TABLE transactions (
    id UUID CONSTRAINT transactions_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT transactions_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    account_id UUID NOT NULL,
    category_id UUID,
    operation_date DATE NOT NULL,
    amount_minor BIGINT NOT NULL,
    description TEXT COLLATE "C" NOT NULL,
    note TEXT,
    source TEXT NOT NULL,
    import_batch_id UUID,
    occurrence_no INTEGER,
    deleted_at TIMESTAMPTZ,
    CONSTRAINT transactions_user_id_key UNIQUE (user_id, id),
    CONSTRAINT transactions_account_fkey FOREIGN KEY (user_id, account_id)
        REFERENCES accounts (user_id, id) ON DELETE RESTRICT,
    CONSTRAINT transactions_category_fkey FOREIGN KEY (user_id, category_id)
        REFERENCES categories (user_id, id) ON DELETE RESTRICT,
    CONSTRAINT transactions_import_batch_fkey FOREIGN KEY (user_id, account_id, import_batch_id)
        REFERENCES import_batches (user_id, account_id, id) ON DELETE RESTRICT,
    CONSTRAINT transactions_operation_date_range CHECK (operation_date BETWEEN DATE '0001-01-01' AND DATE '9999-12-31'),
    CONSTRAINT transactions_amount_range CHECK (amount_minor BETWEEN -100000000000000 AND 100000000000000),
    CONSTRAINT transactions_amount_nonzero CHECK (amount_minor <> 0),
    CONSTRAINT transactions_source_allowed CHECK (source IN ('manual', 'bank')),
    CONSTRAINT transactions_source_fields CHECK (
        (source = 'manual' AND import_batch_id IS NULL AND occurrence_no IS NULL AND deleted_at IS NULL)
        OR (source = 'bank' AND import_batch_id IS NOT NULL AND occurrence_no IS NOT NULL AND occurrence_no > 0)
    ),
    CONSTRAINT transactions_bank_description_length CHECK (source <> 'bank' OR octet_length(description) <= 512)
);

CREATE TABLE transfers (
    id UUID CONSTRAINT transfers_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT transfers_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT transfers_user_id_key UNIQUE (user_id, id)
);

CREATE TABLE transfer_members (
    transfer_id UUID NOT NULL,
    user_id UUID NOT NULL CONSTRAINT transfer_members_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    transaction_id UUID NOT NULL,
    side TEXT NOT NULL,
    CONSTRAINT transfer_members_pkey PRIMARY KEY (transfer_id, side),
    CONSTRAINT transfer_members_transaction_key UNIQUE (transaction_id),
    CONSTRAINT transfer_members_side_allowed CHECK (side IN ('debit', 'credit')),
    CONSTRAINT transfer_members_transfer_fkey FOREIGN KEY (user_id, transfer_id)
        REFERENCES transfers (user_id, id) ON DELETE CASCADE,
    CONSTRAINT transfer_members_transaction_fkey FOREIGN KEY (user_id, transaction_id)
        REFERENCES transactions (user_id, id) ON DELETE RESTRICT
);

CREATE TABLE rejected_transfer_pairs (
    user_id UUID NOT NULL CONSTRAINT rejected_transfer_pairs_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    debit_id UUID NOT NULL,
    credit_id UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT rejected_transfer_pairs_pkey PRIMARY KEY (user_id, debit_id, credit_id),
    CONSTRAINT rejected_transfer_pairs_distinct CHECK (debit_id <> credit_id),
    CONSTRAINT rejected_transfer_pairs_debit_fkey FOREIGN KEY (user_id, debit_id)
        REFERENCES transactions (user_id, id) ON DELETE CASCADE,
    CONSTRAINT rejected_transfer_pairs_credit_fkey FOREIGN KEY (user_id, credit_id)
        REFERENCES transactions (user_id, id) ON DELETE CASCADE
);

CREATE TABLE budgets (
    id UUID CONSTRAINT budgets_pkey PRIMARY KEY,
    user_id UUID NOT NULL CONSTRAINT budgets_user_fkey REFERENCES users (id) ON DELETE RESTRICT,
    category_id UUID NOT NULL,
    month_start DATE NOT NULL,
    limit_minor BIGINT NOT NULL,
    CONSTRAINT budgets_user_category_month_key UNIQUE (user_id, category_id, month_start),
    CONSTRAINT budgets_category_fkey FOREIGN KEY (user_id, category_id)
        REFERENCES categories (user_id, id) ON DELETE RESTRICT,
    CONSTRAINT budgets_month_range CHECK (month_start BETWEEN DATE '0001-01-01' AND DATE '9999-12-31'),
    CONSTRAINT budgets_month_first_day CHECK (EXTRACT(DAY FROM month_start) = 1),
    CONSTRAINT budgets_limit_range CHECK (limit_minor BETWEEN 0 AND 100000000000000)
);

CREATE TABLE seed_state (
    seed_key TEXT CONSTRAINT seed_state_pkey PRIMARY KEY,
    completed_at TIMESTAMPTZ NOT NULL,
    CONSTRAINT seed_state_demo_key CHECK (seed_key = 'demo_v1')
);

-- Deleted bank rows still participate in deduplication.
CREATE UNIQUE INDEX transactions_bank_identity_uidx
    ON transactions (user_id, account_id, operation_date, amount_minor, description COLLATE "C", occurrence_no)
    WHERE source = 'bank';

CREATE INDEX sessions_user_idx ON sessions (user_id);
CREATE INDEX sessions_expires_idx ON sessions (expires_at);
CREATE INDEX accounts_list_idx ON accounts (user_id, archived_at, id);
CREATE INDEX categories_list_idx ON categories (user_id, kind, archived_at, id);
CREATE INDEX import_batches_coverage_idx ON import_batches (user_id, account_id, period_start, period_end);
CREATE INDEX transactions_active_date_idx ON transactions (user_id, operation_date, id)
    WHERE deleted_at IS NULL;
CREATE INDEX transactions_active_account_date_idx ON transactions (user_id, account_id, operation_date)
    WHERE deleted_at IS NULL;
CREATE INDEX transactions_active_category_date_idx ON transactions (user_id, category_id, operation_date)
    WHERE deleted_at IS NULL;
CREATE INDEX transactions_active_amount_date_idx ON transactions (user_id, amount_minor, operation_date)
    WHERE deleted_at IS NULL;
CREATE INDEX transfers_list_idx ON transfers (user_id, created_at, id);
CREATE INDEX transfer_members_transfer_idx ON transfer_members (user_id, transfer_id);
CREATE INDEX rejected_transfer_pairs_credit_idx ON rejected_transfer_pairs (user_id, credit_id);
CREATE INDEX budgets_month_idx ON budgets (user_id, month_start, id);

-- +goose StatementBegin
CREATE FUNCTION enforce_transaction_immutability() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.source = 'bank' THEN
            RAISE EXCEPTION 'bank transactions cannot be physically deleted'
                USING ERRCODE = '23514', CONSTRAINT = 'transactions_bank_delete_forbidden';
        END IF;
        RETURN OLD;
    END IF;

    IF OLD.source IS DISTINCT FROM NEW.source THEN
        RAISE EXCEPTION 'transaction source is immutable'
            USING ERRCODE = '23514', CONSTRAINT = 'transactions_source_immutable';
    END IF;

    IF OLD.source = 'bank' THEN
        IF ROW(OLD.id, OLD.user_id, OLD.account_id, OLD.operation_date, OLD.amount_minor,
               OLD.description COLLATE "C", OLD.import_batch_id, OLD.occurrence_no)
           IS DISTINCT FROM
           ROW(NEW.id, NEW.user_id, NEW.account_id, NEW.operation_date, NEW.amount_minor,
               NEW.description COLLATE "C", NEW.import_batch_id, NEW.occurrence_no) THEN
            RAISE EXCEPTION 'bank transaction identity is immutable'
                USING ERRCODE = '23514', CONSTRAINT = 'transactions_bank_identity_immutable';
        END IF;

        IF OLD.deleted_at IS NOT NULL AND OLD.deleted_at IS DISTINCT FROM NEW.deleted_at THEN
            RAISE EXCEPTION 'bank transaction deletion timestamp is immutable once set'
                USING ERRCODE = '23514', CONSTRAINT = 'transactions_bank_deleted_at_immutable';
        END IF;
    END IF;

    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER transactions_enforce_immutability
    BEFORE UPDATE OR DELETE ON transactions
    FOR EACH ROW EXECUTE FUNCTION enforce_transaction_immutability();

-- +goose StatementBegin
CREATE FUNCTION enforce_category_kind_immutability() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF OLD.kind IS DISTINCT FROM NEW.kind THEN
        RAISE EXCEPTION 'category kind is immutable'
            USING ERRCODE = '23514', CONSTRAINT = 'categories_kind_immutable';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER categories_enforce_kind_immutability
    BEFORE UPDATE ON categories
    FOR EACH ROW EXECUTE FUNCTION enforce_category_kind_immutability();

-- +goose Down
DROP TRIGGER categories_enforce_kind_immutability ON categories;
DROP TRIGGER transactions_enforce_immutability ON transactions;
DROP FUNCTION enforce_category_kind_immutability();
DROP FUNCTION enforce_transaction_immutability();

DROP TABLE seed_state;
DROP TABLE budgets;
DROP TABLE rejected_transfer_pairs;
DROP TABLE transfer_members;
DROP TABLE transfers;
DROP TABLE transactions;
DROP TABLE import_batches;
DROP TABLE categories;
DROP TABLE accounts;
DROP TABLE sessions;
DROP TABLE users;
