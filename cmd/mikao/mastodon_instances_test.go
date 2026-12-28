//go:build mastodon

package main

import (
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/service"
)

func TestMastodonOnTheCommandLine(t *testing.T) {
	in := mastodontest.Instances(t)[0]
	c := newCLI(t)
	t.Setenv("MIKAO_DEV_MISSKEY_HOSTS", strings.TrimPrefix(in.URL, "https://"))
	c.add("alice", authz.User)
	out, _ := approving(t, exitOK, func(page string) string {
		shown, err := in.Approve(t.Context(), "bob", page)
		if err != nil {
			t.Error(err)
			return "none"
		}
		return shown.Query().Get("code")
	}, "account", "add", in.URL, "--owner", "alice", "--json")
	made := decode[api.Connection](t, out)
	if made.Username != "bob" || made.State != service.StateActive {
		t.Errorf("got %+v", made)
	}
	out, _ = c.run(exitOK, "", "account", "remove", made.Account, "--yes", "--json")
	if !*decode[accountOutput](t, out).KeyRevoked {
		t.Errorf("got %s", out)
	}
}
