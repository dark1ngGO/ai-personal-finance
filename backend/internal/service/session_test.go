package service

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

type testSessionStore struct {
	Session     model.Session
	Inserts     int
	InsertError error
	Deadline    time.Duration
}

func (r *testSessionStore) Insert(_ context.Context, session model.Session) error {
	r.Inserts++
	r.Session = session
	return r.InsertError
}

func (*testSessionStore) FindActive(context.Context, [32]byte, time.Time) (model.Session, bool, error) {
	return model.Session{}, false, nil
}

func (*testSessionStore) DeleteActive(context.Context, [32]byte, time.Time) (bool, error) {
	return false, nil
}

func (r *testSessionStore) DeleteExpired(ctx context.Context, _ time.Time) error {
	deadline, _ := ctx.Deadline()
	r.Deadline = time.Until(deadline)
	return errors.New("SENSITIVE_CLEANUP")
}

func TestSessionTokensAndCleanup(t *testing.T) {
	var logs bytes.Buffer
	repository := &testSessionStore{}
	now := time.Date(2026, 12, 14, 12, 0, 0, 123456789, time.UTC)
	sessions := Sessions{repository, func() time.Time { return now }, slog.New(slog.NewTextHandler(&logs, nil))}
	first, token, err := sessions.create(t.Context(), model.User{ID: "test"})
	if err != nil || repository.Session != first || first.ExpiresAt.Sub(first.CreatedAt) != 24*time.Hour ||
		!first.CreatedAt.Equal(now.Truncate(time.Microsecond)) {
		t.Fatal("invalid session creation")
	}
	if repository.Deadline <= 0 || repository.Deadline > 500*time.Millisecond ||
		strings.Contains(logs.String(), "SENSITIVE_CLEANUP") || logs.Len() == 0 {
		t.Fatal("cleanup deadline or logging is incorrect")
	}
	hash, err := hashToken(token)
	if err != nil || hash != first.TokenHash || len(token) != 43 || token == EncodeCSRF(first) {
		t.Fatal("invalid generated tokens")
	}
	second, _, err := sessions.create(t.Context(), first.User)
	if err != nil || first.TokenHash == second.TokenHash || ValidCSRF(second, EncodeCSRF(first)) ||
		!ValidCSRF(first, EncodeCSRF(first)) || ValidCSRF(first, EncodeCSRF(first)+"=") {
		t.Fatal("CSRF token not bound to its session")
	}
	repository.InsertError = errors.New("SENSITIVE_INSERT")
	if session, token, err := sessions.create(t.Context(), first.User); err == nil || token != "" || session != (model.Session{}) {
		t.Fatal("failed INSERT returned session credentials")
	}
}

func TestSessionTokenCanonicalHash(t *testing.T) {
	zero := strings.Repeat("A", 43)
	digest, err := hashToken(zero)
	if err != nil || hex.EncodeToString(digest[:]) != "66687aadf862bd776c8fc18b8e9f8e20089714856ee233b3902a591d0d5f2925" {
		t.Fatal("incorrect SHA-256 digest")
	}
	for _, value := range []string{"", zero + "=", zero[:42] + "B", zero[:42] + "\n", zero[:42] + "+"} {
		if _, err := hashToken(value); !errors.Is(err, ErrUnauthorized) {
			t.Fatal("accepted noncanonical token")
		}
	}
}
