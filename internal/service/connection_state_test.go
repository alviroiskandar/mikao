package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func (c *connected) disable(actor service.Actor, connection service.Connection) {
	c.t.Helper()
	if _, err := c.DisableConnection(c.t.Context(), actor, connection.ID); err != nil {
		c.t.Fatal(err)
	}
}

func (c *connected) enable(actor service.Actor, connection service.Connection) error {
	_, err := c.EnableConnection(c.t.Context(), actor, connection.ID)
	return err
}

// use reads the account through the connection.
func (c *connected) use(actor service.Actor, connection service.Connection) error {
	return connectionOperations["use"](c.t.Context(), c, actor, connection)
}

func TestOwnerDisables(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	admin := service.AsUser(f.add("admin", authz.Admin).ID)
	owner := service.AsUser(alice.ID)
	connection, _ := f.connect(alice, f.server, "ali")

	f.disable(owner, connection)
	entries := f.countAudit()
	f.disable(owner, connection)
	if f.countAudit() != entries {
		t.Error("disabling twice was recorded twice")
	}
	f.wantState(connection.ID, "disabled by owner")
	wantError(t, "use", f.use(owner, connection), service.ErrDisabled)
	wantError(t, "use by the command line", f.use(commandLine, connection), service.ErrDisabled)
	_, err := f.CheckConnection(t.Context(), owner, connection.ID)
	wantError(t, "check", err, service.ErrDisabled)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked: %v", calls)
	}
	wantError(t, "enabling by an administrator", f.enable(admin, connection), service.ErrNotAllowed)
	must(t, f.enable(owner, connection))
	f.wantState(connection.ID, "active")
	must(t, f.use(owner, connection))
}

// Nothing an owner can do makes a connection usable that an
// administrator has disabled.
func TestOwnerCannotGetAroundAnAdministrator(t *testing.T) {
	t.Parallel()
	for _, role := range authz.Roles {
		t.Run(string(role), func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			alice := f.add("alice", role)
			owner := service.AsUser(alice.ID)
			root := service.AsUser(f.add("root", authz.Superadmin).ID)
			connection, key := f.connect(alice, f.server, "ali")
			f.disable(root, connection)

			wantError(t, "enable", f.enable(owner, connection), service.ErrDisabledByAdministrator)
			f.disable(owner, connection)
			wantError(t, "disable and enable", f.enable(owner, connection), service.ErrDisabledByAdministrator)
			for _, name := range []string{"use", "check", "replace key", "approve again", "remove"} {
				err := connectionOperations[name](t.Context(), f, owner, connection)
				wantError(t, name, err, service.ErrDisabledByAdministrator)
			}
			if calls := f.server.Calls(); len(calls) != 0 {
				t.Errorf("the server was asked: %v", calls)
			}
			_, err := f.Connect(t.Context(), owner, alice.ID, f.server.URL, config.NewSecret(f.server.AddKey("ali")))
			wantError(t, "connect again", err, service.ErrAlreadyConnected)
			_, err = f.approve(owner, f.server, f.server.AddKey("ali"))
			wantError(t, "approve", err, service.ErrAlreadyConnected)
			f.wantState(connection.ID, "disabled by administrator")
			if !f.server.Works(key) {
				t.Error("the key was revoked")
			}

			// What the owner did stays when the administrator lets go.
			must(t, f.enable(root, connection))
			f.wantState(connection.ID, "disabled by owner")
			must(t, f.enable(owner, connection))
			must(t, f.use(owner, connection))
		})
	}
}

func TestCommandLineDisablesAsAdministrator(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	f.disable(service.AsUser(alice.ID), connection)
	f.disable(commandLine, connection)
	f.wantState(connection.ID, "disabled by administrator")
	must(t, f.enable(commandLine, connection))
	f.wantState(connection.ID, "active")
}

