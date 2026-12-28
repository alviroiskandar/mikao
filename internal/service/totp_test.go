package service_test

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
	"mikao/internal/totp"
)

// totpFixture is a fixture with a key file and a clock that stands still.
type totpFixture struct {
	*fixture
	keyFile string
	now     time.Time
}

func newTOTPFixture(t *testing.T) *totpFixture {
	t.Helper()
	f := &totpFixture{newFixture(t), filepath.Join(t.TempDir(), "key"), time.Now()}
	_, err := secret.CreateFile(f.keyFile)
	must(t, err)
	f.Service = service.New(f.pool, password.New(cheap, 4),
		service.WithMisskey(nil, secret.NewKeyring(f.keyFile)),
		service.WithClock(func() time.Time { return f.now }))
	return f
}

// phoneApp is the app of a user, and what mikao gave them.
type phoneApp struct {
	f        *totpFixture
	user     service.User
	secret   totp.Secret
	recovery []config.Secret
	session  service.NewSession
}

// code returns the code that the app shows, or did some steps ago.
func (a *phoneApp) code(offset int64) config.Secret {
	return config.NewSecret(a.secret.Code(totp.Step(a.f.now) + offset))
}

// next waits for a new code, as one that was used does not work again.
func (a *phoneApp) next() config.Secret {
	a.f.now = a.f.now.Add(30 * time.Second)
	return a.code(0)
}

// wrong returns a code that is none of those around now.
func (a *phoneApp) wrong() config.Secret {
	for i := 0; ; i++ {
		code := config.NewSecret(fmt.Sprintf("%06d", i))
		if !slices.Contains([]config.Secret{a.code(-1), a.code(0), a.code(1)}, code) {
			return code
		}
	}
}

func (a *phoneApp) proof(code config.Secret) service.Proof {
	return service.Proof{Password: goodSecret, Code: code}
}

// protect turns the second login step of a user on.
func (f *totpFixture) protect(user service.User) *phoneApp {
	f.t.Helper()
	ctx, actor := f.t.Context(), service.AsUser(user.ID)
	setup, err := f.BeginTOTP(ctx, actor, goodSecret, "mikao.example")
	must(f.t, err)
	shared, err := totp.ParseSecret(setup.Secret.Reveal())
	must(f.t, err)
	a := &phoneApp{f: f, secret: shared}
	a.session, a.recovery, err = f.EnableTOTP(ctx, actor, goodSecret, setup.Secret, a.code(0), laptop, none)
	must(f.t, err)
	a.user = a.session.User
	return a
}

// start tries to log in with goodSecret and a code.
func (f *totpFixture) start(name string, code config.Secret) (service.NewSession, error) {
	f.t.Helper()
	user, err := f.VerifyLogin(f.t.Context(), name, goodSecret)
	must(f.t, err)
	return f.StartSession(f.t.Context(), user, code, laptop, none)
}

func (f *totpFixture) countSessions() (n int) {
	f.t.Helper()
	f.scan(&n, "SELECT count(*) FROM sessions")
	return n
}

