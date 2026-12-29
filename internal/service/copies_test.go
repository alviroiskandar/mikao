package service_test

import (
	"net/http"
	"strings"
	"testing"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// copied is a mixed with a note of each account, and a copy of it on the server
// of the other one.
type copied struct {
	*mixed
	note, post             string // the originals
	copyOfNote, copyOfPost string
}

// foreignNote returns a note of another server, with an ActivityPub ID.
func foreignNote(by, host, text, uri string) misskeytest.FakeNote {
	return misskeytest.FakeNote{By: by, Host: host, Text: text, More: map[string]any{"uri": uri}}
}

func newCopied(t *testing.T) *copied {
	t.Helper()
	m := newMixed(t)
	c := &copied{mixed: m}
	c.note = m.server.AddNotes(misskeytest.FakeNote{By: "bo", Text: "a note"})[0]
	c.post = m.mastodon.AddStatuses(status{By: "ali", HTML: "<p>a post</p>"})[0]
	// The domain in the names of its users is another one than its address.
	c.copyOfPost = m.server.AddNotes(foreignNote("ali", "short.example", "a post", m.mastodon.URL+"/users/ali/statuses/"+c.post))[0]
	c.copyOfNote = m.mastodon.AddStatuses(status{By: "bo@" + m.server.Host, HTML: "<p>a note</p>", More: map[string]any{"uri": m.server.URL + "/notes/" + c.note}})[0]
	return c
}

func (c *copied) find(of service.Connection, id string) (service.NoteCopy, error) {
	return c.FindOriginal(c.t.Context(), c.owner, of.ID, id)
}

func (c *copied) wantOriginal(what string, of service.Connection, id string, want service.Connection, wantID, text string) {
	c.t.Helper()
	got, err := c.find(of, id)
	if err != nil || got.Connection.ID != want.ID || got.ID != wantID || got.Note == nil || *got.Note.Text != text {
		c.t.Errorf("%s: got %+v, %v", what, got, err)
	}
}

func TestFindOriginal(t *testing.T) {
	t.Parallel()
	c := newCopied(t)
	c.wantOriginal("one's own", c.misskey, c.note, c.misskey, c.note, "a note")
	c.wantOriginal("one's own post", c.c, c.post, c.c, c.post, "a post")
	c.wantOriginal("a post on Misskey", c.misskey, c.copyOfPost, c.c, c.post, "a post")
	c.wantOriginal("a note on Mastodon", c.c, c.copyOfNote, c.misskey, c.note, "a note")
	// The form for accounts without a name in it.
	byID := c.server.AddNotes(foreignNote("ali", "short.example", "x", c.mastodon.URL+"/ap/users/"+c.c.RemoteID+"/statuses/"+c.post))[0]
	c.wantOriginal("a post by the id of its author", c.misskey, byID, c.c, c.post, "a post")
	// Another account on the same server, without any address.
	other, _ := c.connect(c.planned.owner, c.server, "cy")
	c.wantOriginal("on the same server", other, c.note, c.misskey, c.note, "a note")

	theirs := c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "hers"})[0]
	posts := c.mastodon.AddStatuses(status{By: "uma", HTML: "<p>hers</p>"})
	for what, uri := range map[string]string{
		"by somebody else":        c.mastodon.URL + "/users/uma/statuses/" + posts[0],
		"on another server":       "https://x.example/users/ali/statuses/" + c.post,
		"with another scheme":     strings.Replace(c.mastodon.URL, "http:", "https:", 1) + "/users/ali/statuses/" + c.post,
		"with a user in the host": strings.Replace(c.mastodon.URL, "//", "//x@", 1) + "/users/ali/statuses/" + c.post,
		"of no known form":        c.mastodon.URL + "/objects/" + c.post,
		"a boost":                 c.mastodon.URL + "/users/ali/statuses/" + c.post + "/activity",
		"another id":              c.mastodon.URL + "/ap/users/99/statuses/" + c.post,
		"no address":              "::",
	} {
		id := c.server.AddNotes(foreignNote("ali", "short.example", "x", uri))[0]
		_, err := c.find(c.misskey, id)
		wantError(t, what, err, service.ErrNotOwnNote)
	}
	_, err := c.find(c.misskey, theirs)
	wantError(t, "of the same server", err, service.ErrNotOwnNote)

	// A server that lies gets the author to read what is really there, and
	// can never name the note of somebody else.
	lie := c.server.AddNotes(foreignNote("eve", "evil.example", "harmless", c.mastodon.URL+"/users/ali/statuses/"+c.post))[0]
	c.wantOriginal("a lie about the text", c.misskey, lie, c.c, c.post, "a post")
	lie = c.server.AddNotes(foreignNote("eve", "evil.example", "harmless", c.mastodon.URL+"/users/ali/statuses/"+posts[0]))[0]
	_, err = c.find(c.misskey, lie)
	wantError(t, "a lie about the author", err, service.ErrNotOwnNote)

	// Another user has connected the author. Nothing says so.
	eve := c.add("eve", authz.Superadmin)
	hers, _ := c.connect(eve, c.server, "cy")
	_, err = c.FindOriginal(t.Context(), service.AsUser(eve.ID), hers.ID, c.copyOfPost)
	wantError(t, "of another user", err, service.ErrNotOwnNote)
	_, err = c.FindOriginal(t.Context(), service.AsUser(eve.ID), c.misskey.ID, c.note)
	wantError(t, "with the account of another user", err, service.ErrAccountNotFound)

	_, err = c.DisableConnection(t.Context(), c.owner, c.c.ID)
	must(t, err)
	_, err = c.find(c.misskey, c.copyOfPost)
	wantError(t, "with an account that is disabled", err, service.ErrDisabled)
}

