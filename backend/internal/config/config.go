package config

import (
	"errors"
	"fmt"
	"net/netip"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"golang.org/x/net/idna"
)

const Port = "8080"

type Config struct {
	Version  string
	Database *pgxpool.Config
}

func Load(getenv func(string) string) (Config, error) {
	dsn := strings.TrimSpace(getenv("DATABASE_URL"))
	if dsn == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	db, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return Config{}, errors.New("DATABASE_URL is invalid")
	}

	version := strings.TrimSpace(getenv("APP_VERSION"))
	if version == "" {
		version = "v1"
	}
	return Config{Version: version, Database: db}, nil
}

const (
	DefaultSocket = "/run/finance-proxy/backend.sock"
	DefaultOrigin = "http://localhost:8080"
)

type Backend struct {
	Config
	Socket string
	Origin string
}

func (c Backend) SecureCookie() bool { return strings.HasPrefix(c.Origin, "https://") }

func LoadBackend(lookup func(string) (string, bool)) (Backend, error) {
	common, err := Load(func(key string) string { value, _ := lookup(key); return value })
	if err != nil {
		return Backend{}, err
	}
	socket, ok := lookup("AUTH_PROXY_SOCKET")
	if !ok {
		socket = DefaultSocket
	}
	if len(socket) > 103 || !filepath.IsAbs(socket) || filepath.Clean(socket) != socket ||
		socket == "/" || strings.ContainsRune(socket, 0) {
		return Backend{}, errors.New("AUTH_PROXY_SOCKET is invalid")
	}
	origin, ok := lookup("AUTH_PUBLIC_ORIGIN")
	if !ok {
		origin = DefaultOrigin
	}
	if !validOrigin(origin) {
		return Backend{}, errors.New("AUTH_PUBLIC_ORIGIN is invalid")
	}
	return Backend{common, socket, origin}, nil
}

func validOrigin(raw string) bool {
	scheme, authority, ok := strings.Cut(raw, "://")
	if !ok || (scheme != "http" && scheme != "https") || authority == "" {
		return false
	}
	host, port := authority, ""
	if strings.HasPrefix(authority, "[") {
		end := strings.IndexByte(authority, ']')
		if end < 0 {
			return false
		}
		host = authority[:end+1]
		if rest := authority[end+1:]; rest != "" {
			if !strings.HasPrefix(rest, ":") || len(rest) == 1 {
				return false
			}
			port = rest[1:]
		}
		addr, err := netip.ParseAddr(host[1:end])
		if err != nil || !addr.Is6() || addr.Zone() != "" || browserIPv6(addr) != host[1:end] {
			return false
		}
	} else {
		host, port, ok = strings.Cut(authority, ":")
		if (ok && port == "") || !validHost(host) {
			return false
		}
	}
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535 && strconv.Itoa(n) == port &&
		(scheme != "http" || n != 80) && (scheme != "https" || n != 443)
}

var originIDNA = idna.New(idna.ValidateForRegistration())

func validHost(host string) bool {
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Is4() && addr.String() == host
	}
	if len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	unicodeHost, err := originIDNA.ToUnicode(host)
	if err != nil {
		return false
	}
	asciiHost, err := originIDNA.ToASCII(unicodeHost)
	if err != nil || asciiHost != host {
		return false
	}

	last := labels[len(labels)-1]
	// Browsers interpret numeric final labels as possible IPv4 syntax.
	if strings.Trim(last, "0123456789") == "" || strings.HasPrefix(last, "0x") &&
		strings.Trim(last[2:], "0123456789abcdef") == "" {
		return false
	}
	return true
}

// Browsers serialize mapped IPv6 in hexadecimal, as they do every IPv6 host.
func browserIPv6(addr netip.Addr) string {
	if addr.Is4In6() {
		octets := addr.As4()
		return fmt.Sprintf("::ffff:%x:%x", uint16(octets[0])<<8|uint16(octets[1]), uint16(octets[2])<<8|uint16(octets[3]))
	}
	return addr.String()
}
