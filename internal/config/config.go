// Package config reads mikao's settings from environment variables.
package config

import (
	"fmt"
	"log/slog"
)

// Config holds the settings of a running mikao.
type Config struct {
	// Listen is the address the web server listens on.
	Listen string
	// LogLevel is the least severe level that is logged.
	LogLevel slog.Level
	// DevMisskeyHosts lists Misskey servers for development, which may
	// use plain HTTP and private addresses: host:port, comma-separated.
	DevMisskeyHosts string
	Database        Database
}

// Load reads the configuration through getenv, normally os.Getenv.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{Listen: "127.0.0.1:8080"}
	if v := getenv("MIKAO_LISTEN"); v != "" {
		cfg.Listen = v
	}
	if v := getenv("MIKAO_LOG_LEVEL"); v != "" {
		if err := cfg.LogLevel.UnmarshalText([]byte(v)); err != nil {
			return Config{}, fmt.Errorf("MIKAO_LOG_LEVEL: %w", err)
		}
	}
	cfg.DevMisskeyHosts = getenv("MIKAO_DEV_MISSKEY_HOSTS")
	db, err := loadDatabase(getenv)
	if err != nil {
		return Config{}, err
	}
	cfg.Database = db
	return cfg, nil
}
