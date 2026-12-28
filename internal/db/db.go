// Package db reaches PostgreSQL. The queries are written in SQL, in
// queries/, and turned into Go by "make generate".
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/config"
)

// connectTimeout limits a connection attempt, unless the URL has a
// connect_timeout.
const connectTimeout = 10 * time.Second

// Open connects to the database. The caller closes the pool.
func Open(ctx context.Context, cfg config.Database) (*pgxpool.Pool, error) {
	// The errors quote the URL, which config keeps free of passwords.
	poolConfig, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("database settings: %w", err)
	}
	// Always set, so that the driver takes none from PGPASSWORD or
	// ~/.pgpass.
	poolConfig.ConnConfig.Password = cfg.Password.Reveal()
	if poolConfig.ConnConfig.ConnectTimeout == 0 {
		poolConfig.ConnConfig.ConnectTimeout = connectTimeout
	}
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
	if err != nil {
		return nil, fmt.Errorf("open the database: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("open the database: %w", err)
	}
	return pool, nil
}
