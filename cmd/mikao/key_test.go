package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/secret"
)

type keyOutput struct {
	ID string `json:"id"`
}

// Making the file needs neither the database nor its settings.
func TestKeyCreate(t *testing.T) {
	t.Setenv("MIKAO_DATABASE_URL", "")
	path := filepath.Join(t.TempDir(), "new.key")
	t.Setenv("MIKAO_KEY_FILE", path)
	out, _ := runCommand(t, exitOK, "", "key", "create", "--json")
	id := decode[keyOutput](t, out).ID
	if ids, err := secret.NewKeyring(path).KeyIDs(); err != nil || len(ids) != 1 || ids[0] != id {
		t.Errorf("got %v, %v, want %s", ids, err, id)
	}
	runCommand(t, exitRefused, "", "key", "create")
	out, _ = runCommand(t, exitOK, "", "key", "create", "--if-missing", "--json")
	if got := decode[keyOutput](t, out).ID; got != id {
		t.Errorf("got %s, want %s", got, id)
	}
	if err := os.Chmod(path, 0o604); err != nil {
		t.Fatal(err)
	}
	runCommand(t, exitFailure, "", "key", "create", "--if-missing")
	t.Setenv("MIKAO_KEY_FILE", "")
	runCommand(t, exitFailure, "", "key", "create")
	runCommand(t, exitFailure, "", "key", "add")
}

func TestKeyRotation(t *testing.T) {
	c := newAccountCLI(t)
	connection, _ := c.connect("alice", c.server, "ali")
	list := func(args ...string) []api.EncryptionKey {
		t.Helper()
		out, _ := c.run(exitOK, "", append([]string{"key", "--json"}, args...)...)
		return decode[api.Page[api.EncryptionKey]](t, out).Items
	}
	old := list("list")[0]
	if !old.Current || !old.InFile || old.Connections != 1 {
		t.Errorf("got %+v", old)
	}
	out, errOut := c.run(exitOK, "", "key", "add", "--json")
	current := decode[keyOutput](t, out).ID
	if !strings.Contains(errOut, "mikao key rotate") {
		t.Errorf("got %q", errOut)
	}
	out, _ = c.run(exitOK, "", "key", "list")
	want := `^ID +STATE +CONNECTIONS +TOTP USERS +APPLICATIONS\n` + current + `  current  0 +0 +0\n` + old.ID + `  in use   1 +0 +0\n$`
	if !regexp.MustCompile(want).MatchString(out) {
		t.Errorf("got\n%s", out)
	}
	out, errOut = c.run(exitOK, "", "key", "rotate")
	want = current + `  current  1 +0 +0\n` + old.ID + `  unused   0 +0 +0\n$`
	if !regexp.MustCompile(want).MatchString(out) || !strings.Contains(errOut, old.ID+" is no longer used") {
		t.Errorf("got\n%s%s", out, errOut)
	}
	c.run(exitOK, "", "account", "check", connection.Account)
	c.run(exitRefused, "", "key", "abandon", current, "--yes")
	c.run(exitUsage, "y", "key", "abandon", current)
	c.run(exitNotFound, "", "key", "abandon", "x", "--yes")

	path := os.Getenv("MIKAO_KEY_FILE")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	c.run(exitFailure, "", "key", "list")
	c.run(exitOK, "", "key", "create")
	if _, errOut = c.run(exitFailure, "", "key", "rotate"); !strings.Contains(errOut, "lacks the key "+current) {
		t.Errorf("got %q", errOut)
	}
	out, _ = c.run(exitOK, "", "key", "abandon", current, "--yes")
	if out != "1 connections need a new access token\n" {
		t.Errorf("got %q", out)
	}
	out, _ = c.run(exitOK, "", "account", "show", connection.Account, "--json")
	if got := decode[api.Connection](t, out); got.State != "invalid" {
		t.Errorf("got %+v", got)
	}
}
