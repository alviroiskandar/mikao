package main

import (
	"net/netip"
	"os"
	"strings"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
	"mikao/internal/totp"
)

// protect turns the second login step of a user on, as the user would in the
// web interface. It returns what must stay secret.
func (c *cli) protect(user service.User) (shared totp.Secret, recovery []config.Secret) {
	c.t.Helper()
	svc := service.New(c.pool, password.New(password.Params{Memory: 64, Time: 1, Threads: 1}, 1),
		service.WithMisskey(nil, secret.NewKeyring(os.Getenv("MIKAO_KEY_FILE"))))
	actor, good := service.AsUser(user.ID), config.NewSecret(goodPassword)
	setup, err := svc.BeginTOTP(c.t.Context(), actor, good, "mikao.example")
	if err != nil {
		c.t.Fatal(err)
	}
	shared, err = totp.ParseSecret(setup.Secret.Reveal())
	if err != nil {
		c.t.Fatal(err)
	}
	code := config.NewSecret(shared.Code(totp.Step(time.Now())))
	_, recovery, err = svc.EnableTOTP(c.t.Context(), actor, good, setup.Secret, code, service.Client{Address: netip.MustParseAddr("127.0.0.1")}, config.Secret{})
	if err != nil {
		c.t.Fatal(err)
	}
	return shared, recovery
}

func TestUserDisableTOTP(t *testing.T) {
	c := newCLI(t)
	// The last superadmin, who has no other way out.
	c.protect(c.add("root", authz.Superadmin))
	show := func(args ...string) api.User {
		t.Helper()
		out, _ := c.run(exitOK, "", append([]string{"user", "--json"}, args...)...)
		return decode[api.User](t, out)
	}
	if !show("show", "root").TOTP {
		t.Error("show says that it is off")
	}
	out, _ := c.run(exitOK, "", "user", "list")
	if !strings.Contains(out, "  enabled  on    ") {
		t.Errorf("got\n%s", out)
	}
	// It does not come with a new password.
	c.run(exitOK, "another long enough password", "user", "reset-password", "root")
	if !show("show", "root").TOTP {
		t.Error("reset-password has turned it off")
	}
	for range 2 {
		if show("disable-totp", "root").TOTP {
			t.Error("it is still on")
		}
	}
	out, _ = c.run(exitOK, "", "audit", "list", "--json")
	if n := strings.Count(out, `"user.disable_totp"`); n != 1 {
		t.Errorf("recorded %d times:\n%s", n, out)
	}
	c.run(exitNotFound, "", "user", "disable-totp", "nobody")
}
