package main

import (
	"bytes"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/dbtest"
	"mikao/internal/password"
	"mikao/internal/service"
)

const goodPassword = "correct horse battery staple"

// cli runs commands on a database of its own.
type cli struct {
	t *testing.T
	// service is for preparing and checking, with cheap hashes.
	service *service.Service
	pool    *pgxpool.Pool
}

func newCLI(t *testing.T) *cli {
	t.Helper()
	cfg := dbtest.Migrated(t)
	useDatabase(t, cfg)
	pool, err := db.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cheap := password.New(password.Params{Memory: 64, Time: 1, Threads: 1}, 1)
	return &cli{t, service.New(pool, cheap), pool}
}

// add creates a user without the command line.
func (c *cli) add(name string, role authz.Role) service.User {
	c.t.Helper()
	user, err := c.service.CreateUser(c.t.Context(), service.AsCommandLine("test"), name, role, config.NewSecret(goodPassword))
	if err != nil {
		c.t.Fatal(err)
	}
	return user
}

// login reports whether the user can log in with the password.
func (c *cli) login(name, password string) bool {
	_, err := c.service.VerifyLogin(c.t.Context(), name, config.NewSecret(password))
	return err == nil
}

// run runs a command and returns what it printed. It fails the test
// unless the command ends with the exit code.
func (c *cli) run(code int, stdin string, args ...string) (out, errOut string) {
	c.t.Helper()
	return runCommand(c.t, code, stdin, args...)
}

func runCommand(t *testing.T, code int, stdin string, args ...string) (out, errOut string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	var o, e bytes.Buffer
	if got := run(ctx, args, strings.NewReader(stdin), &o, &e); got != code {
		t.Fatalf("%q: exit code %d, want %d\n%s%s", args, got, code, o.String(), e.String())
	}
	if (code == exitOK) == strings.HasPrefix(e.String(), "mikao: ") {
		t.Errorf("%q: exit code %d with the messages %q", args, code, e.String())
	}
	// What several accounts did is a result, also if some of them did not.
	partly := code == exitPartly || code == exitUnknown && (args[0] == "crosspost" || slices.Contains(args, "--everywhere"))
	if code != exitOK && !partly && o.Len() > 0 {
		t.Errorf("%q: failed but printed %q", args, o.String())
	}
	return o.String(), e.String()
}

// decode reads the output of a command with --json. It refuses fields
// that T lacks.
func decode[T any](t *testing.T, out string) (value T) {
	t.Helper()
	decoder := json.NewDecoder(strings.NewReader(out))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		t.Fatalf("%v in %s", err, out)
	}
	return value
}
