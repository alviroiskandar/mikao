//go:build mastodon

package service_test

import (
	"net/url"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// Mastodon allows few logins, so one test does all there is to do.
func TestMastodonAccounts(t *testing.T) {
	mastodontest.Each(t, func(t *testing.T, in *mastodontest.Instance) {
		f := newConnected(t)
		host := strings.TrimPrefix(in.URL, "https://")
		guard, err := netguard.New(host)
		must(t, err)
		options := []service.Option{service.WithMisskey(guard, secret.NewKeyring(f.keyFile))}
		normal := service.New(f.pool, password.New(cheap, 1), options...)
		f.Service = service.New(f.pool, password.New(cheap, 1), append(options, service.WithMastodon())...)
		alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
		_, err = normal.BeginMiAuth(t.Context(), service.AsUser(alice.ID), in.URL, callback)
		wantError(t, "a normal mikao", err, misskey.ErrNotMisskey)

		approve := func(page string, err error) url.Values {
			t.Helper()
			must(t, err)
			to, err := in.Approve(t.Context(), "alice", page)
			must(t, err)
			return to.Query()
		}
		connect := func(user service.User) (service.Revocation, error) {
			t.Helper()
			page, err := f.BeginMiAuth(t.Context(), service.AsUser(user.ID), in.URL, callback)
			return f.CompleteOAuth(t.Context(), service.AsUser(user.ID), back(approve(page, err)))
		}
		check := func(what string, user service.User, c service.Connection, want service.ConnectionState) {
			t.Helper()
			got, err := f.CheckConnection(t.Context(), service.AsUser(user.ID), c.ID)
			if err != nil || got.State != want {
				t.Errorf("%s: got %+v, %v", what, got, err)
			}
		}

		alices, err := connect(alice)
		must(t, err)
		if c := alices.Connection; c.Address() != "alice@"+host || c.RemoteID != in.Users[0].ID || len(c.Permissions.Granted) == 0 || len(c.Permissions.Missing) > 0 {
			t.Errorf("got %+v", c)
		}
		// Once more: the server gives the same token, which must stay valid.
		_, err = connect(alice)
		wantError(t, "again", err, service.ErrAlreadyConnected)
		check("after a second approval", alice, alices.Connection, service.StateActive)

		// Two users of mikao with the same account do not share a token.
		bobs, err := connect(bob)
		must(t, err)
		removed, err := f.RemoveConnection(t.Context(), service.AsUser(alice.ID), alices.Connection.ID)
		if err != nil || removed.Err != nil {
			t.Errorf("got %+v, %v", removed, err)
		}
		check("after another user has gone", bob, bobs.Connection, service.StateActive)

		// Another token, by a code that the server shows.
		byCode, err := f.BeginByCodeAgain(t.Context(), commandLine, bobs.Connection.ID)
		code := approve(byCode.URL, err).Get("code")
		replaced, err := f.CompleteByCode(t.Context(), commandLine, byCode, config.NewSecret(code))
		if err != nil || replaced.Err != nil {
			t.Errorf("got %+v, %v", replaced, err)
		}
		check("with another token", bob, bobs.Connection, service.StateActive)
		results, err := f.DeleteUser(t.Context(), commandLine, bob.ID)
		if err != nil || len(results) != 1 || results[0].Err != nil {
			t.Errorf("got %+v, %v", results, err)
		}
	})
}
