package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

type authUsers struct {
	user  model.Credentials
	found bool
	err   error
}

func (r authUsers) FindByEmail(_ context.Context, email string) (model.Credentials, bool, error) {
	if email != "user@example.test" {
		return model.Credentials{}, false, errors.New("email not normalized")
	}
	return r.user, r.found, r.err
}

func TestAuthRejectedCredentials(t *testing.T) {
	const password = "SENSITIVE_PASSWORD"
	phc, err := HashPassword(t.Context(), password)
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logs, nil))
	store := &testSessionStore{}
	for _, tc := range []struct {
		name, hash string
		found      bool
	}{
		{"wrong_password", phc, true},
		{"unknown_email", "", false},
		{"damaged_hash", "SENSITIVE_PHC", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := Auth{authUsers{user: model.Credentials{PasswordHash: tc.hash}, found: tc.found},
				Sessions{store, time.Now, logger}, logger}
			calls := 0
			derive := func(ctx context.Context, candidate string, salt []byte) ([]byte, error) {
				calls++
				if len(salt) != 16 {
					t.Fatal("wrong salt length")
				}
				return derivePassword(ctx, candidate, salt)
			}
			_, token, err := auth.login(t.Context(), " USER@EXAMPLE.TEST ", password+"x", derive)
			if calls != 1 {
				t.Fatal("incorrect number of approved-profile KDF calls")
			}
			if !errors.Is(err, ErrUnauthorized) || token != "" || store.Inserts != 0 {
				t.Fatal("rejected credentials produced a session")
			}
		})
	}
	if !strings.Contains(logs.String(), "invalid stored password hash") ||
		strings.Contains(logs.String(), "SENSITIVE") || strings.Contains(logs.String(), phc) {
		t.Fatal("unsafe or missing password diagnostic")
	}
}

func TestAuthCannotAcceptDummyHash(t *testing.T) {
	store := &testSessionStore{}
	logger := slog.New(slog.DiscardHandler)
	auth := Auth{Users: authUsers{}, Sessions: Sessions{store, time.Now, logger}, Logger: logger}
	matchDummy := func(context.Context, string, []byte) ([]byte, error) {
		return make([]byte, 32), nil
	}
	_, token, err := auth.login(t.Context(), "user@example.test", "candidate", matchDummy)
	if !errors.Is(err, ErrUnauthorized) || token != "" || store.Inserts != 0 {
		t.Fatal("successful dummy comparison authenticated an unknown user")
	}
}
