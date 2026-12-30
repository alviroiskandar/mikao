package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMisskeyProxy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "proxy")
	if err := os.WriteFile(path, []byte("socks5://me:hunter2@proxy.example:1080\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	const database = "postgres://mikao@db/mikao"
	cfg, err := Load(env(map[string]string{
		"MIKAO_DATABASE_URL": database, "MIKAO_MISSKEY_PROXY_FILE": path, "MIKAO_MISSKEY_PROXY_HOSTS": "a.example,b.example",
	}))
	want := MisskeyProxy{"socks5", "proxy.example:1080", "me", NewSecret("hunter2"), "a.example,b.example"}
	if err != nil || cfg.MisskeyProxy != want {
		t.Errorf("got %+v, %v", cfg.MisskeyProxy, err)
	}
	if strings.Contains(fmt.Sprintf("%+v", cfg), "hunter2") {
		t.Error("the configuration shows the password")
	}
	for _, scheme := range []string{"http", "https"} {
		cfg, err := Load(env(map[string]string{
			"MIKAO_DATABASE_URL": database, "MIKAO_MISSKEY_PROXY": scheme + "://me:a%40b@[::1]:3128/", "MIKAO_MISSKEY_PROXY_HOSTS": "a.example",
		}))
		want := MisskeyProxy{scheme, "[::1]:3128", "me", NewSecret("a@b"), "a.example"}
		if err != nil || cfg.MisskeyProxy != want {
			t.Errorf("%s: got %+v, %v", scheme, cfg.MisskeyProxy, err)
		}
	}
	for name, vars := range map[string]map[string]string{
		"no hosts":   {"MIKAO_MISSKEY_PROXY": "socks5://proxy.example:1080"},
		"no proxy":   {"MIKAO_MISSKEY_PROXY_HOSTS": "a.example"},
		"no port":    {"MIKAO_MISSKEY_PROXY": "socks5://me:hunter2@proxy.example", "MIKAO_MISSKEY_PROXY_HOSTS": "a.example"},
		"other kind": {"MIKAO_MISSKEY_PROXY": "ftp://me:hunter2@proxy.example:1080", "MIKAO_MISSKEY_PROXY_HOSTS": "a.example"},
		"malformed":  {"MIKAO_MISSKEY_PROXY": "socks5://me:hunter2@proxy.example:x", "MIKAO_MISSKEY_PROXY_HOSTS": "a.example"},
	} {
		vars["MIKAO_DATABASE_URL"] = database
		_, err := Load(env(vars))
		if err == nil || !strings.Contains(err.Error(), "MIKAO_MISSKEY_PROXY") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("%s: got %v", name, err)
		}
	}
}
