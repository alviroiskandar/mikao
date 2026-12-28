package service_test

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

func noteIDs(notes []misskey.Note) []string {
	ids := []string{}
	for _, n := range notes {
		ids = append(ids, n.ID)
	}
	return ids
}

func wantIDs(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s: got %v, want %v", what, got, want)
	}
}

// numbered makes that many notes.
func numbered(n int) []misskeytest.FakeNote {
	notes := make([]misskeytest.FakeNote, n)
	for i := range notes {
		notes[i] = misskeytest.FakeNote{By: "uma", Text: fmt.Sprint("note ", i)}
	}
	return notes
}

func TestTimelinePaging(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	read := func(r service.NotesRequest) service.NotePage {
		t.Helper()
		page, err := f.ReadTimeline(t.Context(), actor, c.ID, service.TimelineHome, r)
		must(t, err)
		return page
	}
	page := read(service.NotesRequest{})
	if len(page.Notes) != 0 || page.Older != "" || page.Newer != "" {
		t.Errorf("an empty timeline: got %+v", page)
	}

	id := f.server.AddNotes(numbered(5)...)
	f.server.Calls()
	page = read(service.NotesRequest{Limit: 2})
	wantIDs(t, "newest", noteIDs(page.Notes), id[4], id[3])
	top := page
	page = read(service.NotesRequest{Limit: 2, Until: page.Older})
	wantIDs(t, "older", noteIDs(page.Notes), id[2], id[1])
	last := read(service.NotesRequest{Limit: 2, Until: page.Older})
	wantIDs(t, "short", noteIDs(last.Notes), id[0])
	if end := read(service.NotesRequest{Until: last.Older}); len(end.Notes) != 0 || end.Older != "" {
		t.Errorf("the end: got %+v", end)
	}
	if calls := f.server.Calls(); len(calls) != 4 {
		t.Errorf("the server was asked %v", calls)
	}

	// Newer notes follow without a gap, also the newest first.
	page = read(service.NotesRequest{Limit: 2, Since: id[0]})
	wantIDs(t, "after the first", noteIDs(page.Notes), id[2], id[1])
	if page.Newer != id[2] || page.Older != id[1] {
		t.Errorf("got %+v", page)
	}
	page = read(service.NotesRequest{Since: top.Newer})
	if len(page.Notes) != 0 || page.Newer != top.Newer {
		t.Errorf("nothing newer: got %+v", page)
	}
}

// Misskey's own answer to what follows a note lacks some replies, and some
// servers give none.
func TestNewerNotes(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	id := f.server.AddNotes(numbered(103)...)
	read := func(since, limit int) service.NotePage {
		t.Helper()
		page, err := f.ReadTimeline(t.Context(), service.AsUser(alice.ID), c.ID, service.TimelineLocal,
			service.NotesRequest{Since: id[since], Limit: limit})
		must(t, err)
		return page
	}
	f.server.Calls()
	page := read(100, 0)
	wantIDs(t, "recent", noteIDs(page.Notes), id[102], id[101])
	if calls := f.server.Calls(); len(calls) != 1 || page.Newer != id[102] {
		t.Errorf("the server was asked %v, and it continues at %s", calls, page.Newer)
	}
	wantIDs(t, "the newest hundred reach back to it", noteIDs(read(3, 2).Notes), id[5], id[4])
	f.server.Calls()
	wantIDs(t, "beyond the newest hundred", noteIDs(read(0, 2).Notes), id[2], id[1])
	if calls := f.server.Calls(); len(calls) != 2 {
		t.Errorf("the server was asked %v", calls)
	}
	f.server.SetNoSince(true)
	wantIDs(t, "without an answer", noteIDs(read(3, 2).Notes), id[5], id[4])
	wantIDs(t, "as far as is known", noteIDs(read(0, 2).Notes), id[4], id[3])
	wantIDs(t, "nothing newer", noteIDs(read(102, 0).Notes))
}

