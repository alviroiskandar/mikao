package service_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func TestServerWithoutWhatIsNeeded(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	before, _ := f.connect(alice, f.server, "ali")
	f.server.SetLacking("notes/children", "emojis")

	key := f.server.AddKey("ben")
	f.server.Calls()
	_, err := f.Connect(t.Context(), actor, alice.ID, f.server.URL, config.NewSecret(key))
	wantError(t, "with a key", err, service.ErrServerLacks)
	if !strings.Contains(err.Error(), "emojis, notes/children") {
		t.Errorf("got %v", err)
	}
	_, err = f.BeginMiAuth(t.Context(), actor, f.server.URL, callback)
	wantError(t, "by MiAuth", err, service.ErrServerLacks)
	_, err = f.CheckNewServer(t.Context(), actor, alice.ID, f.server.URL)
	wantError(t, "asked before", err, service.ErrServerLacks)
	// The key was not shown to it.
	if calls := f.server.Calls(); slices.Contains(calls, "i") {
		t.Errorf("the server was asked %v", calls)
	}

	// Whoever is connected already stays so, whatever they do.
	must(t, f.use(actor, before))
	_, err = f.CheckConnection(t.Context(), actor, before.ID)
	must(t, err)
	_, err = f.ReplaceKey(t.Context(), actor, before.ID, config.NewSecret(f.server.AddKey("ali")))
	must(t, err)
	_, err = f.BeginMiAuthAgain(t.Context(), actor, before.ID, callback)
	must(t, err)

	// A server that does not say what it has is not refused.
	for name, failure := range map[string]misskeytest.FakeFailure{
		"unknown": {Status: http.StatusNotFound, Code: "UNKNOWN_API_ENDPOINT"}, "broken": {Status: http.StatusInternalServerError},
	} {
		f.server.Fail("endpoints", failure)
		c, err := f.Connect(t.Context(), actor, alice.ID, f.server.URL, config.NewSecret(key))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		_, err = f.RemoveConnection(t.Context(), actor, c.ID)
		must(t, err)
		key = f.server.AddKey("ben")
	}
}

// A list that never comes neither refuses the server nor takes the time that
// connecting needs.
func TestServerWhoseListHangs(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f.server.Before("endpoints", func() { <-release })
	// Less than a page has, and more than the list gets.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	c, err := f.Connect(ctx, service.AsUser(alice.ID), alice.ID, f.server.URL, config.NewSecret(f.server.AddKey("ali")))
	if err != nil || c.State != service.StateActive {
		t.Errorf("got %+v, %v", c, err)
	}
}

func TestKeyEnd(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	want := func(what string, want service.KeyEnd) {
		t.Helper()
		found, err := f.CheckNewServer(t.Context(), actor, alice.ID, f.server.URL)
		if err != nil || found != (service.NewServer{Software: service.SoftwareMisskey, KeyEnd: want}) {
			t.Errorf("%s: a new server: got %q, %v", what, found, err)
		}
		got, err := f.ConnectionKeyEnd(t.Context(), actor, c.ID)
		if err != nil || got != want {
			t.Errorf("%s: a connection: got %q, %v", what, got, err)
		}
	}
	want("Misskey", service.KeyRevocable)
	f.server.SetKeysStay(true)
	want("a server that does not allow it", service.KeyStays)
	f.server.Fail("i/revoke-token", misskeytest.FakeFailure{Status: http.StatusForbidden})
	want("a proxy answers", service.KeyEndUnsure)

	_, err := f.ConnectionKeyEnd(t.Context(), service.AsUser(bob.ID), c.ID)
	wantError(t, "somebody else's", err, service.ErrNotFound)
	_, err = f.CheckNewServer(t.Context(), service.AsUser(bob.ID), alice.ID, f.server.URL)
	wantError(t, "for somebody else", err, service.ErrNotFound)

	// It goes on working, and whoever removes it is told.
	f.server.Fail("i/revoke-token", misskeytest.FakeFailure{})
	key := f.server.AddKey("ali")
	replaced, err := f.ReplaceKey(t.Context(), actor, c.ID, config.NewSecret(key))
	if err != nil || replaced.Err == nil {
		t.Errorf("replaced: got %+v, %v", replaced, err)
	}
	removed, err := f.RemoveConnection(t.Context(), actor, c.ID)
	if err != nil || removed.Err == nil || !f.server.Works(key) {
		t.Errorf("removed: got %+v, %v", removed, err)
	}
	f.wantState(c.ID, "not found")
}
