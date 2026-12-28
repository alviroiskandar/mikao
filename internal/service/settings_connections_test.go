package service_test

import (
	"strconv"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/service"
)

// Each way to connect an account obeys the settings, also if they change
// while the server is asked. Another key for a connection is no new one.
func TestSettingsLimitConnecting(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		setting, value string
		want           error
	}{
		"closed":         {connections, "false", service.ErrConnectionsClosed},
		"another server": {servers, "misskey.example.com", service.ErrServerNotAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			user := f.add("alice", authz.User)
			owner := service.AsUser(user.ID)
			existing, _ := f.connect(user, f.server, "before")

			// It changes after the first check.
			change := func() { f.set(test.setting, test.value) }
			pasted := f.server.AddKey("pasted")
			f.server.Before("i", change)
			_, err := f.Connect(t.Context(), owner, user.ID, f.server.URL, config.NewSecret(pasted))
			wantError(t, "Connect, changed meanwhile", err, test.want)

			_, err = f.ResetSetting(t.Context(), commandLine, test.setting)
			must(t, err)
			approved := f.server.AddKey("approved")
			f.server.Before("i", change)
			_, err = f.approve(owner, f.server, approved)
			wantError(t, "CompleteMiAuth, changed meanwhile", err, test.want)
			if f.server.Works(approved) {
				t.Error("the approved key was not revoked")
			}

			// Now it is refused before the server is asked for anything.
			f.server.Calls()
			_, err = f.Connect(t.Context(), owner, user.ID, f.server.URL, config.NewSecret(pasted))
			wantError(t, "Connect", err, test.want)
			_, err = f.Connect(t.Context(), commandLine, user.ID, f.server.URL, config.NewSecret(pasted))
			wantError(t, "Connect on the command line", err, test.want)
			_, err = f.BeginMiAuth(t.Context(), owner, f.server.URL, callback)
			wantError(t, "BeginMiAuth", err, test.want)
			if calls := f.server.Calls(); len(calls) != 0 {
				t.Errorf("the server was asked for %v", calls)
			}

			_, err = f.ReplaceKey(t.Context(), owner, existing.ID, config.NewSecret(f.server.AddKey("before")))
			must(t, err)
		})
	}
}

func TestNewConnectionsOpen(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := service.AsUser(f.add("alice", authz.User).ID)
	for _, want := range []bool{true, false} {
		f.set(connections, strconv.FormatBool(want))
		if open, err := f.NewConnectionsOpen(t.Context(), alice); err != nil || open != want {
			t.Errorf("got %v, %v; want %v", open, err, want)
		}
	}
	_, err := f.NewConnectionsOpen(t.Context(), service.Actor{})
	wantError(t, "nobody", err, service.ErrNotAllowed)
}

func TestConnectionsPerUser(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	owner := service.AsUser(alice.ID)
	f.set(perUser, "2")
	first, _ := f.connect(alice, f.server, "one")
	if limit, reached, err := f.ConnectionLimit(t.Context(), owner); limit != 2 || reached || err != nil {
		t.Errorf("got %d, %v, %v", limit, reached, err)
	}

	// Of two at once, the second has to count the first.
	connect := func(username string) func() error {
		return func() error {
			_, err := f.Connect(t.Context(), owner, alice.ID, f.server.URL, config.NewSecret(f.server.AddKey(username)))
			return err
		}
	}
	errs := f.atOnceOn("connections", connect("two"), connect("three"))
	must(t, errs[0])
	wantError(t, "the second at once", errs[1], service.ErrTooManyConnections)

	// Connections beyond a lowered limit stay as they are.
	f.set(perUser, "1")
	if limit, reached, err := f.ConnectionLimit(t.Context(), owner); limit != 1 || !reached || err != nil {
		t.Errorf("got %d, %v, %v", limit, reached, err)
	}
	f.server.Calls()
	wantError(t, "Connect", connect("four")(), service.ErrTooManyConnections)
	_, err := f.Connect(t.Context(), commandLine, alice.ID, f.server.URL, config.NewSecret(f.server.AddKey("four")))
	wantError(t, "Connect on the command line", err, service.ErrTooManyConnections)
	_, err = f.BeginMiAuth(t.Context(), owner, f.server.URL, callback)
	wantError(t, "BeginMiAuth", err, service.ErrTooManyConnections)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked for %v", calls)
	}
	f.wantState(first.ID, "active")
	_, err = f.ReplaceKey(t.Context(), owner, first.ID, config.NewSecret(f.server.AddKey("one")))
	must(t, err)

	// Others have a limit of their own. Here it is reached while the
	// server is asked.
	approved := f.server.AddKey("approved")
	f.server.Before("i", func() { f.connect(bob, f.other, "bo") })
	_, err = f.approve(service.AsUser(bob.ID), f.server, approved)
	wantError(t, "CompleteMiAuth, reached meanwhile", err, service.ErrTooManyConnections)
	if f.server.Works(approved) {
		t.Error("the approved key was not revoked")
	}

	_, err = f.RemoveConnection(t.Context(), owner, first.ID)
	must(t, err)
	wantError(t, "one is left", connect("five")(), service.ErrTooManyConnections)
}
