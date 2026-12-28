package db_test

import (
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/dbtest"
	"mikao/migrations"
)

func open(t *testing.T, cfg config.Database) *pgxpool.Pool {
	t.Helper()
	pool, err := db.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func exec(t *testing.T, pool *pgxpool.Pool, sql string) {
	t.Helper()
	if _, err := pool.Exec(t.Context(), sql); err != nil {
		t.Fatal(err)
	}
}

func TestMigrate(t *testing.T) {
	t.Parallel()
	pool := open(t, dbtest.Empty(t, ""))

	if err := db.CheckSchema(t.Context(), pool); !errors.Is(err, db.ErrSchemaBehind) {
		t.Errorf("before: got %v, want ErrSchemaBehind", err)
	}
	var tables int
	err := pool.QueryRow(t.Context(), "SELECT count(*) FROM pg_tables WHERE schemaname = 'public'").Scan(&tables)
	if err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Error("CheckSchema has changed the database")
	}

	// Two at once: one applies them all, the other waits and finds
	// nothing left to do.
	type result struct {
		applied []string
		err     error
	}
	results := make(chan result)
	for range 2 {
		go func() {
			applied, err := db.Migrate(t.Context(), pool)
			results <- result{applied, err}
		}()
	}
	total := 0
	for range 2 {
		got := <-results
		if got.err != nil {
			t.Error(got.err)
		}
		total += len(got.applied)
	}
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	if total != len(names) {
		t.Errorf("%d migrations were applied, want %d", total, len(names))
	}
	if err := db.CheckSchema(t.Context(), pool); err != nil {
		t.Errorf("after: %v", err)
	}
}

func TestSchemaBehind(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	exec(t, pool, `DELETE FROM goose_db_version
		WHERE version_id = (SELECT max(version_id) FROM goose_db_version)`)
	if err := db.CheckSchema(t.Context(), pool); !errors.Is(err, db.ErrSchemaBehind) {
		t.Errorf("got %v, want ErrSchemaBehind", err)
	}
}

func TestSchemaAhead(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	exec(t, pool, "INSERT INTO goose_db_version (version_id, is_applied) VALUES (99999, true)")
	if err := db.CheckSchema(t.Context(), pool); !errors.Is(err, db.ErrSchemaAhead) {
		t.Errorf("CheckSchema: got %v, want ErrSchemaAhead", err)
	}
	if _, err := db.Migrate(t.Context(), pool); !errors.Is(err, db.ErrSchemaAhead) {
		t.Errorf("Migrate: got %v, want ErrSchemaAhead", err)
	}
}

func TestMigrateRefusesOtherEncodings(t *testing.T) {
	t.Parallel()
	pool := open(t, dbtest.Empty(t, "ENCODING 'SQL_ASCII' LOCALE 'C' TEMPLATE template0"))
	applied, err := db.Migrate(t.Context(), pool)
	if err == nil || !strings.Contains(err.Error(), "SQL_ASCII") {
		t.Errorf("got error %v, want one naming the encoding", err)
	}
	if len(applied) != 0 {
		t.Errorf("applied %v", applied)
	}
	if err := db.CheckSchema(t.Context(), pool); !errors.Is(err, db.ErrSchemaBehind) {
		t.Errorf("got %v, want ErrSchemaBehind", err)
	}
}
