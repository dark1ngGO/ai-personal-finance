package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/httpresponse"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/service"
)

const SessionCookie = "session_id"

type sessionKey struct{}

type SessionLookup interface {
	Lookup(context.Context, string) (model.Session, error)
}

func Session(ctx context.Context) (model.Session, bool) {
	session, ok := ctx.Value(sessionKey{}).(model.Session)
	return session, ok
}

func UserID(ctx context.Context) (string, bool) {
	session, ok := Session(ctx)
	return session.User.ID, ok
}

func sessionToken(r *http.Request) (string, bool) {
	count := 0
	for _, line := range r.Header.Values("Cookie") {
		for _, pair := range strings.Split(line, ";") {
			name, _, _ := strings.Cut(strings.TrimSpace(pair), "=")
			if strings.TrimSpace(name) == SessionCookie {
				count++
			}
		}
	}
	if count != 1 {
		return "", false
	}
	cookies := r.CookiesNamed(SessionCookie)
	if len(cookies) != 1 || cookies[0].Quoted || cookies[0].Value == "" {
		return "", false
	}
	return cookies[0].Value, true
}

func RequireSession(lookup SessionLookup, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, ok := sessionToken(r)
		if !ok {
			httpresponse.RejectAuth(w, http.StatusUnauthorized)
			return
		}
		session, err := lookup.Lookup(r.Context(), token)
		if errors.Is(err, service.ErrUnauthorized) {
			httpresponse.RejectAuth(w, http.StatusUnauthorized)
			return
		}
		if err != nil {
			httpresponse.RejectAuth(w, http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, session)))
	})
}

func RequireOrigin(origin string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		values := r.Header.Values("Origin")
		if len(values) != 1 || values[0] != origin {
			httpresponse.RejectAuth(w, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func RequireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, ok := Session(r.Context())
		if !ok {
			httpresponse.RejectAuth(w, http.StatusUnauthorized)
			return
		}
		values := r.Header.Values("X-CSRF-Token")
		if len(values) != 1 || !service.ValidCSRF(session, values[0]) {
			httpresponse.RejectAuth(w, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}
