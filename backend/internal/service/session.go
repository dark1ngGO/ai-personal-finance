package service

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"log/slog"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

var ErrUnauthorized = errors.New("unauthorized")

var tokenEncoding = base64.RawURLEncoding.Strict()

type SessionRepository interface {
	Insert(context.Context, model.Session) error
	FindActive(context.Context, [32]byte, time.Time) (model.Session, bool, error)
	DeleteActive(context.Context, [32]byte, time.Time) (bool, error)
	DeleteExpired(context.Context, time.Time) error
}

type Sessions struct {
	Repository SessionRepository
	Now        func() time.Time
	Logger     *slog.Logger
}

func (s Sessions) now() time.Time {
	return s.Now().UTC().Truncate(time.Microsecond)
}

func decodeToken(encoded string) (token [32]byte, valid bool) {
	if len(encoded) != tokenEncoding.EncodedLen(len(token)) {
		return token, false
	}
	size, err := tokenEncoding.Decode(token[:], []byte(encoded))
	return token, err == nil && size == len(token)
}

func hashToken(encoded string) ([32]byte, error) {
	token, valid := decodeToken(encoded)
	if !valid {
		return [32]byte{}, ErrUnauthorized
	}
	return sha256.Sum256(token[:]), nil
}

func EncodeCSRF(session model.Session) string {
	return tokenEncoding.EncodeToString(session.CSRFToken[:])
}

func ValidCSRF(session model.Session, value string) bool {
	token, valid := decodeToken(value)
	return valid && subtle.ConstantTimeCompare(token[:], session.CSRFToken[:]) == 1
}

func (s Sessions) create(ctx context.Context, user model.User) (model.Session, string, error) {
	var token [32]byte
	rand.Read(token[:])
	session := model.Session{User: user, TokenHash: sha256.Sum256(token[:]), CreatedAt: s.now()}
	rand.Read(session.CSRFToken[:])
	session.ExpiresAt = session.CreatedAt.Add(24 * time.Hour)
	if err := s.Repository.Insert(ctx, session); err != nil {
		return model.Session{}, "", err
	}

	cleanupCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	if err := s.Repository.DeleteExpired(cleanupCtx, session.CreatedAt); err != nil {
		s.Logger.Warn("could not clean up expired sessions")
	}
	return session, tokenEncoding.EncodeToString(token[:]), nil
}

func (s Sessions) Lookup(ctx context.Context, encoded string) (model.Session, error) {
	hash, err := hashToken(encoded)
	if err != nil {
		return model.Session{}, err
	}
	session, found, err := s.Repository.FindActive(ctx, hash, s.now())
	if err == nil && !found {
		err = ErrUnauthorized
	}
	return session, err
}

func (s Sessions) Logout(ctx context.Context, session model.Session) error {
	deleted, err := s.Repository.DeleteActive(ctx, session.TokenHash, s.now())
	if err == nil && !deleted {
		return ErrUnauthorized
	}
	return err
}
