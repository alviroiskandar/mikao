package service_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"sync"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/secret"
	"mikao/internal/service"
)

func (c *connected) lastDetail(key string) (value string) {
	c.t.Helper()
	c.scan(&value, "SELECT coalesce(details->>$1, '') FROM audit_log ORDER BY id DESC LIMIT 1", key)
	return value
}

func TestRemoveConnection(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	admin := service.AsUser(f.add("admin", authz.Admin).ID)
	for name, actor := range map[string]service.Actor{
		"owner": service.AsUser(alice.ID), "administrator": admin, "command line": commandLine,
	} {
		connection, key := f.connect(alice, f.server, "ali")
		if name != "owner" {
			f.disable(admin, connection)
		}
		got, err := f.RemoveConnection(t.Context(), actor, connection.ID)
		must(t, err)
		if got.Err != nil || got.Connection.ID != connection.ID || f.server.Works(key) {
			t.Errorf("%s: got %+v", name, got)
		}
		f.wantState(connection.ID, "not found")
		if got := f.lastDetail("revoked"); got != "yes" {
			t.Errorf("%s: recorded revoked=%q", name, got)
		}
	}
}

// Whatever keeps the key from being revoked, the connection goes and the
// actor is told.
func TestRemoveWithoutRevoking(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		prepare func(f *connected, key string) error
		want    error // nil if the key counts as revoked
	}{
		"revoked before": {func(f *connected, key string) error { f.server.Revoke(key); return nil }, nil},
		"server down":    {func(f *connected, _ string) error { f.server.SetDown(true); return nil }, misskey.ErrOutcomeUnknown},
		"no key file":    {func(f *connected, _ string) error { return os.Remove(f.keyFile) }, fs.ErrNotExist},
		"another key file": {func(f *connected, _ string) error {
			err := os.Remove(f.keyFile)
			_, createErr := secret.CreateFile(f.keyFile)
			return errors.Join(err, createErr)
		}, new(secret.UnknownKeyError)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			alice := f.add("alice", authz.User)
			connection, key := f.connect(alice, f.server, "ali")
			must(t, test.prepare(f, key))
			f.restart(f.guard, f.keyFile) // It forgets the keys it has read.
			got, err := f.RemoveConnection(t.Context(), service.AsUser(alice.ID), connection.ID)
			must(t, err)
			var unknown *secret.UnknownKeyError
			if _, isUnknown := test.want.(*secret.UnknownKeyError); isUnknown { //nolint:errorlint // It is the test's own value.
				if !errors.As(got.Err, &unknown) {
					t.Errorf("got %v", got.Err)
				}
			} else if !errors.Is(got.Err, test.want) {
				t.Errorf("got %v, want %v", got.Err, test.want)
			}
			f.wantState(connection.ID, "not found")
			if want := map[bool]string{true: "yes", false: "no"}[test.want == nil]; f.lastDetail("revoked") != want {
				t.Errorf("recorded revoked=%q, want %q", f.lastDetail("revoked"), want)
			}
		})
	}
}

// Closing the browser must not leave a connection whose key is revoked.
func TestRemoveGoesOnWithoutTheCaller(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, key := f.connect(alice, f.server, "ali")
	ctx, cancel := context.WithCancel(t.Context())
	f.server.Before("i/revoke-token", cancel)
	got, err := f.RemoveConnection(ctx, service.AsUser(alice.ID), connection.ID)
	if err != nil || got.Err != nil || f.server.Works(key) {
		t.Errorf("got %+v, %v", got, err)
	}
	f.wantState(connection.ID, "not found")
}

func TestKeyIsReplacedDuringRemoval(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	next := f.server.AddKey("ali")
	f.server.Before("i/revoke-token", func() {
		_, err := f.ReplaceKey(context.Background(), service.AsUser(alice.ID), connection.ID, config.NewSecret(next))
		if err != nil {
			t.Error(err)
		}
	})
	got, err := f.RemoveConnection(t.Context(), service.AsUser(alice.ID), connection.ID)
	if err != nil || got.Err != nil || f.server.Works(next) {
		t.Errorf("the new key still works: %+v, %v", got, err)
	}
}

