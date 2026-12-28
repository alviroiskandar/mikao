package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/dbtest"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// serve runs "mikao serve" until it logs that it listens, stops it, and
// returns its error and everything it logged.
func serve(t *testing.T) (logged string, err error) {
	t.Helper()
	t.Setenv("MIKAO_LISTEN", "127.0.0.1:0")
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()

	r, w := io.Pipe()
	cmd := rootCommand()
	cmd.SetErr(w)
	cmd.SetArgs([]string{"serve"})
	done := make(chan error, 1)
	go func() {
		err := cmd.ExecuteContext(ctx)
		_ = w.Close()
		done <- err
	}()
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		logged += lines.Text() + "\n"
		if strings.Contains(lines.Text(), `"msg":"listening"`) {
			cancel()
		}
	}
	return logged, <-done
}

func TestServe(t *testing.T) {
	useDatabase(t, dbtest.Migrated(t))
	logged, err := serve(t)
	if err != nil || !strings.Contains(logged, "listening") {
		t.Errorf("got error %v and the log:\n%s", err, logged)
	}
}

// Redis holds nothing that mikao could not do without.
func TestServeWhileRedisIsDown(t *testing.T) {
	useDatabase(t, dbtest.Migrated(t))
	t.Setenv("MIKAO_REDIS_URL", "redis://127.0.0.1:1")
	if logged, err := serve(t); err != nil || !strings.Contains(logged, "listening") {
		t.Errorf("got error %v and the log:\n%s", err, logged)
	}
}

func TestCleanUpRunsAtOnceAndStops(t *testing.T) {
	pool := dbtest.New(t)
	_, err := pool.Exec(t.Context(), `
		WITH u AS (
			INSERT INTO users (id, name, role, password_hash)
			VALUES (gen_random_uuid(), 'alice', 'user', '') RETURNING id
		)
		INSERT INTO sessions (id, user_id, token_hash, generation, address, user_agent, expires_at)
		SELECT gen_random_uuid(), id, '', 1, '::1', '', now() FROM u`)
	if err != nil {
		t.Fatal(err)
	}
	stop := cleanUp(t.Context(), service.New(pool, password.Default()), slog.New(slog.DiscardHandler))
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var left int
		if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM sessions").Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the ended session is still there")
		}
	}
	stop()
}

func TestServeRefusesAnOutdatedSchema(t *testing.T) {
	useDatabase(t, dbtest.Empty(t, ""))
	logged, err := serve(t)
	if !errors.Is(err, db.ErrSchemaBehind) {
		t.Errorf("got %v, want ErrSchemaBehind", err)
	}
	if strings.Contains(logged, "listening") {
		t.Error("it listened before it checked the schema")
	}
}

// The users would notice much later that nothing can be decrypted.
func TestServeChecksTheKeyFile(t *testing.T) {
	c := newAccountCLI(t)
	c.connect("alice", c.server, "ali")
	keyFile := os.Getenv("MIKAO_KEY_FILE")
	if logged, err := serve(t); err != nil {
		t.Fatalf("with the right file: %v\n%s", err, logged)
	}
	for what, test := range map[string]struct {
		prepare func() error
		want    string
	}{
		"readable by others": {func() error { return os.Chmod(keyFile, 0o644) }, "chmod"},
		"missing":            {func() error { return os.Remove(keyFile) }, "key file is missing"},
		"of other keys": {func() error {
			err := os.Remove(keyFile)
			if errors.Is(err, fs.ErrNotExist) {
				err = nil
			}
			_, createErr := secret.CreateFile(keyFile)
			return errors.Join(err, createErr)
		}, "mikao key abandon"},
		"not set": {func() error { t.Setenv("MIKAO_KEY_FILE", ""); return nil }, "MIKAO_KEY_FILE is not set"},
	} {
		t.Setenv("MIKAO_KEY_FILE", keyFile)
		if err := test.prepare(); err != nil {
			t.Fatal(err)
		}
		logged, err := serve(t)
		if err == nil || !strings.Contains(err.Error(), test.want) || strings.Contains(logged, "listening") {
			t.Errorf("%s: got %v", what, err)
		}
	}
}

func TestServeHidesAWrongPassword(t *testing.T) {
	const wrong = "hunter2"
	useDatabase(t, dbtest.Empty(t, ""))
	t.Setenv("MIKAO_DATABASE_PASSWORD", wrong)
	logged, err := serve(t)
	if err == nil {
		t.Fatal("got no error")
	}
	if strings.Contains(err.Error()+logged, wrong) {
		t.Errorf("the password shows in %q or the log:\n%s", err, logged)
	}
}

func TestMisskeyGuardWarnsOfExemptHosts(t *testing.T) {
	for hosts, want := range map[string]bool{"": false, "misskey-a:3000": true} {
		var out bytes.Buffer
		log := slog.New(slog.NewJSONHandler(&out, nil))
		if _, err := misskeyGuard(config.Config{DevMisskeyHosts: hosts}, log); err != nil {
			t.Fatal(err)
		}
		got := strings.Contains(out.String(), `"level":"WARN"`) && strings.Contains(out.String(), "misskey-a:3000")
		if got != want {
			t.Errorf("%q: logged %q", hosts, out.String())
		}
	}
}

func TestServeRefusesMalformedExemptHosts(t *testing.T) {
	t.Setenv("MIKAO_DATABASE_URL", "postgres://127.0.0.1:1/mikao")
	t.Setenv("MIKAO_LISTEN", "127.0.0.1:0")
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", "misskey-a")
	cmd := rootCommand()
	cmd.SetArgs([]string{"serve"})
	if err := cmd.ExecuteContext(t.Context()); err == nil || !strings.Contains(err.Error(), "MIKAO_DEV_MISSKEY_HOSTS") {
		t.Errorf("got error %v, want one naming MIKAO_DEV_MISSKEY_HOSTS", err)
	}
}
