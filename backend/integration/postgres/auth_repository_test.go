//go:build postgres_integration

package postgres_test

import (
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/repository"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/service"
)

const authEmail = "auth@example.test"
const authPassword = "SYNTHETIC_auth_password_🔒"

func authFixture(t *testing.T, db database) (repository.DB, service.Auth, *time.Time) {
	t.Helper()
	runUp(t, db, 1)
	conn := db.connect(t, "auth_fixture")
	hash, err := service.HashPassword(t.Context(), authPassword)
	check(t, "hash fixture password", err)
	now := time.Date(2026, 12, 14, 11, 0, 0, 123456789, time.UTC)
	exec(t, conn, `INSERT INTO users VALUES ($1::text::uuid, $2, $3, $4),
		($5::text::uuid, 'broken@example.test', 'SYNTHETIC_MALFORMED_PHC', $4)`,
		uuid(1), authEmail, hash, now, uuid(2))
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	auth := service.Auth{
		Users:  repository.Users{DB: conn},
		Logger: logger,
		Sessions: service.Sessions{
			Repository: repository.Sessions{DB: conn},
			Now:        func() time.Time { return now },
			Logger:     logger,
		},
	}
	return conn, auth, &now
}

func testAuthRepository(t *testing.T, db database) {
	conn, auth, now := authFixture(t, db)
	users := repository.Users{DB: conn}

	t.Run("canonical_email_uuid_and_errors", func(t *testing.T) {
		email, valid := service.NormalizeEmail("\tAUTH@EXAMPLE.TEST ")
		equal(t, "valid canonical email", valid, true)
		credentials, found, err := users.FindByEmail(t.Context(), email)
		check(t, "find email", err)
		equal(t, "email found", found, true)
		equal(t, "email owner", credentials.ID, uuid(1))
		user, found, err := users.FindByID(t.Context(), uuid(2))
		check(t, "find UUID", err)
		equal(t, "UUID found", found, true)
		equal(t, "UUID owner email", user.Email, "broken@example.test")
		for _, email := range []string{"unknown@example.test", "' OR 'x'='x"} {
			_, found, err = users.FindByEmail(t.Context(), email)
			check(t, "missing user by email", err)
			equal(t, "missing email", found, false)
		}
		_, found, err = users.FindByID(t.Context(), uuid(3))
		check(t, "missing user by UUID", err)
		equal(t, "missing UUID", found, false)
		_, _, err = users.FindByID(t.Context(), "invalid")
		expectSQL(t, err, "22P02", "", "", "")
		equal(t, "users unchanged", scalar[int](t, conn, "SELECT count(*) FROM users"), 2)
		equal(t, "no sessions inserted", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 0)
	})

	t.Run("lifecycle_and_concurrent_logout", func(t *testing.T) {
		otherConn := db.connect(t, "auth_concurrent")
		other := auth.Sessions
		other.Repository = repository.Sessions{DB: otherConn}
		otherAuth := auth
		otherAuth.Users = repository.Users{DB: otherConn}
		otherAuth.Sessions = other
		type loginResult struct {
			session model.Session
			token   string
			err     error
		}
		loginStart := make(chan struct{})
		logins := make(chan loginResult, 2)
		for _, instance := range []service.Auth{auth, otherAuth} {
			go func() {
				<-loginStart
				session, token, err := instance.Login(t.Context(), authEmail, authPassword)
				logins <- loginResult{session, token, err}
			}()
		}
		close(loginStart)
		result1, result2 := <-logins, <-logins
		check(t, "first concurrent login", result1.err)
		check(t, "second concurrent login", result2.err)
		first, token1 := result1.session, result1.token
		second, token2 := result2.session, result2.token
		if token1 == token2 || first.TokenHash == second.TokenHash {
			t.Fatal("login identifiers are not independent")
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(token1)
		check(t, "decode session token", err)
		hash := sha256.Sum256(raw)
		equal(t, "session hash", first.TokenHash, hash)
		equal(t, "stored hash matched", scalar[int](t, conn, "SELECT count(*) FROM sessions WHERE token_hash=$1", hash[:]), 1)
		equal(t, "raw token absent", scalar[int](t, conn, "SELECT count(*) FROM sessions WHERE token_hash=$1 OR csrf_token=$1", raw), 0)
		active, err := other.Lookup(t.Context(), token1)
		check(t, "recreated service lookup", err)
		equal(t, "owner", active.User.ID, uuid(1))
		equal(t, "stored CSRF", active.CSRFToken, first.CSRFToken)
		equal(t, "absolute TTL", active.ExpiresAt.Sub(active.CreatedAt), 24*time.Hour)
		equal(t, "stored expiry", active.ExpiresAt.Equal(first.ExpiresAt), true)

		*now = first.ExpiresAt.Add(-time.Microsecond)
		active, err = other.Lookup(t.Context(), token1)
		check(t, "last active microsecond", err)
		equal(t, "lookup did not renew", active.ExpiresAt.Equal(first.ExpiresAt), true)
		*now = first.ExpiresAt
		_, err = other.Lookup(t.Context(), token1)
		equal(t, "expiry boundary", errors.Is(err, service.ErrUnauthorized), true)
		equal(t, "expired row remains", scalar[int](t, conn, "SELECT count(*) FROM sessions WHERE token_hash=$1", hash[:]), 1)
		*now = first.CreatedAt

		start := make(chan struct{})
		outcomes := make(chan error, 2)
		for _, sessions := range []service.Sessions{auth.Sessions, other} {
			go func() {
				<-start
				outcomes <- sessions.Logout(t.Context(), first)
			}()
		}
		close(start)
		success, rejected := 0, 0
		for range 2 {
			err := <-outcomes
			switch {
			case err == nil:
				success++
			case errors.Is(err, service.ErrUnauthorized):
				rejected++
			default:
				check(t, "concurrent logout", err)
			}
		}
		equal(t, "successful logout", success, 1)
		equal(t, "rejected logout", rejected, 1)
		_, err = other.Lookup(t.Context(), token1)
		equal(t, "revoked cookie", errors.Is(err, service.ErrUnauthorized), true)
		active, err = other.Lookup(t.Context(), token2)
		check(t, "second session survives", err)
		equal(t, "second session", active.TokenHash, second.TokenHash)
	})

	t.Run("cleanup_batch_and_skip_locked", func(t *testing.T) {
		exec(t, conn, `INSERT INTO sessions
			SELECT decode(lpad(to_hex(n), 64, '0'), 'hex'), $1::text::uuid, decode(repeat('00',32),'hex'),
				$2::timestamptz - interval '2 hours', $2::timestamptz - interval '1 hour' + n * interval '1 microsecond'
			FROM generate_series(1, 202) n`, uuid(1), *now)
		lockConn := db.connect(t, "auth_expired_lock")
		tx := begin(t, lockConn)
		exec(t, tx, "SELECT token_hash FROM sessions WHERE expires_at <= $1 ORDER BY expires_at LIMIT 1 FOR UPDATE", *now)
		repo := repository.Sessions{DB: conn}
		check(t, "cleanup skips externally locked session", repo.DeleteExpired(t.Context(), *now))
		equal(t, "100 cleared", scalar[int](t, conn, "SELECT count(*) FROM sessions WHERE expires_at <= $1", *now), 102)

		concurrent := db.connect(t, "auth_expired_concurrent")
		start := make(chan struct{})
		outcomes := make(chan error, 2)
		for _, r := range []repository.Sessions{repo, {DB: concurrent}} {
			go func() {
				<-start
				outcomes <- r.DeleteExpired(t.Context(), *now)
			}()
		}
		close(start)
		for range 2 {
			check(t, "concurrent cleanup", <-outcomes)
		}
		equal(t, "locked expired row remains", scalar[int](t, conn, "SELECT count(*) FROM sessions WHERE expires_at <= $1", *now), 1)
		check(t, "release expired row", tx.Commit(t.Context()))
		check(t, "cleanup released row", repo.DeleteExpired(t.Context(), *now))
		equal(t, "no expired rows remain", scalar[int](t, conn, "SELECT count(*) FROM sessions WHERE expires_at <= $1", *now), 0)
		equal(t, "active session remains", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 1)
	})
}