func (c *copied) delete(notes ...service.OwnNote) []service.Deletion {
	c.t.Helper()
	return must1(c.DeleteNotes(c.t.Context(), c.owner, notes))
}

func wantDeletions(t *testing.T, what string, got []service.Deletion, want ...service.DeletionOutcome) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %+v", what, got)
	}
	for i, r := range got {
		if r.Outcome != want[i] {
			t.Errorf("%s: %d is %s, want %s (%v)", what, i, r.Outcome, want[i], r.Err)
		}
	}
}

func TestDeleteNotes(t *testing.T) {
	t.Parallel()
	c := newCopied(t)
	note, post := service.OwnNote{ConnectionID: c.misskey.ID, ID: c.note}, service.OwnNote{ConnectionID: c.c.ID, ID: c.post}
	c.server.Fail("notes/delete", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	wantDeletions(t, "one gives no answer", c.delete(note, post), service.NoteUnknown, service.NoteDeleted)
	c.server.Fail("notes/delete", misskeytest.FakeFailure{})
	if c.mastodon.Exists(c.post) {
		t.Error("the post is still there")
	}
	wantDeletions(t, "again", c.delete(note, post), service.NoteDeleted, service.NoteGone)

	// Only what the account has written.
	theirs := service.OwnNote{ConnectionID: c.misskey.ID, ID: c.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "hers"})[0]}
	got := c.delete(theirs)
	wantDeletions(t, "by somebody else", got, service.NoteStays)
	wantError(t, "by somebody else", got[0].Err, service.ErrNotOwnNote)

	another := service.OwnNote{ConnectionID: c.c.ID, ID: c.mastodon.AddStatuses(status{By: "ali", HTML: "<p>x</p>"})[0]}
	eve := c.add("eve", authz.Superadmin)
	for what, notes := range map[string][]service.OwnNote{
		"of another user": {another},
		"one is gone":     {{ConnectionID: uuid.NewV7(), ID: "a1"}},
	} {
		_, err := c.DeleteNotes(t.Context(), service.AsUser(eve.ID), notes)
		wantError(t, what, err, service.ErrAccountNotFound)
	}
	if !c.mastodon.Exists(another.ID) {
		t.Error("another user has deleted it")
	}
	for what, notes := range map[string][]service.OwnNote{
		"are missing": nil, "twice": {another, another}, "are more than": make([]service.OwnNote, 11),
	} {
		_, err := c.DeleteNotes(t.Context(), c.owner, notes)
		wantInputError(t, what, err, "notes", what)
	}
}
