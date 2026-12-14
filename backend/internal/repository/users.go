package repository

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

type DB interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

type Users struct{ DB DB }

func (r Users) FindByEmail(ctx context.Context, email string) (model.Credentials, bool, error) {
	var user model.Credentials
	err := r.DB.QueryRow(ctx, "SELECT id::text, email, password_hash FROM users WHERE email = $1", email).
		Scan(&user.ID, &user.Email, &user.PasswordHash)
	return user, err == nil, missing(err)
}

func (r Users) FindByID(ctx context.Context, id string) (model.User, bool, error) {
	var user model.User
	err := r.DB.QueryRow(ctx, "SELECT id::text, email FROM users WHERE id = $1::text::uuid", id).
		Scan(&user.ID, &user.Email)
	return user, err == nil, missing(err)
}

func missing(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}
