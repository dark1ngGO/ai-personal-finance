package service

import (
	"context"
	"log/slog"
	"net/mail"
	"strings"
	"unicode/utf8"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

type UserRepository interface {
	FindByEmail(context.Context, string) (model.Credentials, bool, error)
}

type Auth struct {
	Users    UserRepository
	Sessions Sessions
	Logger   *slog.Logger
}

func NormalizeEmail(email string) (string, bool) {
	if !utf8.ValidString(email) || utf8.RuneCountInString(email) > 254 {
		return "", false
	}
	email = strings.ToLower(strings.TrimSpace(email))
	address, err := mail.ParseAddress(email)
	return email, err == nil && address.Address == email && utf8.RuneCountInString(email) <= 254
}

func (a Auth) Login(ctx context.Context, email, password string) (model.Session, string, error) {
	return a.login(ctx, email, password, derivePassword)
}

func (a Auth) login(ctx context.Context, email, password string, derive func(context.Context, string, []byte) ([]byte, error)) (model.Session, string, error) {
	canonical, valid := NormalizeEmail(email)
	if !valid || !ValidPassword(password) {
		return model.Session{}, "", ErrUnauthorized
	}
	user, found, err := a.Users.FindByEmail(ctx, canonical)
	if err != nil {
		return model.Session{}, "", err
	}
	hash := dummyHash
	if found {
		hash = user.PasswordHash
	}
	matched, valid, err := verifyPassword(ctx, password, hash, derive)
	if err != nil {
		return model.Session{}, "", err
	}
	if found && !valid {
		a.Logger.Warn("invalid stored password hash")
	}
	if !found || !matched {
		return model.Session{}, "", ErrUnauthorized
	}
	return a.Sessions.create(ctx, user.User)
}
