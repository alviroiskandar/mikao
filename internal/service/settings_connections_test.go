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
