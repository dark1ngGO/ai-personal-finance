package middleware

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/model"
	"github.com/dark1ngGO/ai-personal-finance/backend/internal/service"
)

type lookupFunc func(context.Context, string) (model.Session, error)

func (f lookupFunc) Lookup(ctx context.Context, token string) (model.Session, error) {
	return f(ctx, token)
}

func TestMiddlewareComposition(t *testing.T) {
	const origin = "http://localhost:8080"
	session := model.Session{User: model.User{ID: "server-user"}}
	csrf := service.EncodeCSRF(session)
	for _, tc := range []struct {
		name, cookie, origin, csrf string
		lookupErr                  error
		status                     int
		afterSession, afterOrigin  bool
	}{
		{"missing", "", "", "", nil, 401, false, false},
		{"duplicate", "session_id=sample; session_id=sample", origin, csrf, nil, 401, false, false},
		{"valid plus malformed", "session_id=sample; session_id", origin, csrf, nil, 401, false, false},
		{"unauthorized", "session_id=sample", "", "", service.ErrUnauthorized, 401, false, false},
		{"storage error", "session_id=sample", "", "", errors.New("secret"), 500, false, false},
		{"origin before csrf", "session_id=sample", "null", "bad", nil, 403, true, false},
		{"csrf", "session_id=sample", origin, "bad", nil, 403, true, true},
		{"split cookies", "session_id=sample", origin, csrf, nil, 401, false, false},
		{"split malformed cookie", "session_id=sample", origin, csrf, nil, 401, false, false},
		{"repeated origin", "session_id=sample", origin, csrf, nil, 403, true, false},
		{"repeated csrf", "session_id=sample", origin, csrf, nil, 403, true, true},
		{"success", "session_id=sample", origin, csrf, nil, 204, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodPost, "/test?user_id=attacker", nil)
			r.Header.Set("Cookie", tc.cookie)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("X-CSRF-Token", tc.csrf)
			switch tc.name {
			case "split cookies":
				r.Header.Add("Cookie", "session_id=sample")
			case "split malformed cookie":
				r.Header.Add("Cookie", "session_id")
			case "repeated origin":
				r.Header.Add("Origin", origin)
			case "repeated csrf":
				r.Header.Add("X-CSRF-Token", csrf)
			}
			var afterSession, afterOrigin, called bool
			lookup := lookupFunc(func(_ context.Context, token string) (model.Session, error) {
				if token != "sample" {
					t.Fatalf("unexpected lookup token %q", token)
				}
				return session, tc.lookupErr
			})
			downstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				called = true
				if id, ok := UserID(r.Context()); !ok || id != "server-user" {
					t.Fatal("wrong owner")
				}
				w.WriteHeader(204)
			})
			csrfHandler := RequireCSRF(downstream)
			originHandler := RequireOrigin(origin, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				afterOrigin = true
				csrfHandler.ServeHTTP(w, r)
			}))
			chain := RequireSession(lookup, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				afterSession = true
				originHandler.ServeHTTP(w, r)
			}))
			w := httptest.NewRecorder()
			chain.ServeHTTP(w, r)
			if w.Code != tc.status || afterSession != tc.afterSession || afterOrigin != tc.afterOrigin ||
				called != (tc.status == http.StatusNoContent) || w.Header().Get("Set-Cookie") != "" ||
				w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d, session passed=%v, origin passed=%v, downstream=%v, body=%s", w.Code, afterSession, afterOrigin, called, w.Body)
			}
		})
	}
}

func TestClientIP(t *testing.T) {
	for _, tc := range []struct {
		values []string
		want   string
	}{
		{[]string{"127.0.0.1"}, "127.0.0.1"},
		{[]string{"::ffff:127.0.0.1"}, "127.0.0.1"},
		{[]string{"2001:db8::1"}, "2001:db8::1"},
		{nil, ""}, {[]string{"127.0.0.1", "127.0.0.1"}, ""}, {[]string{"::1%lo0"}, ""},
		{[]string{"127.0.0.1:80"}, ""}, {[]string{"[::1]"}, ""}, {[]string{"::1, ::2"}, ""},
	} {
		r := httptest.NewRequest(http.MethodGet, "/test", nil)
		r.Header["X-Real-Ip"] = tc.values
		if _, ok := ClientIP(r); ok {
			t.Fatal("trusted HTTP headers without transport")
		}
		r = r.WithContext(context.WithValue(r.Context(), unixTransportKey{}, true))
		got, ok := ClientIP(r)
		if ok != (tc.want != "") || ok && got.String() != tc.want {
			t.Errorf("%v: %v, %v", tc.values, got, ok)
		}
	}
}

func TestClientIPHTTPTransport(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "finance-ip-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	for _, network := range []string{"unix", "tcp4"} {
		t.Run(network, func(t *testing.T) {
			address := "127.0.0.1:0"
			if network == "unix" {
				address = filepath.Join(dir, "server.sock")
			}
			listener, err := net.Listen(network, address)
			if err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			server := &http.Server{
				ConnContext: UnixConnContext,
				Handler: RequireClientIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					calls.Add(1)
					if ip, ok := ClientIP(r); !ok || ip.String() != "192.0.2.1" {
						w.WriteHeader(http.StatusBadRequest)
						return
					}
					w.WriteHeader(http.StatusNoContent)
				})),
			}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			t.Cleanup(func() {
				_ = server.Close()
				if err := <-done; !errors.Is(err, http.ErrServerClosed) {
					t.Errorf("serve: %v", err)
				}
			})
			transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, listener.Addr().String())
			}}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: transport, Timeout: time.Second}
			var expectedCalls int32
			for i, values := range [][]string{{"::ffff:192.0.2.1"}, {"invalid"}, nil, {"192.0.2.1", "192.0.2.1"}} {
				request, err := http.NewRequest(http.MethodGet, "http://backend/test", nil)
				if err != nil {
					t.Fatal(err)
				}
				for _, value := range values {
					request.Header.Add("X-Real-IP", value)
				}
				response, err := client.Do(request)
				if err != nil {
					t.Fatal(err)
				}
				_ = response.Body.Close()
				want := http.StatusInternalServerError
				if network == "unix" && i == 0 {
					want = http.StatusNoContent
					expectedCalls++
				}
				if response.StatusCode != want || calls.Load() != expectedCalls {
					t.Fatalf("headers %v: got status %d, calls %d; want %d/%d",
						values, response.StatusCode, calls.Load(), want, expectedCalls)
				}
			}
		})
	}
}
