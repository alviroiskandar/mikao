package service_test

import (
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"mikao/internal/authz"
	"mikao/internal/db"
	"mikao/internal/dbtest"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/password"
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

// wantCopies compares what FindCopies returns: the ids, and those that cannot be
// read with a "!" before them.
func (c *crossing) wantCopies(what string, of service.Connection, id string, want ...string) {
	c.t.Helper()
	var got []string
	for _, one := range must1(c.FindCopies(c.t.Context(), c.actor, of.ID, id)) {
		name := one.ID
		if one.Err != nil {
			name = "!" + name
		} else if one.Note == nil || one.Note.User.Username != one.Connection.Username {
			c.t.Errorf("%s: got %+v", what, one)
		}
		got = append(got, name)
	}
	slices.Sort(got[1:])
	slices.Sort(want[1:])
	if !slices.Equal(got, want) {
		c.t.Errorf("%s: got %q, want %q", what, got, want)
	}
}

func TestFindCopies(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	results := c.post(c.all(bothTimes))
	wantOutcomes(t, "posted", results, posted, posted, posted)
	one, two, three := results[0].Posted.ID, results[1].Posted.ID, results[2].Posted.ID
	c.post(c.all("another one")) // Not a part of the first.
	c.wantCopies("from the first", c.c, one, one, two, three)
	c.wantCopies("from the last", c.far, three, three, one, two)
	c.wantCopies("from the page of another account", c.same, one, one, two, three)
	alone := must1(c.Post(t.Context(), c.actor, c.c.ID, service.NewSubmissionKey(), public("alone")))
	c.wantCopies("posted alone", c.c, alone.ID, alone.ID)

	c.other.Fail("notes/show", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	c.wantCopies("a server is down", c.c, one, one, two, "!"+three)
	c.other.Fail("notes/show", misskeytest.FakeFailure{})

	must(t, c.DeleteNote(t.Context(), c.actor, c.same.ID, two))
	c.wantCopies("one is deleted", c.c, one, one, three)
	if n := c.countCopies(c.same, two); n != 0 {
		t.Errorf("%d rows are left of a deleted note", n)
	}
	// By another program: only its server knows.
	c.other.DeleteNote(three)
	c.wantCopies("one is gone", c.c, one, one)
}

// A Misskey and a Mastodon account have posted together. Each also has a copy of
// what the other one has written.
func TestCopiesOnMisskeyAndMastodon(t *testing.T) {
	t.Parallel()
	m := newMixed(t)
	results := m.crossPost(m.cross(public("to both")))
	wantOutcomes(t, "posted", results, posted, posted)
	note, post := results[0].Posted.ID, results[1].Posted.ID
	copyOfPost := m.server.AddNotes(foreignNote("ali", "short.example", "to both", m.mastodon.URL+"/users/ali/statuses/"+post))[0]
	copyOfNote := m.mastodon.AddStatuses(status{By: "bo@" + m.server.Host, HTML: "<p>to both</p>", More: map[string]any{"uri": m.server.URL + "/notes/" + note}})[0]
	for _, from := range []struct {
		page     service.Connection
		id       string
		first    string
		together string
	}{{m.misskey, note, note, post}, {m.c, post, post, note}, {m.misskey, copyOfPost, post, note}, {m.c, copyOfNote, note, post}} {
		got := must1(m.FindCopies(t.Context(), m.owner, from.page.ID, from.id))
		if len(got) != 2 || got[0].ID != from.first || got[1].ID != from.together || got[1].Err != nil || got[1].Note == nil || *got[1].Note.Text != "to both" {
			t.Errorf("from %s of %s: got %+v", from.id, from.page.Address(), got)
		}
	}
	deleted := must1(m.DeleteNotes(t.Context(), m.owner, []service.OwnNote{{ConnectionID: m.misskey.ID, ID: note}, {ConnectionID: m.c.ID, ID: post}}))
	wantDeletions(t, "both", deleted, service.NoteDeleted, service.NoteDeleted)
	if m.mastodon.Exists(post) {
		t.Error("the post is still there")
	}
	_, err := m.FindCopies(t.Context(), m.owner, m.misskey.ID, note)
	wantError(t, "the note", err, misskey.ErrNotFound)
	var rows int
	must(t, m.pool.QueryRow(t.Context(), "SELECT count(*) FROM note_copies").Scan(&rows))
	if rows != 0 {
		t.Errorf("%d rows are left", rows)
	}
}

// The rest can be deleted although one server does not answer.
func TestFindCopiesOnASlowServer(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	results := c.post(c.all(bothTimes))
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c.other.Before("notes/show", func() { <-release })
	began := time.Now()
	got := must1(c.FindCopies(t.Context(), c.actor, c.c.ID, results[0].Posted.ID))
	if took := time.Since(began); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
	if len(got) != 3 {
		t.Fatalf("got %+v", got)
	}
	for _, one := range got[1:] {
		var remote *misskey.Error
		if one.Connection.ID == c.same.ID && one.Err != nil {
			t.Errorf("the one that answers: %v", one.Err)
		} else if one.Connection.ID == c.far.ID && !errors.As(one.Err, &remote) { // It is not mikao that is slow.
			t.Errorf("the one that does not: %v", one.Err)
		}
	}
}

func (c *crossing) countCopies(of service.Connection, id string) (n int) {
	c.t.Helper()
	must(c.t, c.pool.QueryRow(c.t.Context(), "SELECT count(*) FROM note_copies WHERE connection_id = $1 AND note_id = $2", of.ID, id).Scan(&n))
	return n
}

// Some of the accounts post later than the others, in a request of its own.
func TestCopiesOfOneDraft(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	p.Draft = service.NewSubmissionKey()
	first, second := p, p
	first.Targets, second.Targets = p.Targets[:1], p.Targets[1:]
	one := c.post(first)[0].Posted.ID
	rest := c.post(second)
	c.wantCopies("in two requests", c.c, one, one, rest[0].Posted.ID, rest[1].Posted.ID)

	p.Draft = "short"
	_, err := c.CrossPost(t.Context(), c.actor, p)
	wantInputError(t, "a short draft", err, "draft", "must have")

	// Somebody else who names the same draft learns nothing, and joins nothing.
	eve := c.add("eve", authz.User)
	hers, _ := c.connect(eve, c.server, "cy")
	theirs := cross(public("hers"), hers)
	theirs.Draft = second.Draft
	made := must1(c.CrossPost(t.Context(), service.AsUser(eve.ID), theirs))[0].Posted.ID
	if got := must1(c.FindCopies(t.Context(), service.AsUser(eve.ID), hers.ID, made)); len(got) != 1 {
		t.Errorf("got %+v", got)
	}
	c.wantCopies("after somebody else", c.c, one, one, rest[0].Posted.ID, rest[1].Posted.ID)
}

// The author has added accounts to a draft that one had posted already.
func TestCopiesAfterPostingAlone(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	p := c.all(bothTimes)
	alone := public(bothTimes)
	alone.RecipientIDs, alone.FileIDs = []string{}, []string{}
	one := must1(c.Post(t.Context(), c.actor, c.c.ID, p.Targets[0].Key, alone)).ID
	results := c.post(p)
	c.wantCopies("with the first", c.c, one, one, results[1].Posted.ID, results[2].Posted.ID)
}

func TestCopiesOfScheduledPosts(t *testing.T) {
	t.Parallel()
	c := newCrossing(t)
	posts := c.plan(c.all(bothTimes))
	for _, p := range posts {
		c.moveTo(p, time.Minute)
	}
	runScheduler(t, c.another())
	var ids []string
	for _, p := range posts {
		c.wait("posted", p, service.ScheduledPosted)
		ids = append(ids, c.now(p).NoteID)
	}
	// The posts are forgotten after a while. This lasts.
	c.exec("DELETE FROM scheduled_posts")
	c.wantCopies("scheduled", c.c, ids[0], ids...)
}

// What was scheduled together before mikao wrote it down is still known.
func TestUpgradeToCopies(t *testing.T) {
	t.Parallel()
	pool, err := db.Open(t.Context(), dbtest.Empty(t, ""))
	must(t, err)
	t.Cleanup(pool.Close)
	migrateTo(t, pool, 13)
	f := &fixture{service.New(pool, password.New(cheap, 1)), t, pool}
	owner, together := uuid.NewV7(), uuid.NewV7()
	f.exec("INSERT INTO users (id, name, role, password_hash) VALUES ($1, 'alice', 'user', 'x')", owner)
	var connections []uuid.UUID
	for _, name := range []string{"ali", "bo", "cy", "di"} {
		id := uuid.NewV7()
		f.exec(`INSERT INTO connections (id, owner_id, origin, remote_id, username, display_name, avatar_url,
			encrypted_key, encryption_key_id, permissions_granted, permissions_missing, permissions_unknown)
			VALUES ($1, $2, 'https://misskey.example', $3, $3, '', '', 'x', 'x', '{}', '{}', '{}')`, id, owner, name)
		connections = append(connections, id)
	}
	scheduled := func(i int, state, note string, group *uuid.UUID) {
		f.exec(`INSERT INTO scheduled_posts (id, connection_id, key_hash, content, state, note_id, crosspost_id, due_at, next_try_at)
			VALUES ($1, $2, $3, CASE WHEN $4 = 'posted' THEN NULL ELSE '{}'::json END, $4, $5, $6, now(), now())`,
			uuid.NewV7(), connections[i], []byte{byte(i)}, state, note, group)
	}
	scheduled(0, "posted", "n0", &together)
	scheduled(1, "posted", "n1", &together)
	scheduled(2, "unknown", "", &together)
	scheduled(3, "posted", "n3", nil)
	_, err = db.Migrate(t.Context(), pool)
	must(t, err)
	var got []string
	must(t, pool.QueryRow(t.Context(), "SELECT array_agg(note_id ORDER BY note_id) FROM note_copies WHERE crosspost_id = $1", together).Scan(&got))
	if !slices.Equal(got, []string{"n0", "n1"}) {
		t.Errorf("got %q", got)
	}
}
