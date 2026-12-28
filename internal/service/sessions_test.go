package service_test

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/service"
)

var (
	laptop = service.Client{Address: netip.MustParseAddr("192.0.2.1"), UserAgent: "laptop"}
	phone  = service.Client{Address: netip.MustParseAddr("2001:db8::1"), UserAgent: "phone"}
	none   config.Secret
)

// login starts a session of a user that has goodSecret.
func (f *fixture) login(name string, client service.Client) (service.NewSession, service.Login) {
	f.t.Helper()
	user, err := f.VerifyLogin(f.t.Context(), name, goodSecret)
	if err != nil {
		f.t.Fatal(err)
	}
	started, err := f.StartSession(f.t.Context(), user, none, client, none)
	if err != nil {
		f.t.Fatal(err)
	}
	login, err := f.Authenticate(f.t.Context(), started.Token, client)
	if err != nil {
		f.t.Fatal(err)
	}
	return started, login
}

func (f *fixture) checkEnded(what string, session service.NewSession) {
	f.t.Helper()
	if got, err := f.Authenticate(f.t.Context(), session.Token, laptop); !errors.Is(err, service.ErrNoSession) {
		f.t.Errorf("%s: got %+v, %v", what, got, err)
	}
}

func TestStartSession(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("Alice", authz.User)
	before := f.countAudit()
	first, login := f.login("alice", laptop)
	second, _ := f.login("alice", phone)
	if login.User != alice || first.User != alice {
		t.Errorf("got %+v, %+v", login, first.User)
	}
	if first.Token == second.Token || len(first.Token.Reveal()) < 26 || first.Token == first.Browser {
		t.Error("the tokens are not random")
	}

	var stored string
	f.scan(&stored, "SELECT json_agg(s)::text || (SELECT json_agg(k)::text FROM known_browsers k) FROM sessions s")
	for _, secret := range []config.Secret{first.Token, first.Browser} {
		if strings.Contains(stored, secret.Reveal()) {
			t.Error("the database has a token")
		}
	}

	if got := f.countAudit() - before; got != 2 {
		t.Errorf("%d audit entries", got)
	}
	log, err := f.ListAudit(t.Context(), commandLine, service.PageRequest{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	entry := log.Items[0]
	if entry.Action != service.ActionUserLogin || *entry.ActorID != alice.ID || *entry.SubjectID != alice.ID ||
		entry.SubjectName != "Alice" || entry.Details["address"] != "2001:db8::1" {
		t.Errorf("got %+v", entry)
	}
	for _, token := range []string{"", "x", first.Browser.Reveal(), first.Token.Reveal() + "x"} {
		f.checkEnded("wrong token", service.NewSession{Token: config.NewSecret(token)})
	}
}

// What happens between the check of the password and the start of the
// session voids the login.
func TestStartSessionAfterAChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	for name, run := range userOperations {
		if name == "get" || name == "rename" || name == "enable" {
			continue
		}
		f.add("alice", authz.User)
		f.exec("UPDATE users SET totp = true")
		user, err := f.VerifyLogin(t.Context(), "alice", goodSecret)
		if err != nil {
			t.Fatal(err)
		}
		if err := run(t.Context(), f.Service, commandLine, user.ID); err != nil {
			t.Fatal(err)
		}
		before := f.countAudit()
		if _, err := f.StartSession(t.Context(), user, none, laptop, none); !errors.Is(err, service.ErrWrongPassword) {
			t.Errorf("%s: got %v", name, err)
		}
		if f.countAudit() != before {
			t.Errorf("%s: recorded a login", name)
		}
		f.exec("DELETE FROM users")
	}
}

// The user may not be disabled while the session is being stored, or
// there would be no telling which came first.
func TestStartSessionWaitsForAChange(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	alice := f.add("alice", authz.User)
	tx, err := f.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(t.Context()) }()
	if _, err := tx.Exec(t.Context(), "UPDATE users SET session_generation = session_generation + 1"); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() {
		_, err := f.StartSession(t.Context(), alice, none, laptop, none)
		result <- err
	}()
	select {
	case err := <-result:
		t.Fatalf("did not wait: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-result; !errors.Is(err, service.ErrWrongPassword) {
		t.Errorf("got %v", err)
	}
}

func TestSessionsExpire(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("alice", authz.User)
	session, login := f.login("alice", laptop)
	// Moves the session into the past.
	age := func(created, used string) {
		f.exec(`UPDATE sessions SET created_at = now() - $1::interval, last_used_at = now() - $2::interval,
			expires_at = LEAST(now() - $1::interval + interval '30 days', now() - $2::interval + interval '7 days')`, created, used)
	}
	left := func() (hours float64) {
		f.scan(&hours, "SELECT extract(epoch FROM expires_at - now())::float8 / 3600 FROM sessions WHERE id = $1", login.SessionID)
		return hours
	}
	use := func(client service.Client) {
		t.Helper()
		if _, err := f.Authenticate(t.Context(), session.Token, client); err != nil {
			t.Fatal(err)
		}
	}
	if got := left(); got < 167 || got > 168 {
		t.Errorf("a new session has %v hours", got)
	}

	age("6 days", "6 days")
	use(phone)
	if got := left(); got < 167 || got > 168 {
		t.Errorf("a used session has %v hours", got)
	}
	sessions, err := f.ListSessions(t.Context(), login.Actor())
	if err != nil || len(sessions) != 1 || sessions[0].Client != phone {
		t.Errorf("got %+v, %v", sessions, err)
	}

	// Within a few minutes, nothing is written.
	age("6 days", "4 minutes")
	use(laptop)
	var used bool
	f.scan(&used, "SELECT last_used_at > now() - interval '3 minutes' FROM sessions")
	if used {
		t.Error("every use is written")
	}

	age("29 days 12 hours", "1 hour")
	use(laptop)
	if got := left(); got < 11 || got > 12 {
		t.Errorf("an old session has %v hours", got)
	}

	for _, ages := range [][2]string{{"30 days", "1 minute"}, {"8 days", "7 days"}} {
		age(ages[0], ages[1])
		f.checkEnded("expired", session)
		if sessions, err := f.ListSessions(t.Context(), login.Actor()); err != nil || len(sessions) != 0 {
			t.Errorf("expired: listed %+v, %v", sessions, err)
		}
	}
}

func TestListAndEndSessions(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("alice", authz.User)
	f.add("bob", authz.Superadmin)
	ctx := t.Context()
	first, one := f.login("alice", laptop)
	second, two := f.login("alice", phone)
	bobs, bob := f.login("bob", laptop)
	alice := one.Actor()

	sessions, err := f.ListSessions(ctx, alice)
	if err != nil || len(sessions) != 2 || sessions[0].ID != two.SessionID || sessions[1].ID != one.SessionID ||
		sessions[0].Client != phone || time.Since(sessions[0].LastUsedAt) > time.Minute {
		t.Errorf("got %+v, %v", sessions, err)
	}

	for name, id := range map[string]uuid.UUID{"another user's": bob.SessionID, "nobody's": uuid.NewV7()} {
		if err := f.EndSession(ctx, alice, id); !errors.Is(err, service.ErrNotFound) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	// Not even a superadmin reaches the sessions of others here.
	if err := f.EndSession(ctx, bob.Actor(), one.SessionID); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("superadmin: got %v", err)
	}
	if err := f.EndSession(ctx, alice, two.SessionID); err != nil {
		t.Fatal(err)
	}
	f.checkEnded("ended", second)

	third, _ := f.login("alice", phone)
	if err := f.EndOtherSessions(ctx, alice, one.SessionID); err != nil {
		t.Fatal(err)
	}
	f.checkEnded("another", third)
	for _, session := range []service.NewSession{first, bobs} {
		if _, err := f.Authenticate(ctx, session.Token, laptop); err != nil {
			t.Errorf("a session that was to be kept: %v", err)
		}
	}

	_, listErr := f.ListSessions(ctx, commandLine)
	for _, err := range []error{listErr, f.EndSession(ctx, commandLine, one.SessionID), f.EndOtherSessions(ctx, commandLine, one.SessionID)} {
		if !errors.Is(err, service.ErrNotAllowed) {
			t.Errorf("command line: got %v", err)
		}
	}
}

func TestOldestSessionsMakeRoom(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("alice", authz.User)
	first, _ := f.login("alice", laptop)
	f.exec("UPDATE sessions SET last_used_at = now() - interval '1 hour'")
	second, login := f.login("alice", laptop)
	for range 49 {
		f.login("alice", laptop)
	}
	f.checkEnded("the oldest", first)
	if sessions, err := f.ListSessions(t.Context(), login.Actor()); err != nil || len(sessions) != 50 {
		t.Errorf("%d sessions, %v", len(sessions), err)
	}
	if _, err := f.Authenticate(t.Context(), second.Token, laptop); err != nil {
		t.Error(err)
	}
	var browsers int
	f.scan(&browsers, "SELECT count(*) FROM known_browsers")
	if browsers != 50 {
		t.Errorf("%d known browsers", browsers)
	}
}

func TestKnownBrowsers(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("Alice", authz.User)
	f.add("bob", authz.User)
	ctx := t.Context()
	first, login := f.login("alice", laptop)
	known := func(name string, browser config.Secret) bool {
		t.Helper()
		known, err := f.IsKnownBrowser(ctx, name, browser)
		if err != nil {
			t.Fatal(err)
		}
		return known
	}
	if err := f.EndSession(ctx, login.Actor(), login.SessionID); err != nil {
		t.Fatal(err)
	}
	if !known("aLICE", first.Browser) {
		t.Error("forgotten at the end of the session")
	}
	for _, name := range []string{"bob", "nobody", "", "not\x00valid"} {
		if known(name, first.Browser) {
			t.Errorf("known to %q", name)
		}
	}
	if known("alice", none) || known("alice", first.Token) {
		t.Error("a wrong secret is known")
	}

	second, err := f.StartSession(ctx, first.User, none, laptop, first.Browser)
	if err != nil {
		t.Fatal(err)
	}
	if known("alice", first.Browser) || !known("alice", second.Browser) {
		t.Error("the new secret did not replace the old one")
	}
	f.exec("UPDATE known_browsers SET expires_at = now()")
	if known("alice", second.Browser) {
		t.Error("known for good")
	}
}

func TestStrangeUserAgents(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("alice", authz.User)
	for sent, want := range map[string]string{
		"a\x00b\xffc":                        "abc",
		strings.Repeat("\u00e9", 300):        strings.Repeat("\u00e9", 256),
		"x" + strings.Repeat("\u00e9", 1000): "x" + strings.Repeat("\u00e9", 255),
	} {
		_, login := f.login("alice", service.Client{Address: laptop.Address, UserAgent: sent})
		sessions, err := f.ListSessions(t.Context(), login.Actor())
		if err != nil || sessions[0].Client.UserAgent != want {
			t.Errorf("got %+v, %v", sessions, err)
		}
	}
}

func TestCleanUp(t *testing.T) {
	t.Parallel()
	f := newFixture(t)
	f.add("alice", authz.User)
	f.add("bob", authz.User)
	kept, _ := f.login("alice", laptop)
	_, expired := f.login("alice", laptop)
	f.exec("UPDATE sessions SET expires_at = now() WHERE id = $1", expired.SessionID)
	_, voided := f.login("bob", laptop)
	if _, err := f.ResetPassword(t.Context(), commandLine, voided.User.ID, newSecret); err != nil {
		t.Fatal(err)
	}
	f.exec("UPDATE known_browsers SET expires_at = now() WHERE user_id = $1", voided.User.ID)

	if err := f.CleanUp(t.Context()); err != nil {
		t.Fatal(err)
	}
	var sessions, browsers int
	f.scan(&sessions, "SELECT count(*) FROM sessions")
	f.scan(&browsers, "SELECT count(*) FROM known_browsers")
	if sessions != 1 || browsers != 2 {
		t.Errorf("%d sessions and %d browsers are left", sessions, browsers)
	}
	if _, err := f.Authenticate(t.Context(), kept.Token, laptop); err != nil {
		t.Error(err)
	}
}
