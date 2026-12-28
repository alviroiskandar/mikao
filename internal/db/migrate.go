package db

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"mikao/migrations"
)

var (
	// ErrSchemaBehind means that migrations have not been applied yet.
	ErrSchemaBehind = errors.New(`the database schema is out of date; run "mikao migrate"`)
	// ErrSchemaAhead means that a newer mikao has migrated the database.
	ErrSchemaAhead = errors.New("the database schema is newer than this mikao; run the newer version")
)

// CheckSchema returns ErrSchemaBehind or ErrSchemaAhead unless exactly
// the migrations of this mikao are applied. It changes nothing.
func CheckSchema(ctx context.Context, pool *pgxpool.Pool) error {
	missing, unknown, err := compareSchema(ctx, pool)
	switch {
	case err != nil:
		return err
	case len(unknown) > 0:
		return fmt.Errorf("%w (unknown migrations: %v)", ErrSchemaAhead, unknown)
	case len(missing) > 0:
		return fmt.Errorf("%w (missing migrations: %v)", ErrSchemaBehind, missing)
	}
	return nil
}

// Migrate applies the missing migrations, each in a transaction of its
// own, and returns the names of those it applied, also when a later one
// failed. Concurrent calls wait for each other.
func Migrate(ctx context.Context, pool *pgxpool.Pool) ([]string, error) {
	if err := CheckSchema(ctx, pool); !errors.Is(err, ErrSchemaBehind) {
		return nil, err
	}

	// goose checks for the lock at intervals; its default is 5 seconds.
	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300))
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS,
		goose.WithSessionLocker(locker), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}

	results, err := provider.Up(ctx)
	var partial *goose.PartialError
	if errors.As(err, &partial) {
		results = partial.Applied
	}
	var applied []string
	for _, result := range results {
		applied = append(applied, path.Base(result.Source.Path))
	}
	if err != nil {
		return applied, fmt.Errorf("migrate: %w", err)
	}
	// A newer mikao may have held the lock before.
	return applied, CheckSchema(ctx, pool)
}

// compareSchema returns the versions of the migrations that are not
// applied, and of those applied that this mikao doesn't know. It compares
// all of them, not only the latest: branches merged in another order can
// leave a gap.
func compareSchema(ctx context.Context, pool *pgxpool.Pool) (missing, unknown []int64, err error) {
	names, err := fs.Glob(migrations.FS, "*.sql")
	if err != nil {
		return nil, nil, fmt.Errorf("list the migrations: %w", err)
	}
	var known []int64
	for _, name := range names {
		version, err := goose.NumericComponent(name)
		if err != nil {
			return nil, nil, fmt.Errorf("migration %s: %w", name, err)
		}
		known = append(known, version)
	}

	applied, err := New(pool).AppliedMigrations(ctx)
	var pgErr *pgconn.PgError
	const undefinedTable = "42P01"
	if errors.As(err, &pgErr) && pgErr.Code == undefinedTable {
		return known, nil, nil // Never migrated.
	}
	if err != nil {
		return nil, nil, fmt.Errorf("read the applied migrations: %w", err)
	}

	without := func(from, others []int64) []int64 {
		return slices.DeleteFunc(slices.Clone(from), func(version int64) bool {
			return slices.Contains(others, version)
		})
	}
	return without(known, applied), without(applied, known), nil
}
