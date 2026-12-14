package repository

import (
	"context"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

type Sessions struct{ DB DB }

func (r Sessions) Insert(ctx context.Context, session model.Session) error {
	_, err := r.DB.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, csrf_token, created_at, expires_at)
		VALUES ($1, $2::text::uuid, $3, $4, $5)`, session.TokenHash[:], session.User.ID,
		session.CSRFToken[:], session.CreatedAt, session.ExpiresAt)
	return err
}

func (r Sessions) FindActive(ctx context.Context, hash [32]byte, now time.Time) (model.Session, bool, error) {
	session := model.Session{TokenHash: hash}
	var csrf []byte
	err := r.DB.QueryRow(ctx, `SELECT u.id::text, u.email, s.csrf_token, s.created_at, s.expires_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > $2`, hash[:], now).
		Scan(&session.User.ID, &session.User.Email, &csrf, &session.CreatedAt, &session.ExpiresAt)
	copy(session.CSRFToken[:], csrf)
	return session, err == nil, missing(err)
}

func (r Sessions) DeleteActive(ctx context.Context, hash [32]byte, now time.Time) (bool, error) {
	tag, err := r.DB.Exec(ctx, "DELETE FROM sessions WHERE token_hash = $1 AND expires_at > $2", hash[:], now)
	return tag.RowsAffected() == 1, err
}

func (r Sessions) DeleteExpired(ctx context.Context, now time.Time) error {
	_, err := r.DB.Exec(ctx, `WITH expired AS (
		SELECT token_hash FROM sessions WHERE expires_at <= $1
		ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED
	)
	DELETE FROM sessions s USING expired WHERE s.token_hash = expired.token_hash`, now)
	return err
}
