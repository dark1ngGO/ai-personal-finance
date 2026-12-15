//go:build postgres_integration

package postgres_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/handler"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/middleware"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/service"
)

func testAuthHTTP(t *testing.T, db database) {
	conn, auth, now := authFixture(t, db)
	var logs bytes.Buffer
	auth.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	auth.Sessions.Logger = auth.Logger
	api := handler.Auth{LoginService: auth, SessionService: auth.Sessions}
	login := func(t *testing.T, email, password string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(map[string]string{"email": email, "password": password})
		check(t, "encode login fixture", err)
		r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Forwarded-Proto", "https")
		w := httptest.NewRecorder()
		api.Login(w, r)
		return w
	}

	t.Run("credential_rejection_is_identical", func(t *testing.T) {
		const expected = "{\"code\":\"UNAUTHORIZED\",\"message\":\"Сессия отсутствует или истекла, либо неверные данные входа.\"}\n"
		for _, email := range []string{authEmail, "unknown@example.test", "broken@example.test"} {
			w := login(t, email, "SYNTHETIC_WRONG_PASSWORD")
			equal(t, "credential rejection status", w.Code, 401)
			equal(t, "credential rejection body", w.Body.String(), expected)
			equal(t, "credential rejection cookie", w.Header().Get("Set-Cookie"), "")
		}
		equal(t, "failed attempts did not insert sessions", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 0)
		if !strings.Contains(logs.String(), "invalid stored password hash") || strings.Contains(logs.String(), "SYNTHETIC_") {
			t.Fatal("unsafe or missing audit diagnostic")
		}
	})

	t.Run("oversized_stream_has_no_side_effects", func(t *testing.T) {
		body := `{"email":"` + authEmail + `","password":"` + authPassword + `"}`
		body += strings.Repeat(" ", handler.LoginBodyLimit+1-len(body))
		request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", io.NopCloser(strings.NewReader(body)))
		request.Header.Set("Content-Type", "application/json")
		request.TransferEncoding = []string{"chunked"}
		response := httptest.NewRecorder()
		api.Login(response, request)
		equal(t, "oversized status", response.Code, 413)
		equal(t, "oversized cookie", response.Header().Get("Set-Cookie"), "")
		equal(t, "oversized request did not insert sessions", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 0)
	})

	t.Run("login_session_expiry_and_logout", func(t *testing.T) {
		w := login(t, " AUTH@EXAMPLE.TEST ", authPassword)
		equal(t, "login", w.Code, 200)
		equal(t, "login caching", w.Header().Get("Cache-Control"), "no-store")
		result := w.Result()
		t.Cleanup(func() { check(t, "close login response", result.Body.Close()) })
		cookies := result.Cookies()
		equal(t, "login cookie count", len(cookies), 1)
		cookie := cookies[0]
		if cookie.Name != "session_id" || cookie.Secure || !cookie.HttpOnly || cookie.Path != "/" ||
			cookie.SameSite != http.SameSiteLaxMode || cookie.Domain != "" {
			t.Fatal("incorrect local HTTP cookie")
		}
		session, err := auth.Sessions.Lookup(t.Context(), cookie.Value)
		check(t, "verify test server session context", err)
		expected, err := json.Marshal(struct {
			Email     string    `json:"email"`
			CSRFToken string    `json:"csrf_token"`
			ExpiresAt time.Time `json:"expires_at"`
		}{authEmail, service.EncodeCSRF(session), session.ExpiresAt.UTC()})
		check(t, "encode expected session", err)
		if w.Body.String() != string(expected)+"\n" || strings.Contains(w.Body.String(), cookie.Value) ||
			strings.Contains(w.Body.String(), authPassword) || strings.Contains(logs.String(), cookie.Value) ||
			strings.Contains(logs.String(), service.EncodeCSRF(session)) {
			t.Fatal("unexpected fields or secret disclosure")
		}
		equal(t, "cookie matches stored expiry at HTTP precision", cookie.Expires.Equal(session.ExpiresAt.Truncate(time.Second)), true)

		sessionRequest := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
		sessionRequest.AddCookie(cookie)
		w = httptest.NewRecorder()
		api.Session(w, sessionRequest)
		equal(t, "raw cookie without verified context", w.Code, 401)
		w = httptest.NewRecorder()
		middleware.RequireSession(auth.Sessions, http.HandlerFunc(api.Session)).ServeHTTP(w, sessionRequest)
		equal(t, "session response status", w.Code, 200)
		equal(t, "session caching", w.Header().Get("Cache-Control"), "no-store")
		if w.Body.String() != string(expected)+"\n" {
			t.Fatal("session response changed expiry or credentials")
		}
		equal(t, "no refreshed cookie", w.Header().Get("Set-Cookie"), "")

		serveSession := func(request *http.Request) *httptest.ResponseRecorder {
			testResponse := httptest.NewRecorder()
			middleware.RequireSession(auth.Sessions, http.HandlerFunc(api.Session)).ServeHTTP(testResponse, request)
			return testResponse
		}
		createdAt := *now
		*now = session.ExpiresAt
		for _, value := range []string{"", "malformed", cookie.Value} {
			expired := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
			if value != "" {
				expired.AddCookie(&http.Cookie{Name: "session_id", Value: value})
			}
			rejected := serveSession(expired)
			equal(t, "missing, malformed or expired cookie status", rejected.Code, 401)
			equal(t, "rejected cookie is not replaced", rejected.Header().Get("Set-Cookie"), "")
		}
		*now = createdAt
		logout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
		logout.AddCookie(cookie)
		logout.Header.Set("Origin", "http://localhost:8080")
		logout.Header.Set("X-CSRF-Token", service.EncodeCSRF(session))
		logoutChain := middleware.RequireSession(auth.Sessions, middleware.RequireOrigin("http://localhost:8080", middleware.RequireCSRF(http.HandlerFunc(api.Logout))))
		for _, invalid := range []struct {
			name, header, value string
			status              int
		}{
			{"duplicate cookie", "Cookie", "session_id=" + cookie.Value, 401},
			{"malformed second cookie", "Cookie", "session_id", 401},
			{"duplicate origin", "Origin", "http://localhost:8080", 403},
			{"duplicate csrf", "X-CSRF-Token", service.EncodeCSRF(session), 403},
		} {
			request := logout.Clone(t.Context())
			request.Header.Add(invalid.header, invalid.value)
			w = httptest.NewRecorder()
			logoutChain.ServeHTTP(w, request)
			equal(t, invalid.name+" status", w.Code, invalid.status)
			equal(t, invalid.name+" no refresh or clear", w.Header().Get("Set-Cookie"), "")
			unchanged, err := auth.Sessions.Lookup(t.Context(), cookie.Value)
			check(t, invalid.name+" lookup unchanged session", err)
			equal(t, invalid.name+" session unchanged", unchanged, session)
		}
		logout.Header.Set("X-CSRF-Token", service.EncodeCSRF(session))
		w = httptest.NewRecorder()
		logoutChain.ServeHTTP(w, logout)
		equal(t, "logout status", w.Code, 204)
		equal(t, "logout body", w.Body.Len(), 0)
		if !strings.Contains(w.Header().Get("Set-Cookie"), "Max-Age=0") {
			t.Fatal("logout did not remove cookie")
		}
		equal(t, "revoked cookie status", serveSession(sessionRequest).Code, 401)
		w = httptest.NewRecorder()
		logoutChain.ServeHTTP(w, logout)
		equal(t, "repeated logout", w.Code, 401)
		equal(t, "no successful repeated logout cookie", w.Header().Get("Set-Cookie"), "")
		equal(t, "revoked row is absent", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 0)
	})

	t.Run("unicode_password_is_not_rewritten", func(t *testing.T) {
		phc, err := service.HashPassword(t.Context(), "SYNTHETIC_\uFFFD")
		check(t, "hash replacement-character password", err)
		exec(t, conn, "UPDATE users SET password_hash=$1 WHERE email=$2", phc, authEmail)
		rawLogin := func(body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			api.Login(w, r)
			return w
		}
		w := rawLogin(`{"email":"auth@example.test","password":"SYNTHETIC_�"}`)
		equal(t, "literal replacement login", w.Code, 200)
		const snapshot = `SELECT coalesce(jsonb_agg(to_jsonb(s) ORDER BY token_hash), '[]'::jsonb)::text FROM sessions s`
		before := scalar[string](t, conn, snapshot)
		equal(t, "replacement login inserted one session", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 1)
		for _, escape := range []string{`\uD800`, `\uDFFF`} {
			w = rawLogin(`{"email":"auth@example.test","password":"SYNTHETIC_` + escape + `"}`)
			equal(t, "unpaired surrogate", w.Code, 400)
			equal(t, "surrogate did not set cookie", w.Header().Get("Set-Cookie"), "")
			if !strings.Contains(w.Body.String(), `"code":"BAD_REQUEST"`) || scalar[string](t, conn, snapshot) != before {
				t.Fatal("Unicode rejection changed HTTP contract or stored sessions")
			}
		}
		phc, err = service.HashPassword(t.Context(), "SYNTHETIC_🔒")
		check(t, "hash supplementary-character password", err)
		exec(t, conn, "UPDATE users SET password_hash=$1 WHERE email=$2", phc, authEmail)
		w = rawLogin(`{"email":"auth@example.test","password":"SYNTHETIC_\uD83D\uDD12"}`)
		equal(t, "paired surrogate login", w.Code, 200)
		equal(t, "paired login inserted one more session", scalar[int](t, conn, "SELECT count(*) FROM sessions"), 2)
	})
}
