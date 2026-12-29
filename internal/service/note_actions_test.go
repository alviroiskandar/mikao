package service_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"uuid"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

func TestDeleteOnlyOwnNotes(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	ids := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "theirs"},
		misskeytest.FakeNote{By: "ali", Text: "mine"},
		misskeytest.FakeNote{By: "ali", RenoteID: "n00001"},
		misskeytest.FakeNote{By: "ali", Text: "a quote", RenoteID: "n00001"},
		misskeytest.FakeNote{By: "uma", RenoteID: "n00002"},
	)
	theirs, mine, renote, quote, theirRenote := ids[0], ids[1], ids[2], ids[3], ids[4]
	wantError(t, "somebody else's", f.DeleteNote(t.Context(), actor, c.ID, theirs), service.ErrNotOwnNote)
	wantError(t, "somebody else's renote", f.TakeBackRenote(t.Context(), actor, c.ID, theirRenote), service.ErrNotOwnNote)
	wantInputError(t, "a quote", f.TakeBackRenote(t.Context(), actor, c.ID, quote), "note", "renote")
	wantInputError(t, "no id", f.DeleteNote(t.Context(), actor, c.ID, "a/b"), "note", "")
	if calls := f.server.Calls(); slices.Contains(calls, "notes/delete") {
		t.Errorf("the server was asked %v", calls)
	}
	must(t, f.TakeBackRenote(t.Context(), actor, c.ID, renote))
	must(t, f.DeleteNote(t.Context(), actor, c.ID, mine))
	for id, exists := range map[string]bool{theirs: true, mine: false, renote: false, quote: true, theirRenote: true} {
		_, err := f.ReadThread(t.Context(), actor, c.ID, id, "")
		if (err == nil) != exists {
			t.Errorf("%s: got %v", id, err)
		}
	}
	wantError(t, "gone", f.DeleteNote(t.Context(), actor, c.ID, mine), misskey.ErrNotFound)
	f.server.Fail("notes/delete", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	wantError(t, "no answer", f.DeleteNote(t.Context(), actor, c.ID, quote), misskey.ErrOutcomeUnknown)
}

func TestReactions(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	f.server.SetEmojis(map[string]string{"cat": "https://media.example/cat.png"})
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	ids := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "x", Reactions: map[string]int{"👍": 2}},
		misskeytest.FakeNote{By: "uma", Text: "x", More: map[string]any{"reactionAcceptance": "likeOnly"}},
	)
	want := func(what string, n *misskey.Note, err error, mine string, count int) {
		t.Helper()
		if err != nil || n == nil || n.MyReaction != mine || n.Reactions[mine] != count {
			t.Errorf("%s: got %+v, %v", what, n, err)
		}
	}
	for range 2 { // The second time everything is as wanted already.
		n, err := f.React(t.Context(), actor, c.ID, ids[0], "👍")
		want("react", n, err, "👍", 3)
	}
	n, err := f.React(t.Context(), actor, c.ID, ids[0], ":cat:")
	want("another reaction", n, err, ":cat@.:", 1)
	if n.Reactions["👍"] != 2 || n.ReactionEmojis["cat@."] == "" {
		t.Errorf("got %+v", n)
	}
	n, err = f.React(t.Context(), actor, c.ID, ids[1], "👍")
	want("the server takes a heart", n, err, "\u2764", 1)
	for range 2 {
		n, err = f.Unreact(t.Context(), actor, c.ID, ids[0])
		want("take back", n, err, "", 0)
	}

	// Unicode counts it as a letter.
	_, err = f.React(t.Context(), actor, c.ID, ids[0], "\u2139\ufe0f")
	must(t, err)
	for _, reaction := range []string{"", "a", ":", "::", ":a b:", ":cat@remote.example:", "👍 👍", "good👍", "1"} {
		_, err = f.React(t.Context(), actor, c.ID, ids[0], reaction)
		wantInputError(t, reaction, err, "reaction", "")
	}
	_, err = f.React(t.Context(), actor, c.ID, ids[0], ":dog:")
	wantInputError(t, "unknown emoji", err, "reaction", "no emoji of this server")
	f.server.Fail("notes/reactions/create", misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: "YOU_HAVE_BEEN_BLOCKED"})
	_, err = f.React(t.Context(), actor, c.ID, ids[0], "👍")
	wantError(t, "blocked", err, service.ErrBlocked)
	f.server.Fail("notes/reactions/create", misskeytest.FakeFailure{})

	// It succeeded, whatever becomes of reading the note.
	f.server.Fail("notes/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	n, err = f.React(t.Context(), actor, c.ID, ids[0], "🎉")
	if n != nil || err != nil {
		t.Errorf("got %+v, %v", n, err)
	}
}

func TestVote(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	poll := func(multiple bool) misskeytest.FakeNote {
		return misskeytest.FakeNote{By: "uma", Text: "?", More: map[string]any{"poll": map[string]any{
			"multiple": multiple, "choices": []map[string]any{{"text": "a", "votes": 1}, {"text": "b", "votes": 0}},
		}}}
	}
	ids := f.server.AddNotes(poll(false), poll(true), misskeytest.FakeNote{By: "uma", Text: "no poll"})
	n, err := f.Vote(t.Context(), actor, c.ID, ids[0], 0)
	must(t, err)
	if got := n.Poll.Choices; got[0].Votes != 2 || !got[0].IsVoted || got[1].IsVoted {
		t.Errorf("got %+v", got)
	}
	_, err = f.Vote(t.Context(), actor, c.ID, ids[0], 1)
	wantError(t, "a second vote", err, service.ErrAlreadyVoted)
	for i := range 2 {
		_, err = f.Vote(t.Context(), actor, c.ID, ids[1], i)
		must(t, err)
	}
	_, err = f.Vote(t.Context(), actor, c.ID, ids[2], 0)
	wantError(t, "no poll", err, misskey.ErrRefused)
	_, err = f.Vote(t.Context(), actor, c.ID, ids[1], -1)
	wantInputError(t, "choice", err, "choice", "")
}

