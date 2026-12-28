package main

import (
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/dbtest"
)

type userOutput struct {
	api.User
	Password string `json:"password"`
}

func TestBootstrap(t *testing.T) {
	c := newCLI(t)
	out, _ := c.run(exitOK, goodPassword+"\n", "bootstrap", "Root")
	want := `^Name: +Root\nRole: +superadmin\nState: +enabled\nTOTP: +off\nCreated: +\S+ \S+ \S+\nID: +\S{36}\n$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got %q", out)
	}
	if !c.login("root", goodPassword) {
		t.Error("the password does not work")
	}
	_, errOut := c.run(exitRefused, goodPassword, "bootstrap", "other")
	if !strings.Contains(errOut, "there is a superadmin already") || !strings.Contains(errOut, "user create") {
		t.Errorf("a second time: got %q", errOut)
	}
}

func TestBootstrapNeedsTheSchema(t *testing.T) {
	useDatabase(t, dbtest.Empty(t, ""))
	_, errOut := runCommand(t, exitFailure, goodPassword, "bootstrap", "root")
	if !strings.Contains(errOut, `run "mikao migrate"`) {
		t.Errorf("got %q", errOut)
	}
}

func TestUserCreate(t *testing.T) {
	c := newCLI(t)
	for _, test := range []struct {
		name string
		args []string
		role authz.Role
	}{
		{"alice", nil, authz.User},
		{"bob", []string{"--role", "admin"}, authz.Admin},
	} {
		args := append([]string{"user", "create", test.name, "--json"}, test.args...)
		out, _ := c.run(exitOK, goodPassword+"\r\n", args...)
		got := decode[userOutput](t, out)
		if got.Name != test.name || got.Role != test.role || got.Disabled || got.Password != "" {
			t.Errorf("got %+v", got)
		}
		if strings.Contains(out, "password") {
			t.Errorf("mentions a password: %s", out)
		}
		if !c.login(test.name, goodPassword) {
			t.Errorf("%s cannot log in", test.name)
		}
	}
}

func TestGeneratedPassword(t *testing.T) {
	c := newCLI(t)
	out, _ := c.run(exitOK, "", "user", "create", "alice", "--generate-password", "--json")
	first := decode[userOutput](t, out).Password
	if !c.login("alice", first) {
		t.Errorf("%q does not work", first)
	}
	out, _ = c.run(exitOK, "", "user", "reset-password", "alice", "--generate-password")
	found := regexp.MustCompile(`(?m)^Password: +(\S+)$`).FindStringSubmatch(out)
	if found == nil {
		t.Fatalf("no password in %q", out)
	}
	if found[1] == first || !c.login("alice", found[1]) || c.login("alice", first) {
		t.Errorf("%q did not replace %q", found[1], first)
	}
	out, _ = c.run(exitOK, "", "audit", "list", "--json")
	if strings.Contains(out, first) || strings.Contains(out, found[1]) {
		t.Errorf("the audit log shows a password: %s", out)
	}
}

func TestUserChanges(t *testing.T) {
	c := newCLI(t)
	alice := c.add("alice", authz.User)
	change := func(args ...string) api.User {
		t.Helper()
		out, _ := c.run(exitOK, "", append([]string{"user", "--json"}, args...)...)
		return decode[api.User](t, out)
	}
	want := api.NewUser(alice)
	check := func(got api.User) {
		t.Helper()
		if got != want {
			t.Errorf("got %+v, want %+v", got, want)
		}
	}
	check(change("show", "ALICE"))
	check(change("show", alice.ID.String()))
	want.Name = "alicia"
	check(change("rename", "alice", "alicia"))
	want.Disabled = true
	check(change("disable", "alicia"))
	check(change("disable", alice.ID.String()))
	want.Disabled = false
	check(change("enable", "alicia"))
	want.Role = authz.Admin
	check(change("set-role", "alicia", "admin"))
	check(change("show", "alicia"))

	const other = "another long enough password"
	out, _ := c.run(exitOK, other, "user", "reset-password", "alicia")
	if strings.Contains(out, "assword") || !c.login("alicia", other) {
		t.Errorf("reset-password: got %q", out)
	}
	check(change("delete", "alicia", "--yes"))
	c.run(exitNotFound, "", "user", "show", "alicia")
}

// A name can be 32 hexadecimal digits, which is also a way to write an
// id.
func TestNameThatLooksLikeAnID(t *testing.T) {
	c := newCLI(t)
	alice := c.add("alice", authz.User)
	name := strings.ReplaceAll(alice.ID.String(), "-", "")
	c.run(exitNotFound, "", "user", "show", name)
	impostor := c.add(name, authz.User)
	out, _ := c.run(exitOK, "", "user", "show", name, "--json")
	if got := decode[api.User](t, out); got.ID != impostor.ID.String() {
		t.Errorf("got %+v", got)
	}
}

func TestUserList(t *testing.T) {
	c := newCLI(t)
	out, _ := c.run(exitOK, "", "user", "list", "--json")
	if got := decode[api.Page[api.User]](t, out); got.Items == nil || len(got.Items) != 0 || got.Next != nil {
		t.Errorf("no users: got %s", out)
	}
	for name, role := range map[string]authz.Role{"carl": authz.User, "bea": authz.Admin, "Al": authz.Superadmin} {
		c.add(name, role)
	}
	c.run(exitOK, "", "user", "disable", "bea")

	out, errOut := c.run(exitOK, "", "user", "list", "--limit", "2")
	want := `^NAME  ROLE        STATE     TOTP  CREATED +ID\n` +
		`Al    superadmin  enabled   off   .*\nbea   admin       disabled  off   .*\n$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	if !strings.Contains(errOut, "--after bea\n") {
		t.Errorf("no word of the next page: %q", errOut)
	}
	out, errOut = c.run(exitOK, "", "user", "list", "--limit", "2", "--after", "bea")
	if strings.Count(out, "\n") != 2 || !strings.Contains(out, "\ncarl ") || errOut != "" {
		t.Errorf("the last page: got %q and %q", out, errOut)
	}
	out, errOut = c.run(exitOK, "", "user", "list", "--limit", "2", "--json")
	if got := decode[api.Page[api.User]](t, out); len(got.Items) != 2 || got.Next == nil || *got.Next != "bea" || errOut != "" {
		t.Errorf("JSON: got %s and %q", out, errOut)
	}
}

