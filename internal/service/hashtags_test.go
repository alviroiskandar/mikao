package service_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

func tagsOf(list []misskey.Hashtag) string {
	var names []string
	for _, tag := range list {
		names = append(names, fmt.Sprint(tag.Name, " ", tag.Users))
	}
	return strings.Join(names, ", ")
}

func TestPopularHashtags(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	_, err := f.PopularHashtags(t.Context(), service.AsUser(f.add("mallory", authz.User).ID), c.ID)
	wantError(t, "somebody else's account", err, service.ErrNotFound)

	f.server.Fail("hashtags/trend", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	_, err = f.PopularHashtags(t.Context(), actor, c.ID)
	wantError(t, "no answer", err, misskey.ErrUnavailable)
	f.server.Fail("hashtags/trend", misskeytest.FakeFailure{})

	var tags []misskeytest.FakeHashtag
	for _, odd := range []string{"", "a b", "a\u202eb", "#a", strings.Repeat("a", 2000)} {
		tags = append(tags, misskeytest.FakeHashtag{Tag: odd, UsersCount: 9})
	}
	f.server.SetHashtags(append(tags, misskeytest.FakeHashtag{Tag: "猫", UsersCount: 7}, misskeytest.FakeHashtag{Tag: "misskey", UsersCount: -1})...)
	f.server.Calls()
	for range 2 {
		got, err := f.PopularHashtags(t.Context(), actor, c.ID)
		if must(t, err); tagsOf(got) != "猫 7, misskey 0" {
			t.Errorf("got %q", tagsOf(got))
		}
	}
	if calls := f.server.Calls(); len(calls) != 1 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestPopularHashtagsOfMastodon(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	got, err := f.PopularHashtags(t.Context(), f.owner, f.c.ID)
	if must(t, err); len(got) != 0 || got == nil {
		t.Errorf("got %v", got)
	}
	f = newReading(t)
	f.mastodon.SetTags(
		mastodontest.FakeTag{Name: "caturday", Accounts: []string{"12", "30", "500"}},
		mastodontest.FakeTag{Name: "new", Accounts: []string{"3"}},
		mastodontest.FakeTag{Name: "odd", Accounts: []string{"x", "-4"}},
		mastodontest.FakeTag{Name: "none"},
	)
	got, err = f.PopularHashtags(t.Context(), f.owner, f.c.ID)
	if must(t, err); tagsOf(got) != "caturday 42, new 3, odd 0, none 0" {
		t.Errorf("got %q", tagsOf(got))
	}
}