func TestRefusedKeyMakesTheConnectionInvalid(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, key := f.connect(alice, f.server, "ali")

	f.server.SetDown(true)
	wantError(t, "server down", f.use(owner, connection), misskey.ErrUnavailable)
	f.wantState(connection.ID, "active")
	f.server.SetDown(false)

	f.server.Revoke(key)
	wantError(t, "revoked", f.use(owner, connection), misskey.ErrKeyRefused)
	f.wantState(connection.ID, "invalid")
	f.server.Calls()
	wantError(t, "again", f.use(owner, connection), service.ErrKeyInvalid)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked: %v", calls)
	}

	// Enabling does not hide that the key is bad.
	f.disable(owner, connection)
	must(t, f.enable(owner, connection))
	f.wantState(connection.ID, "invalid")

	got, err := f.ReplaceKey(t.Context(), owner, connection.ID, config.NewSecret(f.server.AddKey("ali")))
	must(t, err)
	if got.Err != nil || got.Connection.State != service.StateActive {
		t.Errorf("got %+v", got)
	}
	must(t, f.use(owner, connection))
}

// The answer to a key must not count for the one that has replaced it.
func TestLateRefusalSparesTheNewKey(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	for _, name := range []string{"use", "check"} {
		connection, key := f.connect(alice, f.server, name)
		f.server.Before("i", func() {
			_, err := f.ReplaceKey(t.Context(), owner, connection.ID, config.NewSecret(f.server.AddKey(name)))
			if err != nil || f.server.Works(key) {
				t.Errorf("replace the key: %v", err)
			}
		})
		err := connectionOperations[name](t.Context(), f, owner, connection)
		if name == "use" {
			wantError(t, name, err, misskey.ErrKeyRefused)
		} else {
			must(t, err)
		}
		f.wantState(connection.ID, "active")
		must(t, f.use(owner, connection))
	}
}

func TestCommandLineUseIsRecorded(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	entries := f.countAudit()
	must(t, f.use(service.AsUser(alice.ID), connection))
	if f.countAudit() != entries {
		t.Error("the owner's use was recorded")
	}
	// It is recorded before anything happens.
	f.server.Before("i", func() {
		var text string
		f.scan(&text, `SELECT concat_ws(' ', actor_kind, actor_name, action, subject_name, details->>'owner')
			FROM audit_log ORDER BY id DESC LIMIT 1`)
		if want := "command_line root account.test " + connection.Address() + " alice"; text != want {
			t.Errorf("recorded %q, want %q", text, want)
		}
	})
	must(t, f.use(commandLine, connection))
	if got := f.countAudit() - entries; got != 1 {
		t.Errorf("%d entries", got)
	}
}

func TestCheckConnection(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	account := misskeytest.FakeKey{ID: "idali", Username: "ali", Permissions: []string{"read:account"}}
	key := f.server.Add(account)
	connection, err := f.Connect(t.Context(), owner, alice.ID, f.server.URL, config.NewSecret(key))
	must(t, err)

	account.Name, account.Permissions = "Alice", misskeytest.Permissions
	f.server.Set(key, account)
	got, err := f.CheckConnection(t.Context(), owner, connection.ID)
	must(t, err)
	if got.DisplayName != "Alice" || len(got.Permissions.Missing) != 0 || !got.CheckedAt.After(connection.CheckedAt) {
		t.Errorf("got %+v", got)
	}

	f.server.Revoke(key)
	got, err = f.CheckConnection(t.Context(), owner, connection.ID)
	if err != nil || got.State != service.StateInvalid || got.DisplayName != "Alice" {
		t.Errorf("a revoked key: got %+v, %v", got, err)
	}
	// The server may have been restored from a backup.
	f.server.Set(key, account)
	got, err = f.CheckConnection(t.Context(), owner, connection.ID)
	if err != nil || got.State != service.StateActive {
		t.Errorf("a key that works again: got %+v, %v", got, err)
	}
	account.ID = "another"
	f.server.Set(key, account)
	got, err = f.CheckConnection(t.Context(), owner, connection.ID)
	if err != nil || got.State != service.StateInvalid || got.RemoteID != "idali" {
		t.Errorf("another account: got %+v, %v", got, err)
	}

	f.server.SetDown(true)
	_, err = f.CheckConnection(t.Context(), owner, connection.ID)
	wantError(t, "server down", err, misskey.ErrUnavailable)
}

