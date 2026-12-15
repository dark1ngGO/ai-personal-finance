package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHealth(t *testing.T) {
	for _, tc := range []struct {
		name   string
		err    error
		status int
		json   string
	}{
		{"ready", nil, http.StatusOK, `{"status":"ready","version":"v1"}`},
		{"database unavailable", errors.New("private connection details"), http.StatusServiceUnavailable, `{"code":"NOT_READY","message":"Backend ещё не готов."}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pings := 0
			router := Router("v1", func(ctx context.Context) error {
				pings++
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing database timeout")
				}
				return tc.err
			})
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, HealthPath, nil))
			if pings != 1 || response.Code != tc.status || response.Body.String() != tc.json+"\n" ||
				response.Header().Get("Content-Type") != "application/json" || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("unexpected health response: %d %s", response.Code, response.Body)
			}
		})
	}
}

func TestHealthRouterHasNoAuthRoutes(t *testing.T) {
	router := Router("test", func(context.Context) error { return nil })
	for _, route := range []struct{ method, path string }{
		{"POST", "/api/v1/auth/login"}, {"GET", "/api/v1/auth/session"}, {"POST", "/api/v1/auth/logout"}, {"GET", "/swagger/"},
	} {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest(route.method, route.path, nil))
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s: got %d", route.method, route.path, w.Code)
		}
	}
}
