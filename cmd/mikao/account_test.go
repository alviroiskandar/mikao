package main

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// accountCLI is a cli with two Misskey servers.
type accountCLI struct {
	*cli
	server, other *misskeytest.Fake
}

func newAccountCLI(t *testing.T) *accountCLI {
	t.Helper()
	c := &accountCLI{newCLI(t), misskeytest.NewFake(t), misskeytest.NewFake(t)}
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", c.server.Host+","+c.other.Host)
	return c
}

type accountOutput struct {
	api.Connection
	KeyRevoked    *bool `json:"keyRevoked"`
	OldKeyRevoked *bool `json:"oldKeyRevoked"`
}

// connect connects an account to the user, who may not exist yet.
func (c *accountCLI) connect(owner string, server *misskeytest.Fake, username string) (api.Connection, string) {
	c.t.Helper()
	if _, err := c.service.FindUser(c.t.Context(), service.AsCommandLine("test"), owner); errors.Is(err, service.ErrNotFound) {
		c.add(owner, authz.User)
	}
	key := server.AddKey(username)
	out, _ := c.run(exitOK, key+"\n", "account", "add", server.URL, "--owner", owner, "--json")
	return decode[api.Connection](c.t, out), key
}

func TestAccountAdd(t *testing.T) {
	c := newAccountCLI(t)
	c.add("alice", authz.User)
	key := c.server.Add(misskeytest.FakeKey{ID: "a", Username: "ali", Name: "A\x1bli",
		Permissions: []string{"read:account", "write:notes"}})
	out, _ := c.run(exitOK, key+"\n", "account", "add", c.server.URL, "--owner", "alice")
	want := `^Account: +ali@` + regexp.QuoteMeta(c.server.Host) + `\nName: +A\\u001bli\nOwner: +alice\nState: +active\n` +
		`Lacks: +read:following .*write:votes\nConnected: .*\nChecked: .*\nID: +\S{36}\n$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	out, _ = c.run(exitOK, "", "audit", "list", "--limit", "1", "--json")
	if got := decode[api.Page[api.AuditEntry]](t, out).Items[0]; got.Action != service.ActionConnectionCreate ||
		got.Details["owner"] != "alice" || got.Actor.Kind != service.KindCommandLine {
		t.Errorf("recorded %+v", got)
	}
}

func TestAccountChanges(t *testing.T) {
	c := newAccountCLI(t)
	connection, key := c.connect("alice", c.server, "ali")
	change := func(stdin string, args ...string) accountOutput {
		t.Helper()
		out, _ := c.run(exitOK, stdin, append([]string{"account", "--json"}, args...)...)
		return decode[accountOutput](t, out)
	}
	for _, name := range []string{connection.Account, strings.ToUpper(connection.Account), connection.ID} {
		if got := change("", "show", name); got.ID != connection.ID || got.State != service.StateActive {
			t.Errorf("show %s: got %+v", name, got)
		}
	}
	got := change("", "disable", connection.Account)
	if got.State != service.StateDisabled || got.DisabledBy == nil || *got.DisabledBy != service.PartyAdministrator {
		t.Errorf("disable: got %+v", got)
	}
	if got := change("", "enable", connection.ID); got.State != service.StateActive || got.DisabledBy != nil {
		t.Errorf("enable: got %+v", got)
	}
	c.server.Revoke(key)
	if got := change("", "check", connection.Account); got.State != service.StateInvalid {
		t.Errorf("check: got %+v", got)
	}
	next := c.server.AddKey("ali")
	if got := change(next, "set-key", connection.Account); got.State != service.StateActive || !*got.OldKeyRevoked {
		t.Errorf("set-key: got %+v", got)
	}
	if got := change("", "remove", connection.Account, "--yes"); got.ID != connection.ID || !*got.KeyRevoked || c.server.Works(next) {
		t.Errorf("remove: got %+v", got)
	}
	c.run(exitNotFound, "", "account", "show", connection.ID)
}

func TestAccountOwner(t *testing.T) {
	c := newAccountCLI(t)
	alices, _ := c.connect("alice", c.server, "ali")
	bobs, _ := c.connect("bob", c.server, "ali")
	_, errOut := c.run(exitUsage, "", "account", "show", alices.Account)
	if !strings.Contains(errOut, "--owner") {
		t.Errorf("got %q", errOut)
	}
	out, _ := c.run(exitOK, "", "account", "show", alices.Account, "--owner", "bob", "--json")
	if got := decode[api.Connection](t, out); got.ID != bobs.ID {
		t.Errorf("got %+v", got)
	}
	c.run(exitNotFound, "", "account", "show", alices.ID, "--owner", "bob")
	c.run(exitNotFound, "", "account", "show", alices.Account, "--owner", "carl")

	out, errOut = c.run(exitOK, "", "account", "list", "--limit", "1")
	if !regexp.MustCompile(`^OWNER  ACCOUNT .*\nalice  ali@\S+  active  .*\n$`).MatchString(out) || !strings.Contains(errOut, alices.ID) {
		t.Errorf("got %q and %q", out, errOut)
	}
	out, _ = c.run(exitOK, "", "account", "list", "--owner", "bob", "--json")
	if got := decode[api.Page[api.Connection]](t, out); len(got.Items) != 1 || got.Items[0].ID != bobs.ID {
		t.Errorf("got %+v", got)
	}
}

// What cannot be revoked is told, but it is no failure.
func TestUnrevokedKeys(t *testing.T) {
	c := newAccountCLI(t)
	removed, _ := c.connect("alice", c.server, "one")
	c.connect("alice", c.server, "two")
	c.connect("alice", c.other, "three")
	c.server.SetDown(true)
	out, errOut := c.run(exitOK, "", "account", "remove", removed.Account, "--yes", "--json")
	if got := decode[accountOutput](t, out); *got.KeyRevoked || !strings.Contains(errOut, removed.Account+" may still be valid") {
		t.Errorf("got %+v and %q", got, errOut)
	}
	out, errOut = c.run(exitOK, "", "user", "delete", "alice", "--yes", "--json")
	got := decode[struct {
		api.User
		Unrevoked []string `json:"unrevokedAccounts"`
	}](t, out)
	if want := "two@" + c.server.Host; len(got.Unrevoked) != 1 || got.Unrevoked[0] != want || !strings.Contains(errOut, want) ||
		strings.Contains(errOut, "three") {
		t.Errorf("got %+v and %q", got, errOut)
	}
}

func TestAccountFailures(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	c.server.Calls()
	account, url := connection.Account, c.server.URL
	good := c.server.AddKey("ali")
	for _, test := range []struct {
		code  int
		says  string
		stdin string
		args  string
	}{
		{exitUsage, "needs a command", "", "account"},
		{exitUsage, "accepts 1 arg", good, "account add " + url + " " + good},
		{exitUsage, "--owner", good, "account add " + url},
		{exitUsage, "standard input is empty", "", "account add --owner alice " + url},
		{exitUsage, "login tokens", "0123456789abcdef", "account add --owner alice " + url},
		{exitUsage, "server must use HTTPS", good, "account add --owner alice http://misskey.example.com"},
		{exitUsage, "refused by the server", strings.Repeat("x", 32), "account set-key " + account},
		{exitUsage, "--yes", "y\n", "account remove " + account},
		{exitUsage, "after does not", "", "account list --after x"},
		{exitNotFound, `account "bob@x": not found`, "", "account show bob@x"},
		{exitNotFound, `user "bob": not found`, good, "account add --owner bob " + url},
		{exitRefused, "already connected", good, "account add --owner alice " + url},
		{exitRefused, "another account", c.server.AddKey("bob"), "account set-key " + account},
	} {
		if _, errOut := c.run(test.code, test.stdin, strings.Fields(test.args)...); !strings.Contains(errOut, test.says) {
			t.Errorf("%s: got %q, want %q", test.args, errOut, test.says)
		}
	}
	c.server.SetDown(true)
	c.run(exitFailure, "", "account", "check", account)
	c.run(exitOK, "", "account", "disable", account)
	_, errOut := c.run(exitRefused, "", "account", "check", account)
	if !strings.Contains(errOut, "enable it first") {
		t.Errorf("got %q", errOut)
	}
}

// Where keys cannot be revoked, that is told before one is handed over or
// given up.
func TestKeysThatStay(t *testing.T) {
	c := newAccountCLI(t)
	const stays, unsure = "does not let mikao revoke", "does not say whether"
	add := func(code int, says string) api.Connection {
		t.Helper()
		out, errOut := c.run(code, c.server.AddKey("ali")+"\n", "account", "add", c.server.URL, "--owner", "alice", "--json")
		if (says == "") != (errOut == "") || !strings.Contains(errOut, says) {
			t.Errorf("got %q, want %q", errOut, says)
		}
		if code != exitOK {
			return api.Connection{}
		}
		return decode[api.Connection](t, out)
	}
	c.add("alice", authz.User)
	connection := add(exitOK, "")
	c.run(exitOK, "", "account", "remove", connection.ID, "--yes")

	c.server.Fail("i/revoke-token", misskeytest.FakeFailure{Status: 403})
	connection = add(exitOK, unsure)
	c.run(exitOK, "", "account", "remove", connection.ID, "--yes")

	c.server.Fail("i/revoke-token", misskeytest.FakeFailure{})
	c.server.SetKeysStay(true)
	connection = add(exitOK, stays)
	_, errOut := c.run(exitOK, c.server.AddKey("ali")+"\n", "account", "set-key", connection.ID)
	if !strings.Contains(errOut, stays) || !strings.Contains(errOut, "may still be valid") {
		t.Errorf("set-key: got %q", errOut)
	}

	c.server.SetLacking("emojis")
	_, errOut = c.run(exitRefused, c.server.AddKey("ben")+"\n", "account", "add", c.server.URL, "--owner", "alice")
	if !strings.Contains(errOut, "works with Misskey from 2026.9.0 on, Sharkey from 2025.4.7 on and yojo-art from 1.12.0 on (missing: emojis)") {
		t.Errorf("without what is needed: got %q", errOut)
	}
}