func TestCheckedConnectionIsRemovedMeanwhile(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	connection, _ := f.connect(alice, f.server, "ali")
	f.server.Before("notes/delete", func() {
		_, err := f.RemoveConnection(t.Context(), commandLine, connection.ID)
		if err != nil {
			t.Error(err)
		}
	})
	_, err := f.CheckConnection(t.Context(), service.AsUser(alice.ID), connection.ID)
	wantError(t, "check", err, service.ErrNotFound)
}

func TestReplaceKey(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, key := f.connect(alice, f.server, "ali")
	replace := func(key string) (service.Revocation, error) {
		return f.ReplaceKey(t.Context(), owner, connection.ID, config.NewSecret(key))
	}

	other := f.server.AddKey("bob")
	_, err := replace(other)
	wantError(t, "another account", err, service.ErrOtherAccount)
	if !f.server.Works(key) || !f.server.Works(other) {
		t.Error("a key was revoked")
	}
	_, err = replace("0123456789abcdef")
	wantInputError(t, "native token", err, "key", "login tokens")
	_, err = replace(strings.Repeat("x", 32))
	wantInputError(t, "unknown key", err, "key", "refused")

	got, err := replace(key)
	if err != nil || got.Err != nil || !f.server.Works(key) {
		t.Errorf("the same key: got %+v, %v", got, err)
	}
	next := f.server.AddKey("ali")
	got, err = replace(next)
	if err != nil || got.Err != nil || f.server.Works(key) || !f.server.Works(next) {
		t.Errorf("a new key: got %+v, %v", got, err)
	}

	// A connection that its owner disabled stays disabled.
	f.disable(owner, connection)
	last := f.server.AddKey("ali")
	f.server.Before("i/revoke-token", func() { f.server.SetDown(true) })
	got, err = replace(last)
	must(t, err)
	wantError(t, "the old key's end", got.Err, misskey.ErrOutcomeUnknown)
	if got.Connection.DisabledBy != service.PartyOwner {
		t.Errorf("got %+v", got.Connection)
	}
}

// The decision is made again when the server has answered.
func TestThingsChangeWhileTheServerIsAsked(t *testing.T) {
	t.Parallel()
	for name, meanwhile := range map[string]struct {
		do   func(*connected, service.User, service.Connection) error
		want error
	}{
		"disabled by an administrator": {func(f *connected, _ service.User, c service.Connection) error {
			_, err := f.DisableConnection(context.Background(), commandLine, c.ID)
			return err
		}, service.ErrDisabledByAdministrator},
		"removed": {func(f *connected, _ service.User, c service.Connection) error {
			f.exec("DELETE FROM connections WHERE id = $1", c.ID)
			return nil
		}, service.ErrNotFound},
		"owner disabled": {func(f *connected, u service.User, _ service.Connection) error {
			_, err := f.DisableUser(context.Background(), commandLine, u.ID)
			return err
		}, service.ErrNotAllowed},
		"owner deleted": {func(f *connected, u service.User, _ service.Connection) error {
			_, err := f.DeleteUser(context.Background(), commandLine, u.ID)
			return err
		}, service.ErrNotAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			for _, operation := range []string{"replace key", "remove", "connect"} {
				user := f.add(strings.ReplaceAll(operation, " ", "-"), authz.User)
				connection, _ := f.connect(user, f.server, "ali")
				endpoint, want := "i", meanwhile.want
				if operation == "remove" {
					endpoint = "i/revoke-token"
				}
				if operation == "connect" && !errors.Is(want, service.ErrNotAllowed) {
					want = nil // The other connection does not matter.
				}
				f.server.Before(endpoint, func() {
					if err := meanwhile.do(f, user, connection); err != nil {
						t.Error(err)
					}
				})
				err := connectionOperations[operation](t.Context(), f, service.AsUser(user.ID), connection)
				wantError(t, operation, err, want)
			}
		})
	}
}
