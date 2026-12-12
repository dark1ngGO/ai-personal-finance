package config

import (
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
