package config

import (
	"strings"
	"testing"
)

func TestLoad(t *testing.T) {
	env := map[string]string{
		"DATABASE_URL": "postgres://finance:local@db:5432/finance?sslmode=disable",
		"APP_VERSION":  " v1-test ",
	}

	cfg, err := Load(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}
	db := cfg.Database.ConnConfig
	if cfg.Version != "v1-test" || db.Host != "db" || db.Port != 5432 || db.User != "finance" || db.Database != "finance" || db.TLSConfig != nil {
		t.Fatal("unexpected configuration")
	}
	delete(env, "APP_VERSION")
	cfg, err = Load(func(key string) string { return env[key] })
	if err != nil || cfg.Version != "v1" {
		t.Fatal("expected the default version")
	}
}

func TestLoadInvalidDatabase(t *testing.T) {
	for _, dsn := range []string{"", "postgres://user:confidential@db:invalid/finance"} {
		_, err := Load(func(string) string { return dsn })
		if err == nil || (err.Error() != "DATABASE_URL is required" && err.Error() != "DATABASE_URL is invalid") {
			t.Fatal("expected a safe configuration error")
		}
	}
}

func TestBackendConfiguration(t *testing.T) {
	for _, tc := range []struct {
		setting string
		value   string
		valid   bool
	}{
		{"AUTH_PUBLIC_ORIGIN", "", false},
		{"AUTH_PUBLIC_ORIGIN", "http://localhost:8080", true},
		{"AUTH_PUBLIC_ORIGIN", "https://[::1]:65535", true},
		{"AUTH_PUBLIC_ORIGIN", "https://[0:0::1]", false},
		{"AUTH_PUBLIC_ORIGIN", "https://EXAMPLE.test", false},
		{"AUTH_PUBLIC_ORIGIN", "https://example.test:443", false},
		{"AUTH_PUBLIC_ORIGIN", "https://example.test:080", false},
		{"AUTH_PUBLIC_ORIGIN", "https://example.test/", false},
		{"AUTH_PUBLIC_ORIGIN", "https://127.1", false},
		{"AUTH_PROXY_SOCKET", "/" + strings.Repeat("a", 102), true},
		{"AUTH_PROXY_SOCKET", "/" + strings.Repeat("a", 103), false},
		{"AUTH_PROXY_SOCKET", "/tmp/../socket", false},
	} {
		t.Run(tc.setting+"="+tc.value, func(t *testing.T) {
			values := map[string]string{"DATABASE_URL": "postgres://localhost/finance", tc.setting: tc.value}
			_, err := LoadBackend(func(k string) (string, bool) { v, ok := values[k]; return v, ok })
			if (err == nil) != tc.valid {
				t.Fatalf("valid=%v, got %v", tc.valid, err)
			}
		})
	}
}

func TestCanonicalIDNAOrigin(t *testing.T) {
	for host, want := range map[string]bool{
		"example.com": true, "xn--bcher-kva.example": true,
		"xn--a.test": false, "bücher.example": false,
		"XN--BCHER-KVA.example": false, "xn--abc-.example": false,
		"xn--bcher-kva-.example": false, "xn--.example": false,
	} {
		t.Run(host, func(t *testing.T) {
			if got := validOrigin("https://" + host); got != want {
				t.Fatalf("validOrigin = %t, want %t", got, want)
			}
		})
	}
}
