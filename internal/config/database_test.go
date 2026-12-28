package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testPassword = "correct horse"

func TestPasswordFromFile(t *testing.T) {
	for name, content := range map[string]string{
		"bare": testPassword, "newline": testPassword + "\n", "crlf": testPassword + "\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "password")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load(env(map[string]string{
				"MIKAO_DATABASE_URL":           "postgres://mikao@db/mikao",
				"MIKAO_DATABASE_PASSWORD_FILE": path,
			}))
			if err != nil {
				t.Fatal(err)
			}
			if got := cfg.Database.Password.Reveal(); got != testPassword {
				t.Errorf("got %q, want %q", got, testPassword)
			}
		})
	}
}

func TestBadDatabaseSettings(t *testing.T) {
	const goodURL = "postgres://mikao@db/mikao"
	empty := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(empty, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		url, password, file string
		want                string
	}{
		"no URL":                {want: "MIKAO_DATABASE_URL: not set"},
		"not a URL":             {url: "host=db password=hunter2", want: "MIKAO_DATABASE_URL: not a URL"},
		"broken URL":            {url: "postgres://mikao:hunter2%@db/mikao", want: "MIKAO_DATABASE_URL: not a URL"},
		"broken port":           {url: "postgres://mikao:hunter2/x@db/mikao", want: "MIKAO_DATABASE_URL: not a URL"},
		"other scheme":          {url: "mysql://mikao:hunter2@db/mikao", want: "MIKAO_DATABASE_URL: not a URL"},
		"broken parameters":     {url: goodURL + "?password=hunter2%", want: "MIKAO_DATABASE_URL: malformed"},
		"password in URL":       {url: "postgres://mikao:hunter2@db/mikao", want: "must not contain a password"},
		"password in parameter": {url: goodURL + "?password=hunter2", want: "must not contain a password"},
		"key password":          {url: goodURL + "?sslpassword=hunter2", want: "must not contain a password"},
		"password twice":        {url: goodURL, password: "hunter2", file: empty, want: "are both set"},
		"missing file":          {url: goodURL, file: empty + "-not", want: "MIKAO_DATABASE_PASSWORD_FILE"},
		"empty file":            {url: goodURL, file: empty, want: "is empty"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Load(env(map[string]string{
				"MIKAO_DATABASE_URL":           test.url,
				"MIKAO_DATABASE_PASSWORD":      test.password,
				"MIKAO_DATABASE_PASSWORD_FILE": test.file,
			}))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("got error %v, want %q", err, test.want)
			}
			if strings.Contains(err.Error(), "hunter2") {
				t.Errorf("the error shows the password: %v", err)
			}
		})
	}
}

func TestSecretHidesItself(t *testing.T) {
	cfg := Config{Database: Database{Password: NewSecret(testPassword)}}
	var out bytes.Buffer
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%q", "%x", "%d"} {
		_, _ = fmt.Fprintf(&out, verb+"\n", cfg)
		_, _ = fmt.Fprintf(&out, verb+"\n", &cfg)
		_, _ = fmt.Fprintf(&out, verb+"\n", cfg.Database.Password)
	}
	for _, h := range []slog.Handler{slog.NewJSONHandler(&out, nil), slog.NewTextHandler(&out, nil)} {
		slog.New(h).Info("test", "config", cfg, "password", cfg.Database.Password)
	}
	if err := json.NewEncoder(&out).Encode(cfg); err != nil {
		t.Fatal(err)
	}
	for _, shown := range []string{testPassword, fmt.Sprintf("%x", testPassword)} {
		if strings.Contains(out.String(), shown) {
			t.Errorf("the password shows in:\n%s", out.String())
		}
	}
	if !strings.Contains(out.String(), hidden) {
		t.Errorf("nothing was printed:\n%s", out.String())
	}
}
