package handler

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/middleware"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
)

type loginProbe struct {
	calls    int
	err      error
	password string
}

func (p *loginProbe) Login(_ context.Context, _, password string) (model.Session, string, error) {
	p.calls++
	p.password = password
	return model.Session{User: model.User{Email: "user@example.test"}, ExpiresAt: time.Unix(2000000000, 0)},
		"synthetic-session-token", p.err
}

type logoutProbe struct{ err error }

func (p logoutProbe) Logout(context.Context, model.Session) error { return p.err }

func TestLoginRequest(t *testing.T) {
	const document = `{"email":"user@example.test","password":" password "}`
	unicodeDocument := `{"email":"` + strings.Repeat("界", 64) + "@" + strings.Repeat("界", 184) +
		`.test","password":"` + strings.Repeat("🔒", 256) + `"}`
	for _, tc := range []struct {
		name, body, media, code string
		status                  int
	}{
		{"valid", document, "application/json; charset=utf-8", "", 200},
		{"exact_limit", document + strings.Repeat(" ", LoginBodyLimit-len(document)), "application/json", "", 200},
		{"stream_over_limit", document + strings.Repeat(" ", LoginBodyLimit+1-len(document)), "application/json", "PAYLOAD_TOO_LARGE", 413},
		{"unicode_at_limit", unicodeDocument, "application/json", "", 200},
		{"second_json", document + "{}", "application/json", "BAD_REQUEST", 400},
		{"malformed", "{", "application/json", "BAD_REQUEST", 400},
		{"unsupported", document, "text/plain", "UNSUPPORTED_MEDIA_TYPE", 415},
		{"extra_field", `{"email":"a@b.test","password":"x","extra":0}`, "application/json", "VALIDATION_ERROR", 422},
		{"wrong_type", `{"email":"a@b.test","password":42}`, "application/json", "VALIDATION_ERROR", 422},
		{"null", `{"email":"a@b.test","password":null}`, "application/json", "VALIDATION_ERROR", 422},
		{"missing", `{"email":"a@b.test"}`, "application/json", "VALIDATION_ERROR", 422},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &loginProbe{}
			handler := Auth{LoginService: probe}
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", io.NopCloser(strings.NewReader(tc.body)))
			request.ContentLength = -1
			request.TransferEncoding = []string{"chunked"}
			request.Header.Set("Content-Type", tc.media)
			response := httptest.NewRecorder()
			handler.Login(response, request)
			if response.Code != tc.status || (probe.calls == 1) != (tc.status == 200) ||
				!strings.Contains(response.Body.String(), tc.code) {
				t.Fatalf("unexpected status or authentication call count: %d / %d", response.Code, probe.calls)
			}
			if tc.status == 413 && response.Body.String() != "{\"code\":\"PAYLOAD_TOO_LARGE\",\"message\":\"Превышен размер файла или тела.\"}\n" {
				t.Fatal("incorrect 413 response")
			}
			if tc.name == "valid" && probe.password != " password " {
				t.Fatal("password was modified")
			}
		})
	}
}

func TestAuthVerifiedContextAndCookie(t *testing.T) {
	const sensitive = "SYNTHETIC_DSN_AND_DB_ERROR"
	probe := &loginProbe{}
	handler := Auth{LoginService: probe, SessionService: logoutProbe{}, SecureCookie: true}
	login := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"user@example.test","password":"hash me"}`))
	login.Header.Set("Content-Type", "application/json")
	login.Header.Set("X-Forwarded-Proto", "http")
	response := httptest.NewRecorder()
	handler.Login(response, login)
	result := response.Result()
	t.Cleanup(func() { _ = result.Body.Close() })
	cookies := result.Cookies()
	if response.Code != 200 || len(cookies) != 1 || cookies[0].Name != "session_id" || !cookies[0].Secure ||
		!cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteLaxMode || cookies[0].Path != "/" ||
		cookies[0].Domain != "" || !cookies[0].Expires.Equal(time.Unix(2000000000, 0)) ||
		response.Header().Get("Cache-Control") != "no-store" || strings.Contains(response.Body.String(), "synthetic-session-token") {
		t.Fatal("incorrect login cookie or session body")
	}

	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	request.Header.Set("X-CSRF-Token", "synthetic-token")
	request.AddCookie(&http.Cookie{Name: "session_id", Value: "synthetic-session-token"})
	for _, serve := range []http.HandlerFunc{handler.Session, handler.Logout} {
		response = httptest.NewRecorder()
		serve(response, request)
		if response.Code != 401 || response.Header().Get("Set-Cookie") != "" {
			t.Fatal("accepted request without verified server context")
		}
	}

	lookup := middlewareLookup{}
	response = httptest.NewRecorder()
	middleware.RequireSession(lookup, http.HandlerFunc(handler.Logout)).ServeHTTP(response, request)
	header := response.Header().Get("Set-Cookie")
	if response.Code != 204 || response.Body.Len() != 0 ||
		!strings.Contains(header, "Max-Age=0") || !strings.Contains(header, "Expires=Thu, 01 Jan 1970") ||
		!strings.Contains(header, "Secure") || !strings.Contains(header, "HttpOnly") ||
		!strings.Contains(header, "SameSite=Lax") || !strings.Contains(header, "Path=/") {
		t.Fatal("incorrect logout response")
	}

	probe.err = errors.New(sensitive)
	handler.SessionService = logoutProbe{err: probe.err}
	login = httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"email":"user@example.test","password":"hash me"}`))
	login.Header.Set("Content-Type", "application/json")
	for _, tc := range []struct {
		serve http.HandlerFunc
		req   *http.Request
	}{{handler.Login, login}, {middleware.RequireSession(lookup, http.HandlerFunc(handler.Logout)).ServeHTTP, request}} {
		response = httptest.NewRecorder()
		tc.serve(response, tc.req)
		if response.Code != 500 || !strings.Contains(response.Body.String(), "INTERNAL_ERROR") ||
			strings.Contains(response.Body.String(), sensitive) || response.Header().Get("Set-Cookie") != "" {
			t.Fatal("unexpected failed operation response")
		}
	}
}

