package main

import (
	"encoding/base32"
	"fmt"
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

// The secret of an app and the recovery codes appear nowhere: not in what
// commands print, in the server's log or in the database.
func TestTOTPSecretsStaySecret(t *testing.T) {
	c := newCLI(t)
	shared, recovery := c.protect(c.add("alice", authz.User))
	secrets := []string{string(shared[:]), shared.Text(), strings.ToLower(shared.Text()), base32.HexEncoding.EncodeToString(shared[:])}
	for _, code := range recovery {
		secrets = append(secrets, code.Reveal(), strings.ReplaceAll(code.Reveal(), "-", ""))
	}
	var seen strings.Builder
	run := func(code int, args ...string) {
		t.Helper()
		out, errOut := c.run(code, "", args...)
		fmt.Fprintf(&seen, "$ mikao %v\n%s%s", args, out, errOut)
	}
	look := func() {
		t.Helper()
		text := seen.String() + c.dump()
		for _, secret := range secrets {
			for _, form := range forms(secret) {
				if strings.Contains(text, form) {
					t.Errorf("%q shows as %s in:\n%s", secret, form, text)
				}
			}
		}
	}
	look()
	run(exitOK, "user", "show", "alice", "--json")
	run(exitOK, "user", "list")
	run(exitOK, "key", "add")
	run(exitOK, "key", "rotate", "--json")
	look()

	// The key is lost: mikao does not start, and says why.
	if err := os.Remove(os.Getenv("MIKAO_KEY_FILE")); err != nil {
		t.Fatal(err)
	}
	out, _ := c.run(exitOK, "", "key", "create", "--json")
	created := decode[keyOutput](t, out).ID
	logged, err := serve(t)
	if err == nil || !strings.Contains(err.Error(), "the second login step of 1 users") || !strings.Contains(err.Error(), "mikao key abandon") {
		t.Errorf("got %v", err)
	}
	fmt.Fprintf(&seen, "%s%v\n", logged, err)
	out, _ = c.run(exitOK, "", "key", "list", "--json")
	keys := decode[api.Page[api.EncryptionKey]](t, out).Items
	if len(keys) != 2 || keys[0].ID != created || keys[1].InFile || keys[1].TOTPUsers != 1 {
		t.Fatalf("got %+v", keys)
	}
	out, _ = c.run(exitOK, "", "key", "list")
	if !strings.Contains(out, keys[1].ID+"  missing  0") {
		t.Errorf("got\n%s", out) // restore.sh looks for this.
	}
	out, _ = c.run(exitOK, "", "key", "abandon", "--yes", keys[1].ID)
	if !strings.Contains(out, "1 users need a recovery code to log in") {
		t.Errorf("got %q", out)
	}
	if logged, err := serve(t); err != nil {
		t.Errorf("got %v\n%s", err, logged)
	}
	look()
}
