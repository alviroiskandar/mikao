package config

import (
	"log/slog"
	"strings"
	"testing"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(nil))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Listen: "127.0.0.1:8080", LogLevel: slog.LevelInfo}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoad(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"MIKAO_LISTEN":    ":9000",
		"MIKAO_LOG_LEVEL": "debug",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{Listen: ":9000", LogLevel: slog.LevelDebug}
	if cfg != want {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoadNamesTheBadVariable(t *testing.T) {
	_, err := Load(env(map[string]string{"MIKAO_LOG_LEVEL": "loud"}))
	if err == nil || !strings.Contains(err.Error(), "MIKAO_LOG_LEVEL") {
		t.Errorf("got error %v, want one naming MIKAO_LOG_LEVEL", err)
	}
}

func TestLoadDevMisskeyHosts(t *testing.T) {
	cfg, err := Load(env(map[string]string{"MIKAO_DEV_MISSKEY_HOSTS": "a:1,b:2"}))
	if err != nil || cfg.DevMisskeyHosts != "a:1,b:2" {
		t.Errorf("got %q, %v", cfg.DevMisskeyHosts, err)
	}
}
