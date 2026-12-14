package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

const passwordProfile = "$argon2id$v=19$m=19456,t=2,p=1$"

var passwordEncoding = base64.RawStdEncoding.Strict()
var passwordSlots = make(chan struct{}, 2)

// Covers missing or damaged credentials with the same KDF profile.
const dummyHash = passwordProfile + "AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

func ValidPassword(password string) bool {
	length := utf8.RuneCountInString(password)
	return utf8.ValidString(password) && length >= 1 && length <= 256
}

func HashPassword(ctx context.Context, password string) (string, error) {
	if !ValidPassword(password) {
		return "", errors.New("invalid password length or encoding")
	}
	var salt [16]byte
	// Go 1.27 crypto/rand.Read fills the buffer or terminates the process.
	rand.Read(salt[:])
	key, err := derivePassword(ctx, password, salt[:])
	if err != nil {
		return "", err
	}
	return passwordProfile + passwordEncoding.EncodeToString(salt[:]) + "$" + passwordEncoding.EncodeToString(key), nil
}

func parsePasswordHash(hash string) (salt, expected []byte, valid bool) {
	encoded, ok := strings.CutPrefix(hash, passwordProfile)
	if !ok || len(encoded) != 66 || encoded[22] != '$' {
		return nil, nil, false
	}
	salt, saltErr := passwordEncoding.DecodeString(encoded[:22])
	expected, keyErr := passwordEncoding.DecodeString(encoded[23:])
	return salt, expected, saltErr == nil && keyErr == nil && len(salt) == 16 && len(expected) == 32
}

func withPasswordSlot(ctx context.Context, run func()) error {
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	select {
	case <-wait.Done():
		return wait.Err()
	case passwordSlots <- struct{}{}:
		defer func() { <-passwordSlots }()
		if err := wait.Err(); err != nil {
			return err
		}
		run()
		return ctx.Err()
	}
}

func derivePassword(ctx context.Context, password string, salt []byte) ([]byte, error) {
	var key []byte
	err := withPasswordSlot(ctx, func() {
		key = argon2.IDKey([]byte(password), salt, 2, 19456, 1, 32)
	})
	return key, err
}

func verifyPassword(ctx context.Context, password, hash string, derive func(context.Context, string, []byte) ([]byte, error)) (matched, valid bool, err error) {
	salt, expected, valid := parsePasswordHash(hash)
	if !valid {
		salt, expected, _ = parsePasswordHash(dummyHash)
	}
	key, err := derive(ctx, password, salt)
	return subtle.ConstantTimeCompare(key, expected) == 1 && valid && err == nil, valid, err
}
