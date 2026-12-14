package service

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPasswordProfile(t *testing.T) {
	password := "  Пароль 🔒  "
	first, err := HashPassword(t.Context(), password)
	if err != nil {
		t.Fatal(err)
	}
	second, err := HashPassword(t.Context(), password)
	if err != nil {
		t.Fatal(err)
	}
	salt1, _, valid1 := parsePasswordHash(first)
	salt2, _, valid2 := parsePasswordHash(second)
	if !valid1 || !valid2 || string(salt1) == string(salt2) ||
		!strings.HasPrefix(first, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatal("invalid PHC profile or repeated salt")
	}
	for _, tc := range []struct {
		name, password, hash string
		matched, valid       bool
	}{
		{"correct", password, first, true, true},
		{"wrong", "wrong", first, false, true},
		{"not_trimmed", strings.TrimSpace(password), first, false, true},
		{"case_sensitive", strings.ToLower(password), first, false, true},
		{"damaged", password, first[:len(first)-1], false, false},
		{"unsupported_memory", password, strings.Replace(first, "19456", "99999999", 1), false, false},
		{"unsupported_version", password, strings.Replace(first, "v=19", "v=16", 1), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			matched, valid, err := verifyPassword(t.Context(), tc.password, tc.hash, derivePassword)
			if err != nil || matched != tc.matched || valid != tc.valid {
				t.Fatal("unexpected password verification result")
			}
		})
	}
}

func TestPasswordLength(t *testing.T) {
	for _, tc := range []struct {
		name, password string
		valid          bool
	}{
		{"empty", "", false}, {"one", "界", true}, {"maximum", strings.Repeat("🔒", 256), true},
		{"too_many", strings.Repeat("界", 257), false}, {"invalid_utf8", "\xff", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := HashPassword(t.Context(), tc.password)
			if ValidPassword(tc.password) != tc.valid || (err == nil) != tc.valid {
				t.Fatal("unexpected password validation result")
			}
		})
	}
}

func TestPasswordProcessSlots(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	done := make(chan error, 2)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	for range 2 {
		go func() {
			done <- withPasswordSlot(ctx, func() {
				started <- struct{}{}
				<-release
			})
		}()
	}
	<-started
	<-started
	cancel()
	if len(passwordSlots) != 2 {
		t.Error("active computations released slots on cancellation")
	}
	err := withPasswordSlot(ctx, func() { t.Error("cancelled computation started") })
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled waiter: %v", err)
	}
	close(release)
	for range 2 {
		if !errors.Is(<-done, context.Canceled) {
			t.Error("active operation did not report request cancellation")
		}
	}
	err = withPasswordSlot(ctx, func() { t.Error("cancelled computation acquired a free slot") })
	if !errors.Is(err, context.Canceled) || len(passwordSlots) != 0 {
		t.Error("slot leaked or cancellation ignored")
	}
}

func BenchmarkArgon2id(b *testing.B) {
	b.Run("one", func(b *testing.B) {
		for b.Loop() {
			if _, err := derivePassword(b.Context(), "benchmark", make([]byte, 16)); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("two", func(b *testing.B) {
		for b.Loop() {
			results := make(chan error, 2)
			for range 2 {
				go func() {
					_, err := derivePassword(b.Context(), "benchmark", make([]byte, 16))
					results <- err
				}()
			}
			for range 2 {
				if err := <-results; err != nil {
					b.Fatal(err)
				}
			}
		}
	})
}
