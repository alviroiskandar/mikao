package main

import (
	"reflect"
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/service"
)

func TestSettings(t *testing.T) {
	c := newCLI(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", "misskey.localhost:4101")
	out, _ := c.run(exitOK, "", "settings", "list")
	want := "NAME                  VALUE  DEFAULT\n" +
		"new-connections       true   true\n" +
		"allowed-servers       any    any\n" +
		"connections-per-user  20     20\n"
	if out != want {
		t.Errorf("got\n%s", out)
	}

	out, _ = c.run(exitOK, "", "settings", "set", "allowed-servers", "http://misskey.localhost:4101", "B.example.com,a.example.com")
	want = "Name:    allowed-servers\n" +
		"Value:   http://misskey.localhost:4101 https://a.example.com https://b.example.com\n" +
		"Before:  any\n"
	if out != want {
		t.Errorf("got\n%s", out)
	}
	out, _ = c.run(exitOK, "", "settings", "set", "allowed-servers", "c.example.com", "--json")
	change := decode[api.SettingChange](t, out)
	if !reflect.DeepEqual(change.Value, []any{"https://c.example.com"}) ||
		!reflect.DeepEqual(change.Previous, []any{"http://misskey.localhost:4101", "https://a.example.com", "https://b.example.com"}) {
		t.Errorf("got %s", out)
	}

	out, _ = c.run(exitOK, "", "settings", "get", "allowed-servers")
	if !regexp.MustCompile(`^Name: +allowed-servers\nValue: +https://c\.example\.com\nDefault: +any\nAbout: +\S.*\n$`).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	c.run(exitOK, "", "settings", "reset", "allowed-servers")
	out, _ = c.run(exitOK, "", "settings", "list", "--json")
	list := decode[api.Settings](t, out).Items
	if len(list) != 3 || !reflect.DeepEqual(list[1].Value, []any{}) || list[2].Value != 20.0 {
		t.Errorf("got %s", out)
	}
	page, err := c.service.ListAudit(t.Context(), service.AsCommandLine("test"), service.PageRequest{})
	if err != nil || len(page.Items) != 3 || page.Items[0].ActorKind != service.KindCommandLine {
		t.Errorf("got the audit log %+v, %v", page.Items, err)
	}
}

func TestSettingsFailures(t *testing.T) {
	c := newCLI(t)
	c.run(exitOK, "", "settings", "set", "allowed-servers", "a.example.com")
	for _, test := range []struct {
		code int
		says string
		args []string
	}{
		{exitUsage, "needs a command", []string{"settings"}},
		{exitUsage, "requires at least 2 arg", []string{"settings", "set", "allowed-servers"}},
		{exitUsage, `"any" allows every server`, []string{"settings", "set", "allowed-servers", ""}},
		{exitUsage, "not a public host name", []string{"settings", "set", "allowed-servers", "postgres"}},
		// Only exempt hosts may do without HTTPS.
		{exitUsage, "not a public host name", []string{"settings", "set", "allowed-servers", "http://misskey.localhost:4101"}},
		{exitUsage, "true or false", []string{"settings", "set", "new-connections", "no"}},
		{exitUsage, "from 1 to 1000", []string{"settings", "set", "connections-per-user", "0"}},
		{exitNotFound, `setting "hosts": not found`, []string{"settings", "get", "hosts"}},
		{exitNotFound, `setting "hosts": not found`, []string{"settings", "set", "hosts", "x"}},
		{exitNotFound, `setting "hosts": not found`, []string{"settings", "reset", "hosts"}},
	} {
		if _, errOut := c.run(test.code, "", test.args...); !strings.Contains(errOut, test.says) {
			t.Errorf("%q: got %q, want %q", test.args, errOut, test.says)
		}
	}
	if out, _ := c.run(exitOK, "", "settings", "list"); !strings.Contains(out, "https://a.example.com") {
		t.Errorf("something was changed:\n%s", out)
	}
}

func TestUnreadableSetting(t *testing.T) {
	c := newCLI(t)
	if _, err := c.pool.Exec(t.Context(), "INSERT INTO settings (name, value) VALUES ('new-connections', '\x1b')"); err != nil {
		t.Fatal(err)
	}
	_, errOut := c.run(exitFailure, "", "settings", "list")
	if !strings.Contains(errOut, "new-connections") || !strings.Contains(errOut, "mikao settings reset") {
		t.Errorf("got %q", errOut)
	}
	if out, _ := c.run(exitOK, "", "settings", "reset", "new-connections"); !strings.Contains(out, "(not readable)") {
		t.Errorf("got\n%s", out)
	}
	c.run(exitOK, "", "settings", "list")
}