func TestTimelinesOfAccountsStayApart(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice, bob := f.add("alice", authz.User), f.add("bob", authz.User)
	ali, _ := f.connect(alice, f.server, "ali")
	bo, _ := f.connect(alice, f.server, "bo")
	id := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "for ali", OnlyFor: "ali"},
		misskeytest.FakeNote{By: "uma", Text: "for bo", OnlyFor: "bo"},
	)
	for i, c := range []service.Connection{ali, bo} {
		page, err := f.ReadTimeline(t.Context(), service.AsUser(alice.ID), c.ID, service.TimelineHome, service.NotesRequest{})
		must(t, err)
		wantIDs(t, c.Username, noteIDs(page.Notes), id[i])
	}
	f.server.Calls()
	_, err := f.ReadTimeline(t.Context(), service.AsUser(bob.ID), ali.ID, service.TimelineHome, service.NotesRequest{})
	wantError(t, "somebody else", err, service.ErrNotFound)
	_, err = f.ReadThread(t.Context(), service.AsUser(bob.ID), ali.ID, id[0], "")
	wantError(t, "somebody else", err, service.ErrNotFound)
	_, err = f.ReadReplies(t.Context(), service.AsUser(bob.ID), ali.ID, id[0], "")
	wantError(t, "somebody else", err, service.ErrNotFound)
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestReadingNotesIsRecordedForTheCommandLine(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	id := f.server.AddNotes(numbered(1)...)
	before := f.countAudit()
	_, err := f.ReadTimeline(t.Context(), service.AsUser(alice.ID), c.ID, service.TimelineHome, service.NotesRequest{})
	must(t, err)
	if n := f.countAudit(); n != before {
		t.Errorf("%d entries for the owner", n-before)
	}
	last := func() (action string) {
		f.scan(&action, "SELECT action FROM audit_log ORDER BY id DESC LIMIT 1")
		return action
	}
	_, err = f.ReadTimeline(t.Context(), commandLine, c.ID, service.TimelineHome, service.NotesRequest{})
	must(t, err)
	if got := last(); got != "connection.read_timeline" {
		t.Errorf("recorded %s", got)
	}
	_, err = f.ReadThread(t.Context(), commandLine, c.ID, id[0], "")
	must(t, err)
	if got := last(); got != "connection.read_note" {
		t.Errorf("recorded %s", got)
	}
}

func TestNotesRefuseInput(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	for name, test := range map[string]struct {
		timeline service.TimelineName
		request  service.NotesRequest
		field    string
	}{
		"timeline":        {"public", service.NotesRequest{}, "timeline"},
		"limit":           {service.TimelineHome, service.NotesRequest{Limit: 101}, "limit"},
		"negative limit":  {service.TimelineHome, service.NotesRequest{Limit: -1}, "limit"},
		"until":           {service.TimelineHome, service.NotesRequest{Until: "a/b"}, "until"},
		"since":           {service.TimelineHome, service.NotesRequest{Since: `"`}, "since"},
		"both directions": {service.TimelineHome, service.NotesRequest{Since: "a", Until: "b"}, "since"},
	} {
		_, err := f.ReadTimeline(t.Context(), actor, c.ID, test.timeline, test.request)
		wantInputError(t, name, err, test.field, "")
	}
	_, err := f.ReadThread(t.Context(), actor, c.ID, "../i", "")
	wantInputError(t, "note", err, "note", "")
	_, err = f.ReadReplies(t.Context(), actor, c.ID, "a", "b c")
	wantInputError(t, "after", err, "after", "")
	if calls := f.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}
}

