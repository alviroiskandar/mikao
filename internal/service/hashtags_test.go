package service_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"mikao/internal/api"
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

func TestReadHashtag(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	id := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "first #Cats"}, misskeytest.FakeNote{By: "uma", Text: "#dogs"},
		misskeytest.FakeNote{By: "uma", Text: "secret #cats", OnlyFor: "bo"}, misskeytest.FakeNote{By: "uma", Text: "#cats last"},
	)
	f.server.Calls()
	read := func(name string, r service.NotesRequest) []string {
		t.Helper()
		page, err := f.ReadHashtag(t.Context(), actor, c.ID, name, r)
		must(t, err)
		return noteIDs(page.Notes)
	}
	for _, step := range []struct {
		name string
		r    service.NotesRequest
		want []string
	}{
		{"cats", service.NotesRequest{}, []string{id[3], id[0]}},
		{"#cats", service.NotesRequest{Until: id[3]}, []string{id[0]}},
		{"cats", service.NotesRequest{Since: id[0]}, []string{id[3]}},
		{"birds", service.NotesRequest{}, nil},
	} {
		if got := read(step.name, step.r); !slices.Equal(got, step.want) {
			t.Errorf("%s with %+v: got %v, want %v", step.name, step.r, got, step.want)
		}
	}
	// Misskey would refuse this one.
	f.server.Calls()
	if got := read(strings.Repeat("猫", misskey.MaxHashtag+1), service.NotesRequest{}); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	for _, odd := range []string{"", "#", "##a", "a b", "a\u202eb", "\xff", strings.Repeat("a", 2000)} {
		var input *service.InputError
		if _, err := f.ReadHashtag(t.Context(), actor, c.ID, odd, service.NotesRequest{}); !errors.As(err, &input) || input.Field != "hashtag" {
			t.Errorf("%q: got %v", odd, err)
		}
	}
	_, err := f.ReadHashtag(t.Context(), service.AsUser(f.add("mallory", authz.User).ID), c.ID, "cats", service.NotesRequest{})
	wantError(t, "somebody else's account", err, service.ErrNotFound)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestReadHashtagOfMastodon(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	read := func(name string) ([]string, error) {
		page, err := f.ReadHashtag(t.Context(), f.owner, f.c.ID, name, service.NotesRequest{})
		return ids(api.NewNotePage(page).Items), err
	}
	hidden := map[string]any{"filtered": mastodontest.Filtered("No", "hide", "public")}
	id := f.mastodon.AddStatuses(
		status{By: "bob", HTML: "<p>#猫</p>"}, status{By: "bob", HTML: "<p>none</p>"}, status{By: "bob", HTML: "<p>#猫</p>", More: hidden},
	)
	got, err := read("猫")
	if must(t, err); !slices.Equal(got, id[:1]) {
		t.Errorf("got %v, want %v", got, id[:1])
	}
	got, err = read("unused")
	if must(t, err); len(got) != 0 {
		t.Errorf("got %v", got)
	}

	// The public timelines have a setting of their own.
	f = newReading(t)
	f.mastodon.SetFeeds("disabled", "disabled")
	_, err = read("猫")
	must(t, err)
	f = newReading(t)
	f.mastodon.SetTagFeeds("disabled", "disabled")
	_, err = read("猫")
	wantError(t, "turned off", err, service.ErrTimelineOff)
}
