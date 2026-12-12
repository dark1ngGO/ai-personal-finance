package config

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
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
