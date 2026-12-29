package service_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func addresses(users []misskey.User) string {
	var names []string
	for _, u := range users {
		names = append(names, strings.TrimSuffix(u.Username+"@"+u.Host, "@"))
	}
	return strings.Join(names, " ")
}

func TestSuggestUsers(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.AddUsers(
		misskeytest.FakeUser{Username: "bob"}, misskeytest.FakeUser{Username: "Bobby", Host: "far.example"},
		misskeytest.FakeUser{Username: "boris", Host: c.Host[:3] + ".example"}, misskeytest.FakeUser{Username: "eve"},
	)
	want := func(text, names string) {
		t.Helper()
		got, err := f.SuggestUsers(t.Context(), actor, c.ID, text)
		if err != nil || got == nil || addresses(got) != names {
			t.Errorf("%s: got %q, %v, want %q", text, addresses(got), err, names)
		}
	}
	want("@bob", "bob Bobby@far.example")
	want("BOB", "bob Bobby@far.example")
	want("@bob@", "bob Bobby@far.example")
	want("@bob@f", "Bobby@far.example")
	want("@bob@"+c.Host, "bob")
	want("@bo@"+c.Host[:2], "bob boris@"+c.Host[:3]+".example")
	want("@nobody", "")
	for i := range 20 {
		f.server.AddUsers(misskeytest.FakeUser{Username: "many" + string(rune('a'+i))})
	}
	got, err := f.SuggestUsers(t.Context(), actor, c.ID, "many")
	if must(t, err); len(got) != 8 {
		t.Errorf("got %d", len(got))
	}

	f.server.Calls()
	for _, text := range []string{"", "@", "@@", "bob smith", "@bob@a b", "/", "@.", strings.Repeat("a", 500)} {
		_, err := f.SuggestUsers(t.Context(), actor, c.ID, text)
		wantInputError(t, text, err, "name", "")
	}
	_, err = f.SuggestUsers(t.Context(), service.AsUser(f.add("mallory", authz.User).ID), c.ID, "bob")
	wantError(t, "somebody else's account", err, service.ErrNotFound)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
	f.server.Fail("users/search-by-username-and-host", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	_, err = f.SuggestUsers(t.Context(), actor, c.ID, "bob")
	wantError(t, "no answer", err, misskey.ErrUnavailable)
}

func TestSuggestUsersOfMastodon(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	f.mastodon.AddUsers(
		mastodontest.FakeUser{Acct: "bob"}, mastodontest.FakeUser{Acct: "bobby@far.example"},
		mastodontest.FakeUser{Acct: "bobo@far.example", Unknown: true},
	)
	for text, want := range map[string]string{"@bob": "bob bobby@far.example", "@bobby@fa": "bobby@far.example", "@bob@" + f.c.Host: "bob", "@bob@x": ""} {
		got, err := f.SuggestUsers(t.Context(), f.owner, f.c.ID, text)
		if names := strings.Fields(addresses(got)); err != nil || !slices.Equal(slices.Sorted(slices.Values(names)), strings.Fields(want)) {
			t.Errorf("%s: got %q, %v, want %q", text, names, err, want)
		}
	}
}