// Notes count in profiles, which are cached.
func TestWritingDropsTheCache(t *testing.T) {
	t.Parallel()
	f := newCached(t, redistest.New(t))
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	f.wantProfile("at first", c, "ali", 1)
	f.wantProfile("cached", c, "ali", 0)
	posted, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("x"))
	must(t, err)
	f.wantProfile("after posting", c, "ali", 1)
	_, err = f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), posted.ID, "")
	must(t, err)
	f.wantProfile("after renoting", c, "ali", 1)
	must(t, f.DeleteNote(t.Context(), actor, c.ID, posted.ID))
	f.wantProfile("after deleting", c, "ali", 1)
	f.server.Fail("notes/create", misskeytest.FakeFailure{Status: http.StatusInternalServerError, After: true})
	_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("x"))
	wantError(t, "no answer", err, misskey.ErrOutcomeUnknown)
	f.wantProfile("after an unknown outcome", c, "ali", 1)
}

func TestReactionsThatCanBeUsed(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	urls := map[string]string{}
	for name, details := range map[string]map[string]any{
		"cat": {}, "rude": {"isSensitive": true}, "here": {"localOnly": true},
		"vip": {"roleIdsThatCanBeUsedThisEmojiAsReaction": []string{"r1"}},
	} {
		urls[name] = "https://media.example/" + name + ".png"
		f.server.SetEmojiDetails(name, details)
	}
	f.server.SetEmojis(urls)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	reactions := map[string]int{
		"\u2764": 1, "1\ufe0f\u20e3": 1, "\u2139": 1, ":cat@.:": 1, ":cat@b.example:": 1, ":dog@b.example:": 1,
		":gone@.:": 1, ":rude@.:": 1, ":here@.:": 1, ":vip@.:": 1,
	}
	accepting := func(by, what string) string {
		return f.server.AddNotes(misskeytest.FakeNote{By: by, Text: "x", Reactions: reactions, More: map[string]any{"reactionAcceptance": what}})[0]
	}
	for _, test := range []struct{ what, note, want string }{
		{"all", accepting("uma", ""), "1\ufe0f\u20e3 :cat@.: :cat@b.example: :here@.: :rude@.: \u2139 \u2764"},
		{"nothing sensitive", accepting("uma", "nonSensitiveOnly"), "1\ufe0f\u20e3 :cat@.: :cat@b.example: :here@.: \u2139 \u2764"},
		{"only likes", accepting("uma", "likeOnly"), "\u2764"},
	} {
		thread, err := f.ReadThread(t.Context(), actor, c.ID, test.note, "")
		must(t, err)
		var usable []string
		for _, r := range api.NewNote(thread.Note).Reactions {
			if r.Usable {
				usable = append(usable, r.Reaction)
			}
			if (r.OwnURL != "") != (r.Reaction == ":cat@b.example:" && test.what != "only likes") {
				t.Errorf("%s: %s has the picture %q", test.what, r.Reaction, r.OwnURL)
			}
		}
		slices.Sort(usable)
		if got := strings.Join(usable, " "); got != test.want {
			t.Errorf("%s: got %q, want %q", test.what, got, test.want)
		}
	}
}

func TestRecentEmojis(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	f.server.SetEmojis(map[string]string{"cat": "https://media.example/cat.png"})
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	other, _ := f.connect(alice, f.server, "ally")
	want := func(what string, id uuid.UUID, emojis ...string) {
		t.Helper()
		got, err := f.RecentEmojis(t.Context(), actor, id)
		if err != nil || got == nil || !slices.Equal(got, emojis) {
			t.Errorf("%s: got %q, %v, want %q", what, got, err, emojis)
		}
	}
	want("at first", c.ID)
	ids := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "x"},
		misskeytest.FakeNote{By: "uma", Text: "x", More: map[string]any{"reactionAcceptance": "likeOnly"}},
	)
	react := func(note, reaction string) error {
		_, err := f.React(t.Context(), actor, c.ID, note, reaction)
		return err
	}
	must(t, react(ids[0], ":cat:"))
	must(t, react(ids[0], "❤️"))
	must(t, react(ids[1], "👍"))
	wantInputError(t, "unknown", react(ids[0], ":dog:"), "reaction", "")
	want("reactions, but not a like where nothing else is accepted", c.ID, "\u2764", ":cat:")
	use := func(id uuid.UUID, emoji string) error { return f.UseEmoji(t.Context(), actor, id, emoji) }
	must(t, use(c.ID, "👩\u200d❤️\u200d👩"))
	must(t, use(c.ID, ":cat@.:"))
	want("in texts, each once", c.ID, ":cat:", "👩\u200d❤️\u200d👩", "\u2764")
	want("another account", other.ID)

	for i := range 40 {
		must(t, use(c.ID, string(rune(0x1f600+i))))
	}
	got, err := f.RecentEmojis(t.Context(), actor, c.ID)
	must(t, err)
	if len(got) != 30 || got[0] != string(rune(0x1f600+39)) {
		t.Errorf("got %q", got)
	}
	wantInputError(t, "no emoji", use(c.ID, "good"), "emoji", "")
	_, err = f.RecentEmojis(t.Context(), service.AsUser(bob.ID), c.ID)
	wantError(t, "somebody else's", err, service.ErrNotFound)
	wantError(t, "using somebody else's", f.UseEmoji(t.Context(), service.AsUser(bob.ID), c.ID, "👍"), service.ErrNotFound)
}
