package service_test

import (
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/dbtest"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

var (
	cheap       = password.Params{Memory: 64, Time: 1, Threads: 1}
	commandLine = service.AsCommandLine("root")
	goodSecret  = config.NewSecret("correct horse battery staple")
	newSecret   = config.NewSecret("another long enough password")
)

// fixture is a Service on a database of its own.
type fixture struct {
	*service.Service
	t    *testing.T
	pool *pgxpool.Pool
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	pool := dbtest.New(t)
	return &fixture{service.New(pool, password.New(cheap, 4)), t, pool}
}

// restart replaces the Service, as after a change of the configuration.
func (f *fixture) restart(guard *netguard.Guard, keyFile string) {
	f.Service = service.New(f.pool, password.New(cheap, 4),
		service.WithMisskey(guard, secret.NewKeyring(keyFile)))
}

// add creates a user with goodSecret.
func (f *fixture) add(name string, role authz.Role) service.User {
	f.t.Helper()
	user, err := f.CreateUser(f.t.Context(), commandLine, name, role, goodSecret)
	if err != nil {
		f.t.Fatal(err)
	}
	return user
}

// get returns a user as they are now.
func (f *fixture) get(id uuid.UUID) service.User {
	f.t.Helper()
	user, err := f.GetUser(f.t.Context(), commandLine, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return user
}

// deleteUser is DeleteUser for users without connections.
func (f *fixture) deleteUser(actor service.Actor, id uuid.UUID) error {
	f.t.Helper()
	revoked, err := f.DeleteUser(f.t.Context(), actor, id)
	if len(revoked) != 0 {
		f.t.Errorf("connections were deleted: %+v", revoked)
	}
	return err
}

// scan reads one row directly from the database.
func (f *fixture) scan(target any, sql string, args ...any) {
	f.t.Helper()
	if err := f.pool.QueryRow(f.t.Context(), sql, args...).Scan(target); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) countAudit() (n int) {
	f.t.Helper()
	f.scan(&n, "SELECT count(*) FROM audit_log")
	return n
}
