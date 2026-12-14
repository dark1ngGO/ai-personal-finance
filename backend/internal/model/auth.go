package model

import "time"

type User struct {
	ID    string
	Email string
}

type Credentials struct {
	User
	PasswordHash string
}

type Session struct {
	User      User
	TokenHash [32]byte
	CSRFToken [32]byte
	CreatedAt time.Time
	ExpiresAt time.Time
}
