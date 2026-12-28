package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

func env(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(map[string]string{"MIKAO_DATABASE_URL": "postgres://db/mikao"}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Listen:   "127.0.0.1:8080",
		LogLevel: slog.LevelInfo,
		Database: Database{URL: "postgres://db/mikao"},
	}
	if !reflect.DeepEqual(cfg, want) {
		t.Errorf("got %+v, want %+v", cfg, want)
	}
}

func TestLoad(t *testing.T) {
	cfg, err := Load(env(map[string]string{
		"MIKAO_LISTEN":            ":9000",
		"MIKAO_LOG_LEVEL":         "debug",
		"MIKAO_DATABASE_URL":      "postgres://mikao@db/mikao",
		"MIKAO_DATABASE_PASSWORD": "hunter2",
		"MIKAO_ORIGIN":            "https://mikao.example/",
		"MIKAO_RENDERER_URL":      "http://renderer:3000",
		"MIKAO_KEY_FILE":          "/keys/mikao.key",
	}))
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		Listen:      ":9000",
		LogLevel:    slog.LevelDebug,
		Database:    Database{URL: "postgres://mikao@db/mikao", Password: NewSecret("hunter2")},
		Origin:      "https://mikao.example",
		RendererURL: "http://renderer:3000",
		KeyFile:     "/keys/mikao.key",
	}
	if !reflect.DeepEqual(cfg, want) {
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
	cfg, err := Load(env(map[string]string{
		"MIKAO_DATABASE_URL":      "postgres://db/mikao",
		"MIKAO_DEV_MISSKEY_HOSTS": "a:1,b:2",
	}))
	if err != nil || cfg.DevMisskeyHosts != "a:1,b:2" {
		t.Errorf("got %q, %v", cfg.DevMisskeyHosts, err)
	}
}

func TestOriginIsOnlySchemeAndHost(t *testing.T) {
	for _, v := range []string{
		"mikao.example", "ftp://mikao.example", "https://", "https://:443",
		"https://mikao.example/path", "https://mikao.example?q", "https://mikao.example/#f",
		"https://user@mikao.example", "https://mikao.example:port",
	} {
		_, err := Load(env(map[string]string{"MIKAO_ORIGIN": v}))
		if err == nil || !strings.Contains(err.Error(), "MIKAO_ORIGIN") {
			t.Errorf("%s: got error %v, want one naming MIKAO_ORIGIN", v, err)
		}
	}
}

func TestOriginIsSecure(t *testing.T) {
	for v, ok := range map[string]bool{
		"https://mikao.example": true, "http://localhost:8080": true, "http://a.localhost": true,
		"http://127.0.0.1:8080": true, "http://[::1]:8080": true,
		"http://mikao.example": false, "http://192.168.0.2:8080": false, "http://notlocalhost": false,
	} {
		_, err := Load(env(map[string]string{"MIKAO_DATABASE_URL": "postgres://db/mikao", "MIKAO_ORIGIN": v}))
		if (err == nil) != ok {
			t.Errorf("%s: got %v", v, err)
		}
	}
}