// If the owner removes a connection while an administrator disables it,
// the administrator wins. The key is gone by then.
func TestDisabledDuringRemoval(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	f.server.Before("i/revoke-token", func() { f.disable(commandLine, connection) })
	_, err := f.RemoveConnection(t.Context(), service.AsUser(alice.ID), connection.ID)
	wantError(t, "remove", err, service.ErrDisabledByAdministrator)
	f.wantState(connection.ID, "disabled by administrator")
	must(t, f.enable(commandLine, connection))
	f.wantState(connection.ID, "invalid")
}

func TestDeleteUserRevokesTheirKeys(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	_, first := f.connect(alice, f.server, "one")
	disabled, second := f.connect(alice, f.server, "two")
	f.disable(commandLine, disabled)
	unreachable, _ := f.connect(alice, f.other, "three")
	kept, bobs := f.connect(bob, f.server, "one")
	_, err := f.BeginMiAuth(t.Context(), service.AsUser(alice.ID), f.server.URL, "https://mikao.example/")
	must(t, err)
	f.other.SetDown(true)

	results, err := f.DeleteUser(t.Context(), commandLine, alice.ID)
	must(t, err)
	if len(results) != 3 {
		t.Fatalf("got %+v", results)
	}
	for _, r := range results {
		if (r.Err != nil) != (r.Connection.ID == unreachable.ID) || r.Connection.OwnerName != "alice" {
			t.Errorf("got %+v", r)
		}
	}
	if f.server.Works(first) || f.server.Works(second) || !f.server.Works(bobs) {
		t.Error("the wrong keys were revoked")
	}
	if got := f.lastDetail("connections"); got != "3" {
		t.Errorf("recorded connections=%q", got)
	}
	f.wantState(kept.ID, "active")
}

func TestRefusedDeletionKeepsTheKeys(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	root := f.add("root", authz.Superadmin)
	connection, _ := f.connect(root, f.server, "ali")
	_, err := f.DeleteUser(t.Context(), commandLine, root.ID)
	wantError(t, "delete", err, service.ErrLastSuperadmin)
	must(t, f.use(service.AsUser(root.ID), connection))
}

// Their order by id is not that by account, in which an index could give
// them to one operation and not to the other.
func TestNoDeadlockWithRotation(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	const connections = 200
	for range 5 {
		alice := f.add("alice", authz.User)
		f.exec(`INSERT INTO connections (id, owner_id, origin, remote_id, username, display_name, avatar_url,
				encrypted_key, encryption_key_id, permissions_granted, permissions_missing, permissions_unknown)
			SELECT ('0198c5a0-0000-7000-8000-' || lpad(n::text, 12, '0'))::uuid, $1, 'https://postgres', $2 - n, 'a' || n, '', '',
				'', 'lost', '{}', '{}', '{}'
			FROM generate_series(1, $2::int) AS n ORDER BY n DESC`, alice.ID, connections)
		var wg sync.WaitGroup
		wg.Go(func() {
			if _, err := f.RotateEncryptionKeys(t.Context(), commandLine); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := f.DeleteUser(t.Context(), commandLine, alice.ID); err != nil {
				t.Error(err)
			}
		})
		wg.Wait()
	}
}

// Operations on a user and on their connections, all at once, must not
// block each other: PostgreSQL would end one with an error.
func TestNoDeadlocks(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	root := service.AsUser(f.add("root", authz.Superadmin).ID)
	for range 10 {
		alice := f.add("alice", authz.User)
		owner := service.AsUser(alice.ID)
		connection, _ := f.connect(alice, f.server, "ali")
		var wg sync.WaitGroup
		for _, run := range []func(context.Context) error{
			func(ctx context.Context) error { _, err := f.DisableConnection(ctx, owner, connection.ID); return err },
			func(ctx context.Context) error { _, err := f.DisableConnection(ctx, root, connection.ID); return err },
			func(ctx context.Context) error { _, err := f.RenameUser(ctx, root, alice.ID, "alicia"); return err },
			func(ctx context.Context) error { _, err := f.DeleteUser(ctx, root, alice.ID); return err },
			func(ctx context.Context) error { _, err := f.RotateEncryptionKeys(ctx, commandLine); return err },
		} {
			wg.Go(func() {
				err := run(t.Context())
				if err != nil && !errors.Is(err, service.ErrNotFound) && !errors.Is(err, service.ErrNotAllowed) {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if t.Failed() {
			return
		}
	}
	var left int
	if f.scan(&left, "SELECT count(*) FROM connections"); left != 0 {
		t.Errorf("%d connections are left", left)
	}
}
