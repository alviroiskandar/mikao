package main

import (
	"errors"
	"os/user"
	"strings"
	"testing"
)

func TestOSUser(t *testing.T) {
	lookup := func(uid string) (*user.User, error) {
		switch uid {
		case "0":
			return &user.User{Username: "root"}, nil
		case "7":
			return &user.User{Username: "bell\a"}, nil
		}
		return nil, errors.New("open /etc/passwd: no such file or directory")
	}
	for _, test := range []struct {
		uid            int
		operator, sudo string
		want           string // empty for an error
	}{
		{0, "", "", "root"},
		{1000, "", "", "uid 1000"},
		{7, "", "", "uid 7"},
		{0, "", "alice", "root (alice)"},
		{0, "", "root", "root"},
		{0, "", `CORP\John Doe`, `root (CORP\John Doe)`},
		{1000, "", "alice", "uid 1000 (alice)"},
		{1000, "bob", "", "uid 1000 (bob)"},
		{0, "bob", "alice", "root (bob)"},
		{0, "bob\n", "", ""},
		{0, " ", "", ""},
		{0, "\xff", "", ""},
		{0, "", "\x1b[2J", ""},
		{0, strings.Repeat("é", 64), "", "root (" + strings.Repeat("é", 64) + ")"},
		{0, strings.Repeat("é", 65), "", ""},
	} {
		// USER and the like are up to whoever calls, and not asked.
		env := map[string]string{
			"MIKAO_OPERATOR": test.operator, "SUDO_USER": test.sudo, "USER": "mallory", "LOGNAME": "mallory",
		}
		got, err := osUser(test.uid, lookup, func(name string) string { return env[name] })
		if got != test.want || (err != nil) != (test.want == "") {
			t.Errorf("%+v: got %q, %v", test, got, err)
		}
	}
}