func TestSecondStep(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	a := f.protect(f.add("alice", authz.User))
	if !a.user.TOTP || !f.get(a.user.ID).TOTP {
		t.Error("it is not on")
	}
	sessions, entries := f.countSessions(), f.countAudit()
	for name, code := range map[string]config.Secret{
		"none": none, "only spaces": config.NewSecret(" - "),
	} {
		_, err := f.start("alice", code)
		wantError(t, name, err, service.ErrCodeRequired)
	}
	for name, code := range map[string]config.Secret{
		"that of the setup":  a.code(0),
		"an older one":       a.code(-1),
		"two steps ahead":    a.code(2),
		"a wrong one":        a.wrong(),
		"a password":         goodSecret,
		"not even UTF-8":     config.NewSecret("\xff\x00"),
		"a huge one":         config.NewSecret(strings.Repeat("0", 1<<20)),
		"a recovery code":    config.NewSecret("AAAA-AAAA-AAAA-AAAA-AAAA-AAAA"),
		"a part of a secret": config.NewSecret(a.secret.Text()[:24]),
	} {
		_, err := f.start("alice", code)
		wantError(t, name, err, service.ErrWrongCode)
	}
	if f.countSessions() != sessions || f.countAudit() != entries {
		t.Error("a refused login left something behind")
	}

	// The clock of the phone may be ahead, and then the code of the moment
	// is older than the one that was used.
	if _, err := f.start("alice", a.code(1)); err != nil {
		t.Errorf("one step ahead: %v", err)
	}
	for _, offset := range []int64{-1, 0, 1} {
		_, err := f.start("alice", a.code(offset))
		wantError(t, "not after the last one", err, service.ErrWrongCode)
	}
	a.next()
	a.next()
	a.next()
	if _, err := f.start("alice", a.code(-1)); err != nil {
		t.Errorf("one step behind: %v", err)
	}

	// As apps, people and Japanese keyboards write it.
	code := a.next().Reveal()
	_, err := f.start("alice", config.NewSecret(" "+code[:3]+" "+code[3:]+"\n"))
	must(t, err)
	wide := strings.Map(func(r rune) rune { return r - '0' + '\uff10' }, a.next().Reveal())
	_, err = f.start("alice", config.NewSecret(wide[:9]+"\u3000"+wide[9:]))
	must(t, err)
	if got := f.lastDetail("second_step"); got != "app" {
		t.Errorf("the audit log says %q", got)
	}

	// Nobody else needs a code, and one that is sent anyway does no harm.
	f.add("bob", authz.User)
	for _, code := range []config.Secret{none, a.wrong()} {
		_, err = f.start("bob", code)
		must(t, err)
	}
	if got := f.lastDetail("second_step"); got != "" {
		t.Errorf("the audit log says %q of a login without", got)
	}
}

// lastDetail returns a detail of the newest audit entry.
func (f *totpFixture) lastDetail(name string) (value string) {
	f.t.Helper()
	f.scan(&value, "SELECT coalesce(details->>$1, '') FROM audit_log ORDER BY at DESC LIMIT 1", name)
	return value
}

