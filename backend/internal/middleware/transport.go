package middleware

import (
	"context"
	"net"
	"net/http"
	"net/netip"

	"github.com/dark1ngGO/ai-personal-finance/backend/internal/httpresponse"
)

type unixTransportKey struct{}

func UnixConnContext(ctx context.Context, conn net.Conn) context.Context {
	if _, ok := conn.(*net.UnixConn); !ok {
		return ctx
	}
	return context.WithValue(ctx, unixTransportKey{}, true)
}

func ClientIP(r *http.Request) (netip.Addr, bool) {
	values := r.Header.Values("X-Real-IP")
	if r.Context().Value(unixTransportKey{}) != true || len(values) != 1 {
		return netip.Addr{}, false
	}
	addr, err := netip.ParseAddr(values[0])
	if err != nil || addr.Zone() != "" {
		return netip.Addr{}, false
	}
	return addr.Unmap(), true
}

func RequireClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := ClientIP(r); !ok {
			httpresponse.RejectAuth(w, http.StatusInternalServerError)
			return
		}
		next.ServeHTTP(w, r)
	})
}
