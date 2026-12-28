package main

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"mikao/internal/config"
	"mikao/internal/misskeytest"
	"mikao/internal/password"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// forms returns how a secret could appear in a text.
func forms(secret string) []string {
	return []string{
		secret,
		hex.EncodeToString([]byte(secret)), // PostgreSQL prints a bytea like this.
		// Without the last characters, which depend on what follows.
		base64.StdEncoding.EncodeToString([]byte(secret))[:len(secret)],
	}
}

// dump returns every row of every table.
func (c *cli) dump() string {
	c.t.Helper()
	rows, err := c.pool.Query(c.t.Context(), "SELECT quote_ident(tablename) FROM pg_tables WHERE schemaname = 'public'")
	if err != nil {
		c.t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			c.t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		c.t.Fatal(err)
	}
	var text strings.Builder
	for _, table := range tables {
		var content string
		err := c.pool.QueryRow(c.t.Context(), "SELECT coalesce(string_agg(t::text, E'\\n'), '') FROM "+table+" AS t").Scan(&content)
		if err != nil {
			c.t.Fatal(err)
		}
		fmt.Fprintf(&text, "%s:\n%s\n", table, content)
	}
	return text.String()
}

// Access tokens appear nowhere: not in what commands print, in errors, in
// the server's log, in the audit log or elsewhere in the database. The
// fake server repeats the token in each of its errors.
func TestAccessTokensStaySecret(t *testing.T) {
	c := newAccountCLI(t)
	var seen strings.Builder
	secrets := map[string]string{}
	run := func(code int, stdin string, args ...string) {
		t.Helper()
		out, errOut := c.run(code, stdin, args...)
		fmt.Fprintf(&seen, "$ mikao %v\n%s%s", args, out, errOut)
	}
	look := func(when string) {
		t.Helper()
		text := seen.String() + c.dump()
		for name, value := range secrets {
			for _, form := range forms(value) {
				if strings.Contains(text, form) {
					t.Errorf("%s, the %s shows as %s in:\n%s", when, name, form, text)
				}
			}
		}
	}

	connection, first := c.connect("alice", c.server, "ali")
	secrets["first token"] = first
	second := c.server.AddKey("ali")
	secrets["second token"] = second
	revoked := c.server.AddKey("ali")
	c.server.Revoke(revoked)
	secrets["revoked token"] = revoked
	weak := c.server.Add(misskeytest.FakeKey{ID: "w", Username: "w"})
	secrets["token without permissions"] = weak
	native := "0123456789abcdef"
	secrets["login token"] = native

	run(exitRefused, second, "account", "add", c.server.URL, "--owner", "alice")
	run(exitUsage, revoked, "account", "add", c.server.URL, "--owner", "alice", "--json")
	run(exitUsage, weak, "account", "add", c.server.URL, "--owner", "alice")
	run(exitUsage, native, "account", "add", c.server.URL, "--owner", "alice")
	run(exitUsage, native, "account", "set-key", connection.Account)
	run(exitOK, "", "account", "list", "--json")
	run(exitOK, "", "account", "check", connection.Account)
	run(exitNotFound, "", "note", "show", "n1", "--account", connection.Account)
	c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "the key is " + first})
	run(exitFailure, "", "timeline", "home", "--account", connection.Account, "--json")
	look("connected")
	run(exitOK, second, "account", "set-key", connection.Account, "--json")
	run(exitOK, "", "key", "add")
	run(exitOK, "", "key", "rotate", "--json")
	look("rotated")
	c.server.SetDown(true)
	run(exitFailure, "", "account", "check", connection.Account)
	c.server.SetDown(false)
	c.server.Revoke(second)
	run(exitOK, "", "account", "check", connection.Account)
	run(exitOK, "", "audit", "list", "--json")

	logged, err := serve(t)
	fmt.Fprintf(&seen, "%s%v\n", logged, err)

	// MiAuth, whose session is as good as the key it gives out.
	guard := misskeytest.Guard(t, c.server)
	keyFile := os.Getenv("MIKAO_KEY_FILE")
	svc := service.New(c.pool, password.New(password.Params{Memory: 64, Time: 1, Threads: 1}, 1),
		service.WithMisskey(guard, secret.NewKeyring(keyFile)))
	alice, err := svc.FindUser(t.Context(), service.AsCommandLine("test"), "alice")
	if err != nil {
		t.Fatal(err)
	}
	page, err := svc.BeginMiAuth(t.Context(), service.AsUser(alice.ID), c.server.URL, "https://mikao.example/")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(page)
	if err != nil {
		t.Fatal(err)
	}
	session := strings.TrimPrefix(u.Path, "/miauth/")
	approved := c.server.AddKey("ali")
	secrets["MiAuth session"], secrets["approved token"] = session, approved
	look("during MiAuth")
	c.server.Approve(session, approved)
	_, err = svc.CompleteMiAuth(context.Background(), service.AsUser(alice.ID), config.NewSecret(session))
	if err == nil {
		t.Error("the account was connected twice")
	}
	fmt.Fprintf(&seen, "%v %+v\n", err, err)

	// The keys that encrypt all this are not in the database either.
	content, err := os.ReadFile(keyFile)
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(content)) {
		if fields := strings.Fields(line); !strings.HasPrefix(line, "#") {
			key, err := base64.StdEncoding.DecodeString(fields[1])
			if err != nil {
				t.Fatal(err)
			}
			secrets["encryption key "+fields[0]] = string(key)
		}
	}
	run(exitOK, "", "account", "remove", connection.Account, "--yes")
	look("in the end")
}

// The test above would find a token.
func TestDumpShowsWhatIsStored(t *testing.T) {
	c := newCLI(t)
	const token = "abcdefghijklmnopqrstuvwxyz012345"
	_, err := c.pool.Exec(t.Context(), `INSERT INTO audit_log (id, actor_kind, actor_name, action, subject_name, details)
		VALUES (gen_random_uuid(), '', '', '', '', jsonb_build_object('a', $1::text, 'b', $1::text::bytea,
			'c', encode($1::text::bytea, 'base64')))`, token)
	if err != nil {
		t.Fatal(err)
	}
	text := c.dump()
	for _, form := range forms(token) {
		if !strings.Contains(text, form) {
			t.Errorf("%s is not found in %s", form, text)
		}
	}
}
