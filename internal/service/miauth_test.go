package service_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

const callback = "https://mikao.example/settings/connections/miauth"

// sessionOf returns the session in the URL of an approval page.
func sessionOf(t *testing.T, page string) string {
	t.Helper()
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(u.Path, "/miauth/")
}

// approve connects an account by MiAuth, with the key that the server
// gives out.
func (c *connected) approve(actor service.Actor, server *misskeytest.Fake, key string) (service.Revocation, error) {
	c.t.Helper()
	page, err := c.BeginMiAuth(c.t.Context(), actor, server.URL, callback)
	if err != nil {
		c.t.Fatal(err)
	}
	session := sessionOf(c.t, page)
	server.Approve(session, key)
	return c.CompleteMiAuth(c.t.Context(), actor, config.NewSecret(session))
}

func TestMiAuth(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	page, err := f.BeginMiAuth(t.Context(), owner, f.server.URL, callback)
	must(t, err)
	session := sessionOf(t, page)
	u, err := url.Parse(page)
	must(t, err)
	if _, err := uuid.Parse(session); err != nil || u.Scheme+"://"+u.Host != f.server.URL ||
		u.Query().Get("callback") != callback || u.Query().Get("name") != "mikao" ||
		u.Query().Get("permission") != strings.Join(misskeytest.Permissions, ",") {
		t.Errorf("got %s", page)
	}
	key := f.server.AddKey("ali")
	f.server.Approve(session, key)

	eve := service.AsUser(f.add("eve", authz.Superadmin).ID)
	for name, actor := range map[string]service.Actor{"another user": eve, "command line": commandLine} {
		_, err := f.CompleteMiAuth(t.Context(), actor, config.NewSecret(session))
		if err == nil {
			t.Errorf("%s completed it", name)
		}
	}
	got, err := f.CompleteMiAuth(t.Context(), owner, config.NewSecret(session))
	must(t, err)
	if got.Err != nil || got.Connection.OwnerID != alice.ID || got.Connection.Username != "ali" || f.lastDetail("by") != "miauth" {
		t.Errorf("got %+v", got)
	}
	must(t, f.use(owner, got.Connection))
	_, err = f.CompleteMiAuth(t.Context(), owner, config.NewSecret(session))
	wantError(t, "a second time", err, service.ErrNotFound)
}

func TestMiAuthReplacesAKey(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	connection, old := f.connect(alice, f.server, "ali")
	again := func(key string) (service.Revocation, error) {
		page, err := f.BeginMiAuthAgain(t.Context(), owner, connection.ID, callback)
		must(t, err)
		f.server.Approve(sessionOf(t, page), key)
		return f.CompleteMiAuth(t.Context(), owner, config.NewSecret(sessionOf(t, page)))
	}
	other := f.server.AddKey("bob")
	_, err := again(other)
	wantError(t, "another account", err, service.ErrOtherAccount)
	if f.server.Works(other) || !f.server.Works(old) {
		t.Error("the wrong key was revoked")
	}
	key := f.server.AddKey("ali")
	got, err := again(key)
	must(t, err)
	if got.Connection.ID != connection.ID || got.Err != nil || f.server.Works(old) || !f.server.Works(key) {
		t.Errorf("got %+v", got)
	}
}

// Nobody else knows a key that was approved, so it must not stay valid if
// mikao does not keep it.
func TestMiAuthRevokesAKeyItCannotUse(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	f.connect(alice, f.server, "ali")
	for name, key := range map[string]string{
		"already connected": f.server.AddKey("ali"),
		"no permission":     f.server.Add(misskeytest.FakeKey{ID: "b", Username: "b"}),
		"strange name":      f.server.Add(misskeytest.FakeKey{ID: "c", Username: "../c", Permissions: misskeytest.Permissions}),
	} {
		if _, err := f.approve(service.AsUser(alice.ID), f.server, key); err == nil {
			t.Errorf("%s: got no error", name)
		} else if strings.Contains(err.Error(), "could not be revoked") {
			t.Errorf("%s: got %v", name, err)
		}
		if f.server.Works(key) {
			t.Errorf("%s: the key still works", name)
		}
	}
}

// Whoever reads the reason must not take it for that of the revocation.
func TestMiAuthLeavesAKey(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	f.connect(alice, f.server, "ali")
	f.server.Before("i/revoke-token", func() { f.server.SetDown(true) })
	_, err := f.approve(service.AsUser(alice.ID), f.server, f.server.AddKey("ali"))
	wantError(t, "already connected", err, service.ErrAlreadyConnected)
	var left *service.UnrevokedKeyError
	if !errors.As(err, &left) || !errors.Is(left.Cause, misskey.ErrOutcomeUnknown) || errors.Is(err, misskey.ErrOutcomeUnknown) {
		t.Errorf("got %v", err)
	}
}

func TestMiAuthEnds(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	owner := service.AsUser(alice.ID)
	begin := func() string {
		page, err := f.BeginMiAuth(t.Context(), owner, f.server.URL, callback)
		must(t, err)
		return sessionOf(t, page)
	}
	complete := func(session string) error {
		_, err := f.CompleteMiAuth(t.Context(), owner, config.NewSecret(session))
		return err
	}
	wantError(t, "without approval", complete(begin()), service.ErrNotApproved)

	expired := begin()
	f.server.Approve(expired, f.server.AddKey("ali"))
	f.exec("UPDATE miauth_sessions SET expires_at = now() - interval '1 second'")
	wantError(t, "too late", complete(expired), service.ErrNotFound)

	oldest := begin()
	var n int
	if f.scan(&n, "SELECT count(*) FROM miauth_sessions"); n != 1 {
		t.Errorf("%d sessions are stored; the expired one should be gone", n)
	}
	for range 10 {
		begin()
	}
	if f.scan(&n, "SELECT count(*) FROM miauth_sessions"); n != 10 {
		t.Errorf("%d sessions are stored", n)
	}
	wantError(t, "with too many", complete(oldest), service.ErrNotFound)

	_, err := f.BeginMiAuth(t.Context(), commandLine, f.server.URL, callback)
	wantError(t, "command line", err, service.ErrNotAllowed)
	_, err = f.BeginMiAuth(t.Context(), owner, "http://postgres", callback)
	wantInputError(t, "bad server", err, "server", "public")
}