// Whatever else happens to a user, their password alone begins no session.
func TestNoWayAroundTheSecondStep(t *testing.T) {
	t.Parallel()
	refused := func(f *totpFixture, name string, password config.Secret) {
		f.t.Helper()
		user, err := f.VerifyLogin(f.t.Context(), name, password)
		must(f.t, err)
		sessions := f.countSessions()
		_, err = f.StartSession(f.t.Context(), user, none, laptop, none)
		wantError(f.t, "with the password alone", err, service.ErrCodeRequired)
		if f.countSessions() != sessions {
			f.t.Error("a session was stored")
		}
	}
	for name, change := range map[string]func(*totpFixture, *phoneApp) (login string, password config.Secret){
		"nothing": func(*totpFixture, *phoneApp) (string, config.Secret) { return "alice", goodSecret },
		"reset of the password": func(f *totpFixture, a *phoneApp) (string, config.Secret) {
			_, err := f.ResetPassword(t.Context(), commandLine, a.user.ID, newSecret)
			must(t, err)
			return "alice", newSecret
		},
		"change of the password": func(f *totpFixture, a *phoneApp) (string, config.Secret) {
			_, err := f.ChangeOwnPassword(t.Context(), service.AsUser(a.user.ID), a.proof(a.next()), newSecret, laptop)
			must(t, err)
			return "alice", newSecret
		},
		"another role": func(f *totpFixture, a *phoneApp) (string, config.Secret) {
			_, err := f.ChangeRole(t.Context(), commandLine, a.user.ID, authz.Superadmin)
			must(t, err)
			return "alice", goodSecret
		},
		"another name": func(f *totpFixture, a *phoneApp) (string, config.Secret) {
			_, err := f.RenameUser(t.Context(), commandLine, a.user.ID, "alicia")
			must(t, err)
			return "alicia", goodSecret
		},
		"disabling and enabling": func(f *totpFixture, a *phoneApp) (string, config.Secret) {
			_, err := f.DisableUser(t.Context(), commandLine, a.user.ID)
			must(t, err)
			_, err = f.EnableUser(t.Context(), commandLine, a.user.ID)
			must(t, err)
			return "alice", goodSecret
		},
		"new recovery codes": func(f *totpFixture, a *phoneApp) (string, config.Secret) {
			_, err := f.RenewRecoveryCodes(t.Context(), service.AsUser(a.user.ID), a.proof(a.next()))
			must(t, err)
			return "alice", goodSecret
		},
		"the secret is gone": func(f *totpFixture, _ *phoneApp) (string, config.Secret) {
			f.exec("DELETE FROM totp_secrets")
			f.exec("DELETE FROM recovery_codes")
			return "alice", goodSecret
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newTOTPFixture(t)
			a := f.protect(f.add("alice", authz.User))
			login, password := change(f, a)
			refused(f, login, password)
		})
	}

	t.Run("a known browser", func(t *testing.T) {
		t.Parallel()
		f := newTOTPFixture(t)
		a := f.protect(f.add("alice", authz.User))
		session, err := f.start("alice", a.next())
		must(t, err)
		_, err = f.StartSession(t.Context(), a.user, none, laptop, session.Browser)
		wantError(t, "with its secret", err, service.ErrCodeRequired)
	})
	t.Run("a password verified before", func(t *testing.T) {
		t.Parallel()
		f := newTOTPFixture(t)
		f.add("alice", authz.User)
		before, err := f.VerifyLogin(t.Context(), "alice", goodSecret)
		must(t, err)
		a := f.protect(before)
		_, err = f.StartSession(t.Context(), before, none, laptop, none)
		wantError(t, "from before it was on", err, service.ErrWrongPassword)
		// Whatever the caller says of the user, the database counts.
		claimed := a.user
		claimed.TOTP = false
		_, err = f.StartSession(t.Context(), claimed, none, laptop, none)
		wantError(t, "a user who claims to need none", err, service.ErrCodeRequired)
	})
}

// Somebody with an open session and the password cannot get another session
// or the second step out of the way.
func TestOwnOperationsNeedTheSecondStep(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	ctx := t.Context()
	a := f.protect(f.add("alice", authz.User))
	actor := service.AsUser(a.user.ID)
	operations := map[string]func(service.Proof) error{
		"change the password": func(p service.Proof) error {
			_, err := f.ChangeOwnPassword(ctx, actor, p, goodSecret, laptop)
			return err
		},
		"new recovery codes": func(p service.Proof) (err error) {
			codes, err := f.RenewRecoveryCodes(ctx, actor, p)
			if err == nil {
				a.recovery = codes
			}
			return err
		},
		"turn it off": func(p service.Proof) error {
			_, err := f.DisableOwnTOTP(ctx, actor, p, laptop)
			return err
		},
	}
	entries := f.countAudit()
	for name, run := range operations {
		for _, test := range []struct {
			proof service.Proof
			want  error
		}{
			{a.proof(none), service.ErrCodeRequired},
			{a.proof(a.code(0)), service.ErrWrongCode}, // It was used.
			{a.proof(a.wrong()), service.ErrWrongCode},
			{service.Proof{Password: newSecret, Code: a.code(1)}, service.ErrWrongPassword},
			{service.Proof{Code: a.recovery[0]}, service.ErrWrongPassword},
		} {
			wantError(t, name, run(test.proof), test.want)
		}
	}
	if _, err := f.BeginTOTP(ctx, actor, goodSecret, "x"); !errors.Is(err, service.ErrTOTPOn) {
		t.Errorf("another app: got %v", err)
	}
	other := totp.NewSecret()
	_, _, err := f.EnableTOTP(ctx, actor, goodSecret, config.NewSecret(other.Text()),
		config.NewSecret(other.Code(totp.Step(f.now))), laptop, none)
	wantError(t, "another secret", err, service.ErrTOTPOn)
	if _, err := f.Authenticate(ctx, a.session.Token, laptop); err != nil || f.countAudit() != entries {
		t.Errorf("something has changed: %v", err)
	}

	// With both, by the app and by a recovery code.
	for _, name := range []string{"change the password", "new recovery codes", "turn it off"} {
		must(t, operations[name](a.proof(a.next())))
		if got := f.lastDetail("second_step"); got != "app" {
			t.Errorf("%s: the audit log says %q", name, got)
		}
		if name == "turn it off" {
			a = f.protect(f.get(a.user.ID))
		}
		must(t, operations[name](a.proof(a.recovery[0])))
		if got := f.lastDetail("second_step"); got != "recovery_code" {
			t.Errorf("%s: the audit log says %q", name, got)
		}
	}
	if f.get(a.user.ID).TOTP {
		t.Error("it is still on")
	}
	for _, name := range []string{"new recovery codes", "turn it off"} {
		wantError(t, name, operations[name](a.proof(a.next())), service.ErrTOTPOff)
	}
	for _, table := range []string{"totp_secrets", "recovery_codes"} {
		var left int
		f.scan(&left, "SELECT count(*) FROM "+table)
		if left != 0 {
			t.Errorf("%d rows are left in %s", left, table)
		}
	}
	_, err = f.start("alice", none)
	must(t, err)
}

