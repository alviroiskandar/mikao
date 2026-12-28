package mastodontest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func TestCredentialsAreReadableByTheirOwnerOnly(t *testing.T) {
	directory := t.TempDir()
	if _, err := Load(directory); err == nil {
		t.Error("loaded without a password")
	}
	if err := os.WriteFile(filepath.Join(directory, passwordFile), []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(directory)
	if err != nil || c.Password != "secret" || len(c.Instances) != 0 {
		t.Fatalf("no credentials yet: got %+v, %v", c, err)
	}

	in := c.NewInstance("one", "https://one.example")
	in.Users = []Account{{ID: "1", Username: "alice", Token: "token"}}
	c.Instances = append(c.Instances, in)
	path := filepath.Join(directory, credentialsFile)
	// The mode must not come from the file being replaced.
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(directory); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("got mode %v, want 0600", info.Mode())
	}
	got, err := Load(directory)
	if err != nil || len(got.Instances) != 1 || got.Instances[0].password != "secret" || got.Instances[0].Users[0] != in.Users[0] {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestFindForm(t *testing.T) {
	const (
		language = `<form action="/language"><input name="locale" value="en"></form>`
		signIn   = `<form action="/in"><input name="authenticity_token" value="a&amp;b"><input name="user[email]"><input name="user[password]"></form>`
		deny     = `<form action="/deny"><input name="_method" value="delete"><input name="client_id" value="x"></form>`
		approve  = `<form action="/ok"><input value="x" name="client_id"><button name="button">Yes</button></form>`
		change   = `<form action="/edit"><input name="user[password]"><input name="user[current_password]"></form>`
	)
	for page, want := range map[string]string{
		language + signIn: "/in",
		deny + approve:    "/ok",
		deny + change:     "",
	} {
		n, err := html.Parse(strings.NewReader(page))
		if err != nil {
			t.Fatal(err)
		}
		action, fields := findForm(n)
		if action != want || (fields == nil) != (want == "") {
			t.Errorf("got %q, %v, want %q", action, fields, want)
		}
		if want == "/in" && fields.Get("authenticity_token") != "a&b" {
			t.Errorf("got %v", fields)
		}
	}
}
