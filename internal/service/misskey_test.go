//go:build misskey

package service_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/netguard"
	"mikao/internal/redistest"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// onMisskey is a fixture with a user, for an account of its own on a
// running Misskey.
type onMisskey struct {
	*connected
	in      *misskeytest.Instance
	host    string
	account misskeytest.Account
	owner   service.User
	actor   service.Actor
}

func eachMisskey(t *testing.T, f func(t *testing.T, m *onMisskey)) {
	t.Helper()
	misskeytest.Each(t, func(t *testing.T, in *misskeytest.Instance) {
		host := strings.TrimPrefix(in.URL, "http://")
		guard, err := netguard.New(host)
		must(t, err)
		c := &connected{fixture: newFixture(t), guard: guard, keyFile: filepath.Join(t.TempDir(), "mikao.key")}
		_, err = secret.CreateFile(c.keyFile)
		must(t, err)
		c.restart(guard, c.keyFile)
		owner := c.add("alice", authz.User)
		f(t, &onMisskey{c, in, host, in.NewAccount(t), owner, service.AsUser(owner.ID)})
	})
}

func (m *onMisskey) connectKey(key string) (service.Connection, error) {
	return m.Connect(m.t.Context(), m.actor, m.owner.ID, m.in.URL, config.NewSecret(key))
}

// works reports whether Misskey accepts a key.
func (m *onMisskey) works(key string) bool {
	m.t.Helper()
	err := m.in.Call(m.t.Context(), key, "i", nil, nil)
	if err != nil && misskeytest.ErrorCode(err) != "AUTHENTICATION_FAILED" {
		m.t.Fatal(err)
	}
	return err == nil
}

func TestMisskeyConnect(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		_, err := m.connectKey(m.account.NativeToken)
		wantInputError(t, "native token", err, "key", "login tokens")

		c, err := m.connectKey(m.account.Token)
		must(t, err)
		if c.RemoteID != m.account.ID || c.Address() != m.account.Username+"@"+m.host ||
			c.State != service.StateActive || c.AvatarURL == "" ||
			!slices.Equal(c.Permissions.Granted, misskey.Permissions) {
			t.Errorf("got %+v", c)
		}
		must(t, m.use(m.actor, c))

		_, err = m.connectKey(m.in.NewToken(t, m.account, misskeytest.Permissions...))
		wantError(t, "a second time", err, service.ErrAlreadyConnected)
	})
}

func TestMisskeyMissingPermissions(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		_, err := m.connectKey(m.in.NewToken(t, m.account, "write:notes"))
		wantInputError(t, "without read:account", err, "key", "read:account")

		c, err := m.connectKey(m.in.NewToken(t, m.account, "read:account", "write:reactions"))
		must(t, err)
		if want := []misskey.Permission{"read:account", "write:reactions"}; !slices.Equal(c.Permissions.Granted, want) ||
			len(c.Permissions.Missing) != len(misskey.Permissions)-2 || len(c.Permissions.Unknown) != 0 {
			t.Errorf("got %+v", c.Permissions)
		}
	})
}

func TestMisskeyRevokedKey(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "i/revoke-token",
			map[string]string{"token": m.account.Token}, nil))
		wantError(t, "use", m.use(m.actor, c), misskey.ErrKeyRefused)
		m.wantState(c.ID, "invalid")

		other := m.in.NewAccount(t)
		_, err = m.ReplaceKey(t.Context(), m.actor, c.ID, config.NewSecret(other.Token))
		wantError(t, "another account", err, service.ErrOtherAccount)

		page, err := m.BeginMiAuthAgain(t.Context(), m.actor, c.ID, callback)
		must(t, err)
		session := sessionOf(t, page)
		// This is what Misskey's page does when the user approves.
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "miauth/gen-token",
			map[string]any{"session": session, "name": "mikao", "permission": misskeytest.Permissions}, nil))
		result, err := m.CompleteMiAuth(t.Context(), m.actor, config.NewSecret(session))
		must(t, err)
		if result.Err != nil || result.Connection.State != service.StateActive {
			t.Errorf("got %+v", result)
		}
		must(t, m.use(m.actor, c))
	})
}

// Two accounts see the relation of their own to a user, and a follow
// shows as soon as mikao has made it.
func TestMisskeyCachedProfiles(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		m.cache(redistest.New(t), slog.New(slog.DiscardHandler))
		user, other := m.in.NewAccount(t), m.in.NewAccount(t)
		first, err := m.connectKey(m.account.Token)
		must(t, err)
		second, err := m.connectKey(other.Token)
		must(t, err)
		follows := func(what string, connection service.Connection, want bool) {
			t.Helper()
			must(t, m.with(connection, func(ctx context.Context, a *service.ActiveAccount) error {
				byID, err := a.Profile(ctx, user.ID)
				must(t, err)
				byName, err := a.ProfileByName(ctx, user.Username, "")
				must(t, err)
				if byID.ID != user.ID || byName.ID != user.ID || byID.IsFollowing == nil || byName.IsFollowing == nil ||
					*byID.IsFollowing != want || *byName.IsFollowing != want {
					t.Errorf("%s: got %+v and %+v", what, byID, byName)
				}
				return nil
			}))
		}
		follows("before", first, false)
		follows("before, the other", second, false)
		must(t, m.with(first, func(ctx context.Context, a *service.ActiveAccount) error {
			err := a.Follow(ctx, user.ID)
			a.Changed(ctx)
			return err
		}))
		follows("after", first, true)
		follows("after, the other", second, false)

		must(t, m.with(first, func(ctx context.Context, a *service.ActiveAccount) error {
			meta, err := a.Server(ctx)
			if err != nil || meta.URI != m.in.URL || meta.Version != m.in.Version {
				t.Errorf("got %+v, %v", meta, err)
			}
			return nil
		}))
	})
}

func TestMisskeyRemove(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		// Where a key cannot revoke itself, it goes on working, and whoever
		// asked is told.
		ends := m.in.KeysRevokeThemselves(t)
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		next := m.in.NewToken(t, m.account, misskeytest.Permissions...)
		replaced, err := m.ReplaceKey(t.Context(), m.actor, c.ID, config.NewSecret(next))
		must(t, err)
		if (replaced.Err == nil) != ends || m.works(m.account.Token) == ends || !m.works(next) {
			t.Errorf("the old key: %v", replaced.Err)
		}
		removed, err := m.RemoveConnection(t.Context(), m.actor, c.ID)
		must(t, err)
		if (removed.Err == nil) != ends || m.works(next) == ends {
			t.Errorf("the key: %v", removed.Err)
		}
		m.wantState(c.ID, "not found")

		// The same happens when the user is deleted.
		last := m.in.NewToken(t, m.account, misskeytest.Permissions...)
		_, err = m.connectKey(last)
		must(t, err)
		results, err := m.DeleteUser(t.Context(), commandLine, m.owner.ID)
		must(t, err)
		if len(results) != 1 || (results[0].Err == nil) != ends || m.works(last) == ends {
			t.Errorf("got %+v", results)
		}
	})
}

func TestMisskeyNewServer(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		found, err := m.CheckNewServer(t.Context(), m.actor, m.owner.ID, m.in.URL)
		must(t, err) // It has all that mikao needs.
		want := service.KeyStays
		if m.in.KeysRevokeThemselves(t) {
			want = service.KeyRevocable
		}
		if found.KeyEnd != want {
			t.Errorf("got %q, want %q", found.KeyEnd, want)
		}
	})
}
