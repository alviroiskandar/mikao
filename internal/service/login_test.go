package service_test

import (
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/password"
	"mikao/internal/service"
)

func TestVerifyLogin(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("Alice", authz.User)
	disabled := f.add("disabled", authz.User)
	if _, err := f.DisableUser(t.Context(), commandLine, disabled.ID); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alice", "alice"} {
		if got, err := f.VerifyLogin(t.Context(), name, goodSecret); err != nil || got != alice {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
	for name, secret := range map[string]config.Secret{
		"Alice":        newSecret,
		"disabled":     goodSecret,
		"nobody":       goodSecret,
		"":             goodSecret,
		"not\x00valid": goodSecret,
	} {
		if user, err := f.VerifyLogin(t.Context(), name, secret); !errors.Is(err, service.ErrWrongPassword) || user != (service.User{}) {
			t.Errorf("%q: got %+v, %v", name, user, err)
		}
	}
}

// The longest password works in its longer encoding too, and anything
// much longer is refused without the work of a hash.
func TestLongPasswords(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	composed := config.NewSecret(strings.Repeat("\u00e9", 512))
	decomposed := config.NewSecret(strings.Repeat("e\u0301", 512))
	alice, err := f.CreateUser(t.Context(), commandLine, "alice", authz.User, composed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.VerifyLogin(t.Context(), "alice", decomposed); err != nil {
		t.Errorf("another encoding: %v", err)
	}

	// Without a slot, a hash would never be computed.
	f.Service = service.New(f.pool, password.New(cheap, 0))
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	huge := config.NewSecret(strings.Repeat("x", 4097))
	if _, err := f.VerifyLogin(ctx, "alice", huge); !errors.Is(err, service.ErrWrongPassword) {
		t.Errorf("login: got %v", err)
	}
	if _, err := f.ChangeOwnPassword(ctx, service.AsUser(alice.ID), service.Proof{Password: huge}, newSecret, laptop); !errors.Is(err, service.ErrWrongPassword) {
		t.Errorf("change: got %v", err)
	}
}

// Whether a user exists or is disabled must not show in the time a
// login takes. Nearly all of it goes into the hash, whose memory shows
// that it was computed, and reliably so on a busy host. The test is not
// parallel, since others would add to what is allocated.
func TestFailedLoginsTakeTheSameWork(t *testing.T) {
	const memory = 32 << 20
	f := newFixture(t)
	f.Service = service.New(f.pool, password.New(password.Params{Memory: memory / 1024, Time: 1, Threads: 1}, 1))
	f.add("alice", authz.User)
	disabled := f.add("disabled", authz.User)
	if _, err := f.DisableUser(t.Context(), commandLine, disabled.ID); err != nil {
		t.Fatal(err)
	}
	for name, secret := range map[string]config.Secret{
		"alice": newSecret, "disabled": goodSecret, "nobody": newSecret, "not valid": newSecret,
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if _, err := f.VerifyLogin(t.Context(), name, secret); !errors.Is(err, service.ErrWrongPassword) {
			t.Fatal(err)
		}
		runtime.ReadMemStats(&after)
		if got := after.TotalAlloc - before.TotalAlloc; got < memory || got >= 2*memory {
			t.Errorf("%s: took %d bytes, want one hash of %d", name, got, memory)
		}
	}
}

func TestLoginUpgradesTheHash(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("alice", authz.User)
	stored := func() (hash string) {
		f.scan(&hash, "SELECT password_hash FROM users WHERE id = $1", alice.ID)
		return hash
	}
	old := stored()
	if _, err := f.VerifyLogin(t.Context(), "alice", goodSecret); err != nil {
		t.Fatal(err)
	}
	if stored() != old {
		t.Error("a current hash was replaced")
	}

	f.Service = service.New(f.pool, password.New(password.Params{Memory: 128, Time: 1, Threads: 1}, 1))
	if _, err := f.VerifyLogin(t.Context(), "alice", newSecret); !errors.Is(err, service.ErrWrongPassword) {
		t.Fatal(err)
	}
	if stored() != old {
		t.Error("a wrong password replaced the hash")
	}
	for range 2 { // With the old hash, then with the new one.
		if got, err := f.VerifyLogin(t.Context(), "alice", goodSecret); err != nil || got != alice {
			t.Errorf("got %+v, %v", got, err)
		}
	}
	if stored() == old {
		t.Error("the old hash is still there")
	}
}

// A login that upgrades the hash while the password is reset must not
// bring the old password back.
func TestResetDuringAnUpgrade(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("alice", authz.User)
	f.Service = service.New(f.pool, password.New(password.Params{Memory: 128, Time: 1, Threads: 1}, 2))
	errs := f.atOnce(
		func() error {
			_, err := f.ResetPassword(t.Context(), commandLine, alice.ID, newSecret)
			return err
		},
		func() error {
			_, err := f.VerifyLogin(t.Context(), "alice", goodSecret)
			return err
		},
	)
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	if _, err := f.VerifyLogin(t.Context(), "alice", goodSecret); !errors.Is(err, service.ErrWrongPassword) {
		t.Errorf("the old password: got %v", err)
	}
	if _, err := f.VerifyLogin(t.Context(), "alice", newSecret); err != nil {
		t.Errorf("the new password: %v", err)
	}
}

func TestChangeOwnPassword(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for _, role := range authz.Roles {
		user := f.add(string(role), role)
		actor := service.AsUser(user.ID)
		if _, err := f.ChangeOwnPassword(t.Context(), actor, service.Proof{Password: newSecret}, newSecret, laptop); !errors.Is(err, service.ErrWrongPassword) {
			t.Errorf("%s, wrong password: got %v", role, err)
		}
		changed, err := f.ChangeOwnPassword(t.Context(), actor, service.Proof{Password: goodSecret}, newSecret, laptop)
		if err != nil {
			t.Fatal(err)
		}
		if got, err := f.VerifyLogin(t.Context(), user.Name, newSecret); err != nil || got != changed.User {
			t.Errorf("%s: got %+v, %v, want %+v", role, got, err, changed.User)
		}
		if _, err := f.VerifyLogin(t.Context(), user.Name, goodSecret); !errors.Is(err, service.ErrWrongPassword) {
			t.Errorf("%s, old password: got %v", role, err)
		}
	}
	for name, actor := range map[string]service.Actor{
		"command line": commandLine, "deleted user": service.AsUser(uuid.NewV7()),
	} {
		if _, err := f.ChangeOwnPassword(t.Context(), actor, service.Proof{Password: goodSecret}, newSecret, laptop); !errors.Is(err, service.ErrNotAllowed) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

// Whoever knows the old password must not undo a reset with it.
func TestResetDuringAChangeOfOnesOwn(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("alice", authz.User)
	errs := f.atOnce(
		func() error {
			_, err := f.ResetPassword(t.Context(), commandLine, alice.ID, newSecret)
			return err
		},
		func() error {
			_, err := f.ChangeOwnPassword(t.Context(), service.AsUser(alice.ID), service.Proof{Password: goodSecret}, config.NewSecret("a third long password"), laptop)
			return err
		},
	)
	if errs[0] != nil || !errors.Is(errs[1], service.ErrWrongPassword) {
		t.Errorf("got %v, want a success and ErrWrongPassword", errs)
	}
	if _, err := f.VerifyLogin(t.Context(), "alice", newSecret); err != nil {
		t.Errorf("the password of the reset: %v", err)
	}
}

// Which operations end a session.
func TestEndOfSessions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("root", authz.Superadmin)
	ends := map[string]bool{
		"get": false, "rename": false, "enable": false,
		"disable": true, "delete": true, "change role": true, "reset password": true,
		"disable totp": true,
	}
	valid := func(session service.NewSession) bool {
		t.Helper()
		_, err := f.Authenticate(t.Context(), session.Token, laptop)
		if err != nil && !errors.Is(err, service.ErrNoSession) {
			t.Fatal(err)
		}
		return err == nil
	}
	login := func(name string) service.NewSession {
		session, _ := f.login(name, laptop)
		return session
	}
	for name, run := range userOperations {
		want, found := ends[name]
		if !found {
			t.Fatalf("the table lacks %q", name)
		}
		f.add("alice", authz.User)
		session := login("alice")
		f.exec("UPDATE users SET totp = true WHERE name = 'alice'")
		if err := run(t.Context(), f.Service, commandLine, session.User.ID); err != nil {
			t.Fatal(err)
		}
		if got := !valid(session); got != want {
			t.Errorf("%s: ended is %v, want %v", name, got, want)
		}
		f.exec("DELETE FROM users WHERE name <> 'root'")
	}

	alice := f.add("alice", authz.User)
	session := login("alice")
	if _, err := f.DisableUser(t.Context(), commandLine, alice.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.EnableUser(t.Context(), commandLine, alice.ID); err != nil {
		t.Fatal(err)
	}
	if valid(session) {
		t.Error("enabling a user revived an old session")
	}
	session = login("alice")
	for name, run := range map[string]func() error{
		"same role": func() error {
			_, err := f.ChangeRole(t.Context(), commandLine, alice.ID, authz.User)
			return err
		},
		"already enabled": func() error {
			_, err := f.EnableUser(t.Context(), commandLine, alice.ID)
			return err
		},
	} {
		if err := run(); err != nil {
			t.Fatal(err)
		}
		if !valid(session) {
			t.Errorf("%s: ended the session without a change", name)
		}
	}
	entries := f.countAudit()
	changed, err := f.ChangeOwnPassword(t.Context(), service.AsUser(alice.ID), service.Proof{Password: goodSecret}, newSecret, laptop)
	if err != nil {
		t.Fatal(err)
	}
	if valid(session) || !valid(changed) {
		t.Error("after a change of the password only the session it returns may be valid")
	}
	if got := f.countAudit() - entries; got != 1 {
		t.Errorf("the change has %d audit entries, want one and no login", got)
	}
}