// Each kind of failure has its exit code and changes nothing.
func TestUserFailures(t *testing.T) {
	c := newCLI(t)
	root := c.add("root", authz.Superadmin)
	c.add("alice", authz.User)
	state := func() (n int) {
		if err := c.pool.QueryRow(t.Context(), "SELECT count(*) FROM audit_log").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := state()
	for _, test := range []struct {
		code  int
		says  string
		stdin string
		args  string
	}{
		{exitUsage, "unknown flag", "", "user list --bogus"},
		{exitUsage, `unknown command "lst"`, "", "user lst"},
		{exitUsage, `unknown command "usr"`, "", "usr"},
		{exitUsage, "needs a command", "", "user"},
		{exitUsage, "needs a command", "", "audit"},
		{exitUsage, "accepts 1 arg", goodPassword, "user create"},
		{exitUsage, "accepts 1 arg", goodPassword, "bootstrap root " + goodPassword},
		{exitUsage, "invalid argument", "", "user list --limit many"},
		{exitUsage, "limit must be", "", "user list --limit 201"},
		{exitUsage, "after does not", "", "user list --after !"},
		{exitUsage, "after does not", "", "audit list --after x"},
		{exitUsage, `"king" is no role`, goodPassword, "user create bob --role king"},
		{exitUsage, `"king" is no role`, "", "user set-role alice king"},
		{exitUsage, "name must have", goodPassword, "user create bob!"},
		{exitUsage, "password must have at least", "short", "user create bob"},
		{exitUsage, "password must have at most", strings.Repeat("x", 1025), "user create bob"},
		{exitUsage, "too long", strings.Repeat("x", maxInputBytes+1), "user create bob"},
		{exitUsage, "standard input is empty", "", "user create bob"},
		{exitUsage, "standard input is empty", "\n", "user reset-password alice"},
		{exitUsage, "more than one line", goodPassword + "\n" + goodPassword + "\n", "user create bob"},
		{exitUsage, "--yes", "y\n", "user delete alice"},
		{exitNotFound, `user "bob": not found`, "", "user show bob"},
		{exitNotFound, "not found", "", "user show 0198c5a0-0000-7000-8000-000000000001"},
		{exitNotFound, "not found", "", "user delete bob --yes"},
		{exitNotFound, "not found", goodPassword, "user reset-password bob"},
		{exitRefused, "the name is taken", goodPassword, "user create ALICE"},
		{exitRefused, "the name is taken", "", "user rename alice root"},
		{exitRefused, "last enabled superadmin", "", "user disable root"},
		{exitRefused, "last enabled superadmin", "", "user set-role root user"},
		{exitRefused, "last enabled superadmin", "", "user delete --yes " + root.ID.String()},
	} {
		args := strings.Fields(test.args)
		if _, errOut := c.run(test.code, test.stdin, args...); !strings.Contains(errOut, test.says) {
			t.Errorf("%s: got %q, want %q", test.args, errOut, test.says)
		}
	}
	if after := state(); after != before {
		t.Errorf("%d changes were made", after-before)
	}
}

func TestUnreachableDatabase(t *testing.T) {
	t.Setenv("MIKAO_DATABASE_URL", "postgres://127.0.0.1:1/mikao")
	runCommand(t, exitFailure, "", "user", "list")
	t.Setenv("MIKAO_DATABASE_URL", "")
	runCommand(t, exitFailure, "", "user", "list")
}