func TestEnableTOTP(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	ctx := t.Context()
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	mine, login := f.login("alice", laptop)
	other, _ := f.login("alice", phone)
	_, err := f.BeginTOTP(ctx, actor, newSecret, "mikao.example")
	wantError(t, "a wrong password", err, service.ErrWrongPassword)
	setup, err := f.BeginTOTP(ctx, actor, goodSecret, "mikao.example")
	must(t, err)
	if want := "otpauth://totp/mikao.example:alice?secret=" + setup.Secret.Reveal() + "&issuer=mikao.example"; setup.URI.Reveal() != want {
		t.Errorf("got %s, want %s", setup.URI.Reveal(), want)
	}
	shared, err := totp.ParseSecret(setup.Secret.Reveal())
	must(t, err)
	a := &phoneApp{f: f, user: alice, secret: shared}

	enable := func(password, secret, code config.Secret) error {
		session, codes, err := f.EnableTOTP(ctx, actor, password, secret, code, laptop, mine.Browser)
		if err != nil && (session.Token != none || codes != nil) {
			t.Error("a refusal returns something")
		}
		a.session, a.recovery = session, codes
		return err
	}
	entries := f.countAudit()
	wantError(t, "a wrong password", enable(newSecret, setup.Secret, a.code(0)), service.ErrWrongPassword)
	for name, err := range map[string]error{
		"no code":      enable(goodSecret, setup.Secret, none),
		"a wrong code": enable(goodSecret, setup.Secret, a.wrong()),
		"an old code":  enable(goodSecret, setup.Secret, a.code(-2)),
		"a huge code":  enable(goodSecret, setup.Secret, config.NewSecret(strings.Repeat("1", 1000))),
		"no secret":    enable(goodSecret, none, a.code(0)),
		"a short one":  enable(goodSecret, config.NewSecret("AAAAAAAA"), a.code(0)),
	} {
		var input *service.InputError
		if !errors.As(err, &input) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	// Nothing has happened so far, not even to the login.
	if _, err := f.Authenticate(ctx, other.Token, phone); err != nil || f.get(alice.ID) != alice || f.countAudit() != entries {
		t.Errorf("a refusal changed something: %v", err)
	}

	must(t, enable(goodSecret, setup.Secret, a.code(0)))
	for _, session := range []service.NewSession{mine, other} {
		f.checkEnded("from before", session)
	}
	if got, err := f.Authenticate(ctx, a.session.Token, laptop); err != nil || !got.User.TOTP || got.SessionID == login.SessionID {
		t.Errorf("got %+v, %v", got, err)
	}
	// The browser in use stays known, and the others may be somebody's who
	// knows the password.
	for browser, want := range map[config.Secret]bool{mine.Browser: true, other.Browser: false} {
		if known, err := f.IsKnownBrowser(ctx, "alice", browser); err != nil || known != want {
			t.Errorf("known: got %v, %v, want %v", known, err, want)
		}
	}
	var state service.TOTP
	state, err = f.GetTOTP(ctx, actor)
	if want := (service.TOTP{On: true, RecoveryCodes: 10}); err != nil || state != want {
		t.Errorf("got %+v, %v", state, err)
	}
	if got := f.countAudit() - entries; got != 1 {
		t.Errorf("%d audit entries", got)
	}

	// Nothing that begins a session can be read from the database.
	var stored string
	f.scan(&stored, `SELECT (SELECT json_agg(s)::text FROM totp_secrets s) || (SELECT json_agg(r)::text FROM recovery_codes r)
		|| (SELECT json_agg(a)::text FROM audit_log a) || (SELECT json_agg(u)::text FROM users u)`)
	secrets := []string{shared.Text(), string(shared[:]), fmt.Sprintf("%x", shared[:])}
	for _, code := range a.recovery {
		secrets = append(secrets, code.Reveal(), strings.ReplaceAll(code.Reveal(), "-", ""),
			fmt.Sprintf("%x", strings.ReplaceAll(code.Reveal(), "-", "")))
	}
	for _, secret := range secrets {
		if strings.Contains(stored, secret) {
			t.Errorf("the database has %q", secret)
		}
	}

	// Only users themselves have an app.
	for name, actor := range map[string]service.Actor{"command line": commandLine, "deleted user": service.AsUser(uuid.NewV7())} {
		_, beginErr := f.BeginTOTP(ctx, actor, goodSecret, "x")
		_, _, enableErr := f.EnableTOTP(ctx, actor, goodSecret, setup.Secret, a.next(), laptop, none)
		_, disableErr := f.DisableOwnTOTP(ctx, actor, a.proof(a.recovery[0]), laptop)
		_, renewErr := f.RenewRecoveryCodes(ctx, actor, a.proof(a.recovery[0]))
		_, stateErr := f.GetTOTP(ctx, actor)
		for _, err := range []error{beginErr, enableErr, disableErr, renewErr, stateErr} {
			wantError(t, name, err, service.ErrNotAllowed)
		}
	}
}

func TestRecoveryCodes(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	a, b := f.protect(f.add("alice", authz.User)), f.protect(f.add("bob", authz.User))
	if len(a.recovery) != 10 || len(a.recovery[0].Reveal()) != 29 || a.recovery[0] == a.recovery[1] {
		t.Fatal("bad recovery codes")
	}
	session, err := f.start("alice", a.recovery[0])
	must(t, err)
	if session.RecoveryCodesLeft == nil || *session.RecoveryCodesLeft != 9 {
		t.Errorf("left: %v", session.RecoveryCodesLeft)
	}
	if got := f.lastDetail("second_step"); got != "recovery_code" {
		t.Errorf("the audit log says %q", got)
	}
	_, err = f.start("alice", a.recovery[0])
	wantError(t, "a second time", err, service.ErrWrongCode)
	_, err = f.start("alice", b.recovery[0])
	wantError(t, "that of somebody else", err, service.ErrWrongCode)
	typed := strings.ToLower(strings.ReplaceAll(a.recovery[1].Reveal(), "-", " "))
	_, err = f.start("alice", config.NewSecret(typed))
	must(t, err)
	session, err = f.start("alice", a.next())
	if err != nil || session.RecoveryCodesLeft != nil {
		t.Errorf("by the app: got %v, %v", session.RecoveryCodesLeft, err)
	}

	old := a.recovery[2]
	renewed, err := f.RenewRecoveryCodes(t.Context(), service.AsUser(a.user.ID), a.proof(a.recovery[3]))
	must(t, err)
	if _, err := f.Authenticate(t.Context(), session.Token, laptop); err != nil {
		t.Errorf("new codes ended a session: %v", err)
	}
	_, err = f.start("alice", old)
	wantError(t, "an old one", err, service.ErrWrongCode)
	for i, code := range renewed {
		session, err := f.start("alice", code)
		must(t, err)
		if want := int64(9 - i); *session.RecoveryCodesLeft != want {
			t.Errorf("%d are left, want %d", *session.RecoveryCodesLeft, want)
		}
	}
	// The app goes on without any, and those of others are untouched.
	_, err = f.start("alice", a.next())
	must(t, err)
	_, err = f.start("bob", b.recovery[0])
	must(t, err)
}

// Of two requests at once with the same code, one succeeds.
func TestCodesAtOnce(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	a := f.protect(f.add("alice", authz.User))
	login := func(code config.Secret) func() error {
		user, err := f.VerifyLogin(t.Context(), "alice", goodSecret)
		must(t, err)
		return func() error {
			_, err := f.StartSession(t.Context(), user, code, laptop, none)
			return err
		}
	}
	for _, test := range []struct {
		table  string
		first  config.Secret
		second config.Secret
	}{
		{"totp_secrets", a.next(), a.code(0)},
		{"totp_secrets", a.next(), a.code(-1)}, // An older one, that nobody has used.
		{"recovery_codes", a.recovery[0], a.recovery[0]},
	} {
		sessions := f.countSessions()
		errs := f.atOnceOn(test.table, login(test.first), login(test.second))
		// Either may be the first with a recovery code.
		if errs[0] != nil && test.table == "recovery_codes" {
			slices.Reverse(errs)
		}
		if errs[0] != nil || !errors.Is(errs[1], service.ErrWrongCode) || f.countSessions() != sessions+1 {
			t.Errorf("%s: got %v", test.table, errs)
		}
	}
	// A login and a change of the password, with one code for both.
	code := a.next()
	errs := f.atOnceOn("totp_secrets", login(code), func() error {
		_, err := f.ChangeOwnPassword(t.Context(), service.AsUser(a.user.ID), a.proof(code), newSecret, laptop)
		return err
	})
	if errs[0] != nil || !errors.Is(errs[1], service.ErrWrongCode) {
		t.Errorf("got %v", errs)
	}
	// Operations that change the user as well do not block a login.
	errs = f.atOnceOn("totp_secrets", login(a.next()), func() error {
		_, err := f.DisableTOTP(t.Context(), commandLine, a.user.ID)
		return err
	})
	if err := errors.Join(errs...); err != nil {
		t.Error(err)
	}
}

func TestDisableTOTP(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	admin := f.add("admin", authz.Admin)
	root := f.protect(f.add("root", authz.Superadmin))
	a := f.protect(f.add("alice", authz.User))
	_, err := f.DisableTOTP(t.Context(), service.AsUser(root.user.ID), root.user.ID)
	wantError(t, "one's own", err, service.ErrNotAllowed)

	got, err := f.DisableTOTP(t.Context(), service.AsUser(admin.ID), a.user.ID)
	if err != nil || got.TOTP {
		t.Errorf("got %+v, %v", got, err)
	}
	f.checkEnded("without it", a.session)
	f.login("alice", laptop)
	entries := f.countAudit()
	_, err = f.DisableTOTP(t.Context(), service.AsUser(admin.ID), a.user.ID)
	must(t, err)
	if f.countAudit() != entries {
		t.Error("it was recorded again")
	}
	// The way out for the last superadmin.
	_, err = f.DisableTOTP(t.Context(), commandLine, root.user.ID)
	must(t, err)
	f.login("root", laptop)
}

// A secret that was copied to another user is of no use there.
func TestSecretsAreBoundToTheirUser(t *testing.T) {
	t.Parallel()
	f := newTOTPFixture(t)
	a, b := f.protect(f.add("alice", authz.User)), f.protect(f.add("bob", authz.User))
	f.exec(`UPDATE totp_secrets SET encrypted_secret = (SELECT encrypted_secret FROM totp_secrets WHERE user_id = $1)
		WHERE user_id = $2`, b.user.ID, a.user.ID)
	_, err := f.start("alice", b.next())
	wantError(t, "with another's secret", err, secret.ErrDamaged)
}