func TestProductionRouterDoesNotServeAuth(t *testing.T) {
	router := Router("test", func(context.Context) error { return nil })
	for _, route := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/auth/login"}, {http.MethodGet, "/api/v1/auth/session"},
		{http.MethodPost, "/api/v1/auth/logout"},
	} {
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(route.method, route.path, nil))
		if response.Code != 404 {
			t.Fatalf("production router returned %d for %s", response.Code, route.path)
		}
	}
}

func TestLoginRejectsInvalidJSONUnicode(t *testing.T) {
	for _, tc := range []struct{ name, raw string }{
		{"high", `\uD800`}, {"low", `\uDFFF`}, {"high_high", `\uD800\uDBFF`},
		{"low_low", `\uDC00\uDFFF`}, {"low_high", `\uDFFF\uD800`},
		{"high_at_end", `Ж\uDbFf`}, {"high_before_ascii", `\uD800x`},
		{"embedded", `界\uDfff🔒`}, {"invalid_escape", `\q`}, {"invalid_hex", `\uD80X`},
		{"invalid_utf8", "\xff"},
	} {
		for _, field := range []string{"email", "password"} {
			t.Run(tc.name+"/"+field, func(t *testing.T) {
				email, password := "user@example.test", "ok"
				if field == "email" {
					email = tc.raw + "@example.test"
				} else {
					password = tc.raw
				}
				body := `{"email":"` + email + `","password":"` + password + `"}`
				assertRejectedLoginUnicode(t, body, 400, "BAD_REQUEST")
			})
		}
	}
	t.Run("field_name", func(t *testing.T) {
		assertRejectedLoginUnicode(t, `{"email":"user@example.test","pass\uD800word":"ok"}`, 400, "BAD_REQUEST")
	})
	t.Run("oversize_before_surrogate_validation", func(t *testing.T) {
		body := `{"email":"user@example.test","password":"\uD800"}`
		body += strings.Repeat(" ", LoginBodyLimit+1-len(body))
		assertRejectedLoginUnicode(t, body, 413, "PAYLOAD_TOO_LARGE")
	})
}

func assertRejectedLoginUnicode(t *testing.T, body string, status int, code string) {
	t.Helper()
	probe := &loginProbe{}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", io.NopCloser(strings.NewReader(body)))
	request.ContentLength = -1
	request.TransferEncoding = []string{"chunked"}
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	Auth{LoginService: probe}.Login(response, request)
	if response.Code != status || probe.calls != 0 || response.Header().Get("Set-Cookie") != "" ||
		!strings.Contains(response.Body.String(), `"code":"`+code+`"`) {
		t.Fatalf("status=%d calls=%d body=%s", response.Code, probe.calls, response.Body.String())
	}
}

func TestLoginPreservesJSONUnicode(t *testing.T) {
	for _, tc := range []struct{ name, raw, expected string }{
		{"pair", `\uD83D\uDD12`, "🔒"},
		{"pairs", `\uD83D\uDD12\uD83D\uDE00`, "🔒😀"},
		{"supplementary_bounds", `\ud800\udc00\uDBFF\uDFFF`, "\U00010000\U0010FFFF"},
		{"literal_replacement", "�", "\uFFFD"},
		{"escaped_replacement", `\uFFFD`, "\uFFFD"},
		{"mixed_case_and_spaces", " PaРоль界🔒 ", " PaРоль界🔒 "},
		{"literal_high", `\\uD800`, `\uD800`},
		{"literal_low", `\\uDFFF`, `\uDFFF`},
		{"escaped_quote", `a\"\uD83D\uDD12`, `a"🔒`},
		{"backslash_then_pair_and_literal", `\\\uD83D\uDD12\\uD800`, `\🔒\uD800`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			probe := &loginProbe{}
			body := `{"email":"user@example.test","password":"` + tc.raw + `"}`
			request := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			Auth{LoginService: probe}.Login(response, request)
			if response.Code != 200 || probe.calls != 1 || probe.password != tc.expected {
				t.Fatalf("status=%d calls=%d password=%+q, want %+q", response.Code, probe.calls, probe.password, tc.expected)
			}
		})
	}
}

type middlewareLookup struct{}

func (middlewareLookup) Lookup(context.Context, string) (model.Session, error) {
	return model.Session{}, nil
}
