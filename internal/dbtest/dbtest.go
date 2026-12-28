// Package dbtest gives each test a database of its own on the PostgreSQL
// server that "make test" starts for the run.
package dbtest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/config"
	"mikao/internal/db"
)

// template is a migrated database that the tests' databases are copied
// from, which is faster than migrating each. All test processes of a run
// share it.
const template = "mikao_template"

// timeout is generous, for hosts that are busy with other work.
const timeout = time.Minute

// New returns a pool on a migrated database that is dropped when the
// test ends.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()
	pool, err := db.Open(t.Context(), Migrated(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// Migrated returns the settings of a migrated database that is dropped
// when the test ends.
func Migrated(t testing.TB) config.Database {
	t.Helper()
	if err := makeTemplate(); err != nil {
		t.Fatal(err)
	}
	return create(t, "TEMPLATE "+template)
}

// Empty returns the settings of a database without a schema that is
// dropped when the test ends. The options are those of the SQL command
// CREATE DATABASE.
func Empty(t testing.TB, options string) config.Database {
	t.Helper()
	return create(t, options)
}

func create(t testing.TB, options string) config.Database {
	t.Helper()
	admin, err := server()
	if err != nil {
		t.Fatal(err)
	}
	name := pgx.Identifier{"test_" + uuid.New().String()}
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name.Sanitize()+" "+options); err != nil {
		t.Fatalf("create the test's database: %v", err)
	}
	t.Cleanup(func() {
		// The test's own context is already canceled here.
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP DATABASE "+name.Sanitize()+" WITH (FORCE)"); err != nil {
			t.Errorf("drop the test's database: %v", err)
		}
	})
	return settings(name[0])
}

// server returns a pool on the server's maintenance database. It stays
// open until the test process ends.
var server = sync.OnceValues(func() (*pgxpool.Pool, error) {
	if os.Getenv("MIKAO_TEST_DATABASE_URL") == "" {
		return nil, errors.New(`MIKAO_TEST_DATABASE_URL is not set; run the tests with "make test"`)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return db.Open(ctx, settings(""))
})

// settings returns how to reach the named database of the test server,
// or its maintenance database if name is empty.
func settings(name string) config.Database {
	cfg := config.Database{
		URL:      os.Getenv("MIKAO_TEST_DATABASE_URL"),
		Password: config.NewSecret(os.Getenv("MIKAO_TEST_DATABASE_PASSWORD")),
	}
	if u, err := url.Parse(cfg.URL); err == nil && name != "" {
		u.Path = "/" + name
		cfg.URL = u.String()
	}
	return cfg
}

// makeTemplate makes the template unless another test process has.
var makeTemplate = sync.OnceValue(func() (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("make the template database: %w", err)
		}
	}()
	admin, err := server()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	// The lock belongs to the connection, which is closed rather than
	// returned to the pool.
	pooled, err := admin.Acquire(ctx)
	if err != nil {
		return err
	}
	conn := pooled.Hijack()
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock(1)"); err != nil {
		return err
	}
	var exists bool
	err = conn.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_database WHERE datname = $1)", template).Scan(&exists)
	if err != nil || exists {
		return err
	}

	// It gets its final name only once it is complete.
	const unfinished = template + "_unfinished"
	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+unfinished+" WITH (FORCE)"); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+unfinished); err != nil {
		return err
	}
	pool, err := db.Open(ctx, settings(unfinished))
	if err != nil {
		return err
	}
	_, err = db.Migrate(ctx, pool)
	pool.Close() // A database in use can be neither renamed nor copied.
	if err != nil {
		return err
	}
	_, err = conn.Exec(ctx, "ALTER DATABASE "+unfinished+" RENAME TO "+template)
	return err
})