func TestNotesFailures(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, key := f.connect(alice, f.server, "ali")
	read := func(name service.TimelineName) error {
		_, err := f.ReadTimeline(t.Context(), actor, c.ID, name, service.NotesRequest{})
		return err
	}
	for name, test := range map[service.TimelineName]struct{ endpoint, code string }{
		service.TimelineLocal:  {"notes/local-timeline", "LTL_DISABLED"},
		service.TimelineSocial: {"notes/hybrid-timeline", "STL_DISABLED"},
		service.TimelineGlobal: {"notes/global-timeline", "GTL_DISABLED"},
	} {
		f.server.Fail(test.endpoint, misskeytest.FakeFailure{Status: http.StatusBadRequest, Code: test.code})
		wantError(t, test.code, read(name), service.ErrTimelineOff)
	}
	f.server.Fail("notes/timeline", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED", RetryAfter: 90})
	err := read(service.TimelineHome)
	var remote *misskey.Error
	if !errors.As(err, &remote) || !errors.Is(err, misskey.ErrRateLimited) || remote.RetryAfter.Seconds() != 90 {
		t.Errorf("got %v", err)
	}
	f.server.Fail("notes/timeline", misskeytest.FakeFailure{})

	// The server knows the key; nobody else could write it.
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "the key is " + key})
	wantError(t, "a note with the key", read(service.TimelineHome), misskey.ErrNotMisskey)
	f.server.Revoke(key)
	wantError(t, "revoked", read(service.TimelineHome), misskey.ErrKeyRefused)
	f.wantState(c.ID, "invalid")
}

