package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"mikao/internal/db"
	"mikao/internal/dbtest"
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

func TestServeHidesAWrongPassword(t *testing.T) {
	const password = "hunter2"
	useDatabase(t, dbtest.Empty(t, ""))
	t.Setenv("MIKAO_DATABASE_PASSWORD", password)
	logged, err := serve(t)
	if err == nil {
		t.Fatal("got no error")
	}
	if strings.Contains(err.Error()+logged, password) {
		t.Errorf("the password shows in %q or the log:\n%s", err, logged)
	}
}
