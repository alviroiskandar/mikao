package service_test

import (
	"crypto/sha256"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/dbtest"
	"mikao/internal/password"
	"mikao/internal/service"
	"mikao/migrations"
)

// migrateTo brings an empty database to the schema of an older mikao.
func migrateTo(t *testing.T, pool *pgxpool.Pool, version int64) {
	t.Helper()
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer func() { _ = sqlDB.Close() }()
	provider, err := goose.NewProvider(goose.DialectPostgres, sqlDB, migrations.FS, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(t.Context(), version); err != nil {
		t.Fatal(err)
	}
}

// Users from before the second login step keep their sessions and log in
// as they did.
func TestUpgradeToTOTP(t *testing.T) {
	t.Parallel()
	pool, err := db.Open(t.Context(), dbtest.Empty(t, ""))
	must(t, err)
	t.Cleanup(pool.Close)
	migrateTo(t, pool, 7)
	hasher := password.New(cheap, 1)
	f := &fixture{service.New(pool, hasher), t, pool}

	hash, err := hasher.Hash(t.Context(), goodSecret)
	must(t, err)
	id, token, browser := uuid.NewV7(), config.NewSecret("the token of a session"), config.NewSecret("that of a browser")
	hashOf := func(secret config.Secret) []byte {
		sum := sha256.Sum256([]byte(secret.Reveal()))
		return sum[:]
	}
	f.exec("INSERT INTO users (id, name, role, password_hash, session_generation) VALUES ($1, 'alice', 'superadmin', $2, 5)", id, hash)
	f.exec(`INSERT INTO sessions (id, user_id, token_hash, generation, address, user_agent, expires_at)
		VALUES ($1, $2, $3, 5, '192.0.2.1', 'laptop', now() + interval '1 day')`, uuid.NewV7(), id, hashOf(token))
	f.exec("INSERT INTO known_browsers (token_hash, user_id, expires_at) VALUES ($1, $2, now() + interval '1 day')", hashOf(browser), id)

	applied, err := db.Migrate(t.Context(), pool)
	if err != nil || len(applied) == 0 {
		t.Fatalf("applied %v, %v", applied, err)
	}
	login, err := f.Authenticate(t.Context(), token, laptop)
	if err != nil || login.User.ID != id {
		t.Errorf("the session: got %+v, %v", login, err)
	}
	if known, err := f.IsKnownBrowser(t.Context(), "alice", browser); err != nil || !known {
		t.Errorf("the browser: got %v, %v", known, err)
	}
	f.login("alice", laptop)
	if _, err := f.Authenticate(t.Context(), token, laptop); err != nil {
		t.Errorf("the session after a login: %v", err)
	}
}
