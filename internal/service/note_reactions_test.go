package service_test

import (
	"net/http"
	"strings"
	"testing"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func whoReacted(page service.Page[misskey.NoteReaction]) string {
	var names []string
	for _, r := range page.Items {
		names = append(names, r.User.Username+" "+r.Type)
	}
	return strings.Join(names, ", ")
}

func TestReadReactions(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	by := []misskeytest.FakeReaction{
		{By: "uma", Reaction: "👍"}, {By: "vic", Host: "far.example", Reaction: ":cat@far.example:"}, {By: "uma", Reaction: ":cat@.:"}, {By: "wes", Reaction: "👍"},
	}
	ids := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "x", Reactions: map[string]int{"👍": 5, ":cat@.:": 1, ":cat@far.example:": 1}, ReactedBy: by},
		misskeytest.FakeNote{By: "uma", RenoteID: "n00001"},
		misskeytest.FakeNote{By: "uma", Text: "secret", OnlyFor: "somebody", Reactions: map[string]int{"👍": 1}, ReactedBy: by[:1]},
	)
	note, renote, hidden := ids[0], ids[1], ids[2]
	read := func(reaction, after string, limit int) service.Page[misskey.NoteReaction] {
		t.Helper()
		page, err := f.ReadReactions(t.Context(), actor, c.ID, note, reaction, service.PageRequest{After: after, Limit: limit})
		must(t, err)
		return page
	}
	for reaction, want := range map[string]string{
		"": "uma 👍, vic :cat@far.example:, uma :cat@.:, wes 👍", "👍": "uma 👍, wes 👍", ":cat@.:": "uma :cat@.:", "🎉": "",
	} {
		page := read(reaction, "", 30)
		if got := whoReacted(page); got != want || page.Next != "" || page.Items == nil {
			t.Errorf("%q: got %q, next %q, want %q", reaction, got, page.Next, want)
		}
	}
	first := read("", "", 3)
	if got := whoReacted(read("", first.Next, 3)); len(first.Items) != 3 || got != "wes 👍" {
		t.Errorf("got %q after %d", got, len(first.Items))
	}

	for id, want := range map[string]string{note: "uma 👍, wes 👍", renote: "uma 👍, wes 👍"} {
		found, err := f.ReadNoteReactions(t.Context(), actor, c.ID, id, "👍", service.PageRequest{Limit: 30})
		must(t, err)
		if got := whoReacted(found.Users); got != want || found.Note.ID != note || api.NewNote(found.Note).Reactions[0].Count != 5 {
			t.Errorf("%s: got %q of %+v", id, got, found.Note)
		}
	}
	// Whatever the server tells, nothing of a note that one may not see.
	found, err := f.ReadNoteReactions(t.Context(), actor, c.ID, hidden, "", service.PageRequest{Limit: 30})
	if err == nil && (len(found.Users.Items) != 0 || found.Note.Text != nil) {
		t.Errorf("got %+v", found)
	}

	f.server.Calls()
	for _, reaction := range []string{"a\nb", "\xff", strings.Repeat("a", 600)} {
		_, err := f.ReadReactions(t.Context(), actor, c.ID, note, reaction, service.PageRequest{Limit: 30})
		wantInputError(t, reaction, err, "reaction", "")
	}
	_, err = f.ReadReactions(t.Context(), actor, c.ID, "a/b", "", service.PageRequest{Limit: 30})
	wantInputError(t, "no id", err, "note", "")
	_, err = f.ReadReactions(t.Context(), service.AsUser(f.add("mallory", authz.User).ID), c.ID, note, "", service.PageRequest{Limit: 30})
	wantError(t, "somebody else's account", err, service.ErrNotFound)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
	_, err = f.ReadNoteReactions(t.Context(), actor, c.ID, "n99999", "", service.PageRequest{Limit: 30})
	wantError(t, "gone", err, misskey.ErrNotFound)
	f.server.Fail("notes/reactions", misskeytest.FakeFailure{Status: http.StatusForbidden, Code: "ACCESS_DENIED"})
	if _, err = f.ReadNoteReactions(t.Context(), actor, c.ID, note, "", service.PageRequest{Limit: 30}); err == nil {
		t.Error("no error")
	}
}

func TestReadFavourites(t *testing.T) {
	t.Parallel()
	f := newReading(t)
	var names []string
	for i := range 45 {
		names = append(names, "u"+string(rune('a'+i/26))+string(rune('a'+i%26)))
	}
	id := f.mastodon.AddStatuses(status{By: "bob", HTML: "x", FavouritedBy: names})[0]
	read := func(reaction, after string) service.Page[misskey.NoteReaction] {
		t.Helper()
		page, err := f.ReadReactions(t.Context(), f.owner, f.c.ID, id, reaction, service.PageRequest{After: after, Limit: 30})
		must(t, err)
		return page
	}
	first := read("\u2764", "")
	rest := read("", first.Next)
	if len(first.Items) != 30 || len(rest.Items) != 15 || rest.Next != "" || first.Items[0].User.Username != "uaa" || first.Items[0].Type != "\u2764" || rest.Items[14].User.Username != "ubs" {
		t.Errorf("got %s; %s, next %q", whoReacted(first), whoReacted(rest), rest.Next)
	}
	if page := read("👍", ""); len(page.Items) != 0 || page.Items == nil {
		t.Errorf("got %+v", page)
	}
}
