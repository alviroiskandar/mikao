package main

import (
	"bytes"
	"regexp"
	"testing"

	"mikao/internal/config"
	"mikao/internal/dbtest"
)

// useDatabase makes the commands of the test use the database.
func useDatabase(t *testing.T, cfg config.Database) {
	t.Helper()
	t.Setenv("MIKAO_DATABASE_URL", cfg.URL)
	t.Setenv("MIKAO_DATABASE_PASSWORD", cfg.Password.Reveal())
}

func TestMigrate(t *testing.T) {
	useDatabase(t, dbtest.Empty(t, ""))
	for _, want := range []string{
		`^(applied \d+_\w+\.sql\n)+the database schema is up to date\n$`,
		`^the database schema is up to date\n$`,
	} {
		var out bytes.Buffer
		cmd := rootCommand()
		cmd.SetOut(&out)
		cmd.SetArgs([]string{"migrate"})
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(want).MatchString(out.String()) {
			t.Errorf("got %q, want a match of %q", out.String(), want)
		}
	}
}
