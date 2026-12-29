package service_test

import (
	"log/slog"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/password"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// process returns a Service like another process has, on the same database.
func (f *fixture) process(options ...service.Option) *service.Service {
	return service.New(f.pool, password.New(cheap, 4), options...)
}

func quiet() *slog.Logger { return slog.New(slog.DiscardHandler) }

func wantLook(t *testing.T, what string, look <-chan struct{}) {
	t.Helper()
	select {
	case <-look:
	case <-time.After(5 * time.Second):
		t.Errorf("%s: nobody has to look", what)
	}
}

func wantNoLook(t *testing.T, what string, look <-chan struct{}) {
	t.Helper()
	select {
	case <-look:
		t.Errorf("%s: somebody has to look", what)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestAccessAcrossProcesses(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	server := f.process(service.WithRedis(redistest.New(t), quiet()))
	command := f.process(service.WithRedis(redistest.New(t), quiet()))
	look, stop := server.WatchAccess(alice.ID)
	defer stop()
	wantLook(t, "listening has begun", look)

	disable := func(id uuid.UUID) {
		t.Helper()
		_, err := command.DisableUser(t.Context(), commandLine, id)
		must(t, err)
	}
	disable(alice.ID)
	wantLook(t, "another process has disabled the user", look)
	disable(bob.ID)
	wantNoLook(t, "another user was disabled", look)

	// Many changes are one reason to look.
	for range 5 {
		_, err := server.ResetPassword(t.Context(), commandLine, alice.ID, goodSecret)
		must(t, err)
	}
	wantLook(t, "the password has changed", look)
	time.Sleep(100 * time.Millisecond) // for the message that comes back
	for len(look) > 0 {
		<-look
	}

	// Anybody could write this.
	client := redistest.New(t)
	for _, text := range []string{"", "x", strings.Repeat("x", 1000)} {
		must(t, client.Publish(t.Context(), "mikao:access", text).Err())
	}
	wantNoLook(t, "nonsense", look)
}

func TestAccessAfterRedisWasDown(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("alice", authz.User)
	way := redistest.NewSwitch(t)
	server := f.process(service.WithRedis(redistest.At(t, way.URL()), quiet()))
	look, stop := server.WatchAccess(alice.ID)
	defer stop()
	wantLook(t, "listening has begun", look)
	way.Off()
	command := f.process(service.WithRedis(redistest.New(t), quiet()))
	_, err := command.DisableUser(t.Context(), commandLine, alice.ID)
	must(t, err)
	wantNoLook(t, "while redis is down", look)
	way.On()
	wantLook(t, "once redis is back", look)
}

// Without Redis the change is made all the same, and this process knows.
func TestAccessWithoutRedis(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("alice", authz.User)
	log := &strings.Builder{}
	for name, s := range map[string]*service.Service{
		"none":   f.process(),
		"silent": f.process(service.WithRedis(redistest.At(t, redistest.Silent(t)), slog.New(slog.NewTextHandler(log, nil)))),
	} {
		look, stop := s.WatchAccess(alice.ID)
		start := time.Now()
		for range 20 {
			_, err := s.ResetPassword(t.Context(), commandLine, alice.ID, goodSecret)
			must(t, err)
		}
		// Only the first few wait for Redis, or it would be ten seconds and what
		// the changes take themselves.
		if took := time.Since(start); took > 9*time.Second {
			t.Errorf("%s: it took %v", name, took)
		}
		wantLook(t, name, look)
		stop()
	}
	if strings.Count(log.String(), "redis is down") != 1 {
		t.Errorf("logged %q", log)
	}
}

// Whatever can end a session or the use of a connection says so.
func TestWhatEndsAccess(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	f.add("root", authz.Superadmin)
	as := service.AsUser(alice.ID)
	c, key := f.connect(alice, f.server, "ali")
	look, stop := f.WatchAccess(alice.ID)
	defer stop()

	login := func() service.NewSession {
		t.Helper()
		s, err := f.StartSession(t.Context(), f.get(alice.ID), none, laptop, config.Secret{})
		must(t, err)
		return s
	}
	first := login()
	<-look // A login can push out an old session.
	session, err := f.Authenticate(t.Context(), first.Token, laptop)
	must(t, err)
	for _, test := range []struct {
		name string
		do   func() error
	}{
		{"EndOtherSessions", func() error { return f.EndOtherSessions(t.Context(), as, session.SessionID) }},
		{"EndSession", func() error { return f.EndSession(t.Context(), as, session.SessionID) }},
		{"ChangeOwnPassword", func() error {
			_, err := f.ChangeOwnPassword(t.Context(), as, service.Proof{Password: goodSecret}, newSecret, laptop)
			return err
		}},
		{"ResetPassword", func() error {
			_, err := f.ResetPassword(t.Context(), commandLine, alice.ID, goodSecret)
			return err
		}},
		{"ChangeRole", func() error {
			_, err := f.ChangeRole(t.Context(), commandLine, alice.ID, authz.Admin)
			return err
		}},
		{"DisableConnection", func() error {
			_, err := f.DisableConnection(t.Context(), as, c.ID)
			return err
		}},
		{"ReplaceKey", func() error {
			_, err := f.ReplaceKey(t.Context(), as, c.ID, config.NewSecret(f.server.AddKey("ali")))
			return err
		}},
		{"AbandonEncryptionKey", func() error {
			f.exec("UPDATE connections SET encryption_key_id = 'lost', key_refused = false")
			_, err := f.AbandonEncryptionKey(t.Context(), commandLine, "lost")
			return err
		}},
		{"a refused key", func() error {
			c, key = f.connect(alice, f.other, "other")
			f.other.Revoke(key)
			_, err := f.CheckConnection(t.Context(), as, c.ID)
			return err
		}},
		{"RemoveConnection", func() error {
			_, err := f.RemoveConnection(t.Context(), as, c.ID)
			return err
		}},
		{"DisableUser", func() error {
			_, err := f.DisableUser(t.Context(), commandLine, alice.ID)
			return err
		}},
		{"DeleteUser", func() error {
			_, err := f.DeleteUser(t.Context(), commandLine, alice.ID)
			return err
		}},
	} {
		must(t, test.do())
		wantLook(t, test.name, look)
		wantNoLook(t, "after "+test.name, look)
	}
}