// Emoji and addresses of the account's own server are filled in, in every
// place where they can be, and with one look at the list.
func TestNotesAreCompleted(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	urls := map[string]string{}
	for _, name := range []string{"text", "cw", "choice", "name", "react", "unused"} {
		urls[name] = "https://media.example/" + name + ".png"
	}
	f.server.SetEmojis(urls)
	poll := map[string]any{"choices": []map[string]any{{"text": "a :choice:"}}}
	user := map[string]any{"id": "u", "username": "u", "name": ":name:"}
	id := f.server.AddNotes(
		misskeytest.FakeNote{By: "u", CW: "a:cw:text:", Text: "12:30 :text: :missing:",
			Reactions: map[string]int{":react@.:": 1, ":react@remote.example:": 1, "👍": 1},
			More:      map[string]any{"poll": poll, "user": user}},
		// The emoji of the same name is another one there.
		misskeytest.FakeNote{By: "rem", Host: "remote.example", Text: ":text:", Reactions: map[string]int{":react@.:": 1}},
	)
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", RenoteID: id[0]}, misskeytest.FakeNote{By: "uma", RenoteID: id[1]})
	f.server.Calls()
	page, err := f.ReadTimeline(t.Context(), service.AsUser(alice.ID), c.ID, service.TimelineHome, service.NotesRequest{})
	must(t, err)
	if calls := f.server.Calls(); len(calls) != 2 {
		t.Errorf("the server was asked %v", calls)
	}
	local, remote := page.Notes[3], page.Notes[2]
	for what, n := range map[string]misskey.Note{"note": local, "renoted note": *page.Notes[1].Renote} {
		if got := fmt.Sprint(n.Emojis); got != fmt.Sprint(map[string]string{"text": urls["text"], "cw": urls["cw"], "choice": urls["choice"]}) {
			t.Errorf("%s: got the emoji %v", what, got)
		}
		if got := n.User.Emojis; len(got) != 1 || got["name"] != urls["name"] {
			t.Errorf("%s: got the author's emoji %v", what, got)
		}
		if got := n.ReactionEmojis; len(got) != 1 || got["react@."] != urls["react"] {
			t.Errorf("%s: got the reactions' emoji %v", what, got)
		}
		if n.URL != f.server.URL+"/notes/"+id[0] {
			t.Errorf("%s: got the address %s", what, n.URL)
		}
	}
	for what, n := range map[string]misskey.Note{"note": remote, "renoted note": *page.Notes[0].Renote} {
		if len(n.Emojis) != 0 || n.URL != "" || !strings.HasPrefix(n.URI, "https://remote.example/") || n.ReactionEmojis["react@."] != urls["react"] {
			t.Errorf("remote %s: got %+v", what, n)
		}
	}

	// Without the list the notes are there all the same.
	other, _ := f.connect(alice, f.other, "ali")
	f.other.AddNotes(misskeytest.FakeNote{By: "u", Text: ":text:"})
	f.other.Fail("emojis", misskeytest.FakeFailure{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR"})
	page, err = f.ReadTimeline(t.Context(), service.AsUser(alice.ID), other.ID, service.TimelineHome, service.NotesRequest{})
	if err != nil || len(page.Notes) != 1 || len(page.Notes[0].Emojis) != 0 {
		t.Errorf("got %+v, %v", page, err)
	}
}

func replyIDs(r *service.Replies) []string {
	if r == nil {
		return []string{"unread"}
	}
	ids := []string{}
	for _, item := range r.Items {
		ids = append(ids, item.Note.ID)
	}
	return ids
}

func TestThread(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	first := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "first"})[0]
	second := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "second", ReplyID: first})[0]
	note := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "third", ReplyID: second})[0]
	replies := f.server.AddNotes(
		misskeytest.FakeNote{By: "uma", Text: "reply", ReplyID: note},
		misskeytest.FakeNote{By: "uma", Text: "quote", RenoteID: note},
		misskeytest.FakeNote{By: "uma", RenoteID: note},
	)
	nested := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "nested", ReplyID: replies[0]})[0]
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "deeper", ReplyID: nested})
	f.server.Calls()

	thread, err := f.ReadThread(t.Context(), actor, c.ID, note, "")
	must(t, err)
	if thread.Note.ID != note || thread.Replies.Next != "" {
		t.Errorf("got %+v", thread)
	}
	wantIDs(t, "ancestors", noteIDs(thread.Ancestors), first, second)
	wantIDs(t, "replies", replyIDs(&thread.Replies), replies[0], replies[1])
	wantIDs(t, "to the reply", replyIDs(thread.Replies.Items[0].Replies), nested)
	wantIDs(t, "to the quote", replyIDs(thread.Replies.Items[1].Replies))
	wantIDs(t, "deeper", replyIDs(thread.Replies.Items[0].Replies.Items[0].Replies), "unread")
	if calls := f.server.Calls(); len(calls) != 4 {
		t.Errorf("the server was asked %v", calls)
	}
	thread, err = f.ReadThread(t.Context(), actor, c.ID, first, "")
	must(t, err)
	if calls := f.server.Calls(); len(calls) != 3 || slices.Contains(calls, "notes/conversation") {
		t.Errorf("for a note that is no reply, the server was asked %v", calls)
	}
	wantIDs(t, "no ancestors", noteIDs(thread.Ancestors))

	_, err = f.ReadThread(t.Context(), actor, c.ID, "missing", "")
	wantError(t, "missing", err, misskey.ErrNotFound)
	f.server.Fail("notes/conversation", misskeytest.FakeFailure{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR"})
	_, err = f.ReadThread(t.Context(), actor, c.ID, note, "")
	wantError(t, "failure", err, misskey.ErrUnavailable)
}

func TestLongThread(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	note := f.server.AddNotes(numbered(1)...)[0]
	var replies []string
	for range 30 {
		replies = append(replies, f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "reply", ReplyID: note})...)
	}
	for _, reply := range replies {
		for range 6 {
			f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "nested", ReplyID: reply})
		}
	}
	f.server.Calls()
	thread, err := f.ReadThread(t.Context(), actor, c.ID, note, "")
	must(t, err)
	wantIDs(t, "replies", replyIDs(&thread.Replies), replies[:20]...)
	if n := len(f.server.Calls()); n != 2+5 {
		t.Errorf("%d calls", n)
	}
	for i, reply := range thread.Replies.Items {
		if (reply.Replies != nil) != (i < 5) || reply.Replies != nil && (len(reply.Replies.Items) != 3 || reply.Replies.Next == "") {
			t.Errorf("reply %d: got %+v", i, reply.Replies)
		}
	}
	more, err := f.ReadReplies(t.Context(), actor, c.ID, note, thread.Replies.Next)
	must(t, err)
	wantIDs(t, "more", replyIDs(&more), replies[20:]...)
	if n := len(f.server.Calls()); n != 1 || more.Next != "" || more.Items[0].Replies != nil {
		t.Errorf("%d calls, got %+v", n, more)
	}
}
