//go:build misskey

package service_test

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// post makes a note as the fixture's account and returns its id.
func (m *onMisskey) post(params map[string]any) string {
	m.t.Helper()
	var created struct {
		CreatedNote struct{ ID string }
	}
	must(m.t, m.in.Call(m.t.Context(), m.account.NativeToken, "notes/create", params, &created))
	return created.CreatedNote.ID
}

// eventually waits for what Misskey does after it has answered.
func eventually(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); !done(); time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

func TestMisskeyReadTimeline(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		read := func(name service.TimelineName, r service.NotesRequest) service.NotePage {
			t.Helper()
			page, err := m.ReadTimeline(t.Context(), m.actor, c.ID, name, r)
			must(t, err)
			return page
		}
		var id []string
		for i := range 5 {
			id = append(id, m.post(map[string]any{"text": fmt.Sprint("note ", i)}))
		}
		// Nobody else's notes are in this one.
		home := service.TimelineHome
		eventually(t, "the home timeline", func() bool { return len(read(home, service.NotesRequest{}).Notes) == 5 })
		page := read(home, service.NotesRequest{Limit: 2})
		wantIDs(t, "newest", noteIDs(page.Notes), id[4], id[3])
		page = read(home, service.NotesRequest{Limit: 2, Until: page.Older})
		wantIDs(t, "older", noteIDs(page.Notes), id[2], id[1])
		page = read(home, service.NotesRequest{Limit: 2, Until: page.Older})
		wantIDs(t, "oldest", noteIDs(page.Notes), id[0])
		if end := read(home, service.NotesRequest{Until: page.Older}); len(end.Notes) != 0 || end.Older != "" {
			t.Errorf("the end: got %+v", end)
		}
		page = read(home, service.NotesRequest{Limit: 2, Since: id[0]})
		wantIDs(t, "newer", noteIDs(page.Notes), id[2], id[1])
		page = read(home, service.NotesRequest{Limit: 2, Since: page.Newer})
		wantIDs(t, "newer still", noteIDs(page.Notes), id[4], id[3])
		if none := read(home, service.NotesRequest{Since: page.Newer}); len(none.Notes) != 0 || none.Newer != id[4] {
			t.Errorf("nothing newer: got %+v", none)
		}
		for _, name := range service.Timelines {
			eventually(t, "the timeline "+string(name), func() bool {
				return slices.Contains(noteIDs(read(name, service.NotesRequest{Since: id[3], Limit: 100}).Notes), id[4])
			})
		}
	})
}

func TestMisskeyReadThread(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		read := func(id string) api.Thread {
			t.Helper()
			thread, err := m.ReadThread(t.Context(), m.actor, c.ID, id, "")
			must(t, err)
			return api.NewThread(thread)
		}
		first := m.post(map[string]any{"text": "first"})
		second := m.post(map[string]any{"text": "second", "replyId": first})
		third := m.post(map[string]any{"text": "third", "replyId": second, "cw": "careful"})
		reply := m.post(map[string]any{"text": "reply", "replyId": third})
		quote := m.post(map[string]any{"text": "quote", "renoteId": third})
		nested := m.post(map[string]any{"text": "nested", "replyId": reply})
		renote := m.post(map[string]any{"renoteId": quote})

		// The counts are made after the answer.
		eventually(t, "the replies to the reply", func() bool {
			items := read(third).Replies.Items
			return len(items) == 2 && items[0].Replies != nil && len(items[0].Replies.Items) == 1
		})
		thread := read(third)
		if len(thread.Ancestors) != 2 || thread.Ancestors[0].ID != first || thread.Ancestors[1].ID != second {
			t.Errorf("got the ancestors %+v", thread.Ancestors)
		}
		replies := thread.Replies.Items
		if replies[0].Note.ID != reply || replies[1].Note.ID != quote || replies[0].Replies.Items[0].Note.ID != nested {
			t.Errorf("got the replies %+v", replies)
		}
		if thread.Note.URL != m.in.URL+"/notes/"+third {
			t.Errorf("got the address %s", thread.Note.URL)
		}

		// What a renote's original quotes is there, with all details.
		got := read(renote).Note
		if got.Renote == nil || got.Renote.Note == nil || got.Renote.Note.Renote == nil || got.Renote.Note.Renote.Note == nil {
			t.Fatalf("got %+v", got.Renote)
		}
		if ref := got.Renote.Note.Renote.Note.Reply; ref == nil || ref.Deleted {
			t.Errorf("the quoted note replies to %+v, which exists", ref)
		}
		if ref := thread.Ancestors[1].Reply; ref == nil || ref.Deleted || ref.Note == nil {
			t.Errorf("the ancestor replies to %+v", ref)
		}

		_, err = m.ReadThread(t.Context(), m.actor, c.ID, "0", "")
		wantError(t, "missing", err, misskey.ErrNotFound)

		// The account may not read this one.
		other := m.in.NewAccount(t)
		var created struct {
			CreatedNote struct{ ID string }
		}
		must(t, m.in.Call(t.Context(), other.Token, "notes/create",
			map[string]any{"text": "secret", "visibility": "specified", "visibleUserIds": []string{}}, &created))
		// Some servers do not admit that it exists.
		secret, err := m.ReadThread(t.Context(), m.actor, c.ID, created.CreatedNote.ID, "")
		if got := api.NewThread(secret).Note; !errors.Is(err, misskey.ErrNotFound) && (err != nil || !got.Hidden || got.Text != "") {
			t.Errorf("got %+v and %v, want it hidden", got, err)
		}

		// Connecting has called this too, which Misskey allows once in a
		// second, and refused calls count.
		time.Sleep(1200 * time.Millisecond)
		must(t, m.in.Call(t.Context(), m.account.NativeToken, "notes/delete", map[string]string{"noteId": third}, nil))
		eventually(t, "the note is gone", func() bool {
			_, err := m.ReadThread(t.Context(), m.actor, c.ID, third, "")
			return errors.Is(err, misskey.ErrNotFound)
		})
		// On some servers, notes that refer to it are deleted with it.
		if _, err := m.ReadThread(t.Context(), m.actor, c.ID, quote, ""); errors.Is(err, misskey.ErrNotFound) {
			return
		}
		// On others they stay, and Misskey tells that it is gone wherever
		// it sends details.
		for what, ref := range map[string]*api.NoteRef{
			"the quote":               read(quote).Note.Renote,
			"the reply":               read(reply).Note.Reply,
			"the renote of the quote": read(renote).Note.Renote.Note.Renote,
		} {
			if ref == nil || ref.ID != third || !ref.Deleted {
				t.Errorf("%s refers to %+v", what, ref)
			}
		}
	})
}

// Misskey reads what follows a note from its database, where it leaves out
// replies that the newest part of a timeline has: one's own to others in
// the home timeline, and those of others to oneself in the local one.
func TestMisskeyNewerNotesHaveReplies(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		other := m.in.NewAccount(t)
		theirs := func(params map[string]any) string {
			t.Helper()
			var created struct {
				CreatedNote struct{ ID string }
			}
			must(t, m.in.Call(t.Context(), other.Token, "notes/create", params, &created))
			return created.CreatedNote.ID
		}
		question := theirs(map[string]any{"text": "question"})
		first := m.post(map[string]any{"text": "first"})
		toThem := m.post(map[string]any{"text": "to them", "replyId": question})
		toMe := theirs(map[string]any{"text": "to me", "replyId": first})
		last := m.post(map[string]any{"text": "last"})
		for name, reply := range map[service.TimelineName]string{
			service.TimelineHome: toThem, service.TimelineLocal: toMe,
		} {
			read := func(r service.NotesRequest) []string {
				t.Helper()
				page, err := m.ReadTimeline(t.Context(), m.actor, c.ID, name, r)
				must(t, err)
				return slices.DeleteFunc(noteIDs(page.Notes), func(id string) bool {
					return id != first && id != reply && id != last // of other tests
				})
			}
			eventually(t, "the timeline "+string(name), func() bool {
				return slices.Equal(read(service.NotesRequest{Limit: 100}), []string{last, reply, first})
			})
			wantIDs(t, string(name), read(service.NotesRequest{Since: first, Limit: 100}), last, reply)
		}
	})
}

// A warning that moderators put on a user is not in the notes themselves.
func TestMisskeyImposedWarning(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		if !m.in.Has(t, "admin/cw-user") {
			t.Skip("the server has no such warnings")
		}
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		bob := m.in.NewAccount(t)
		must(t, m.in.Call(t.Context(), m.in.Admin.NativeToken, "admin/cw-user", map[string]string{"userId": bob.ID, "cw": "spoilers"}, nil))
		theirs := func(params map[string]any) string {
			t.Helper()
			var created struct {
				CreatedNote struct{ ID string }
			}
			must(t, m.in.Call(t.Context(), bob.Token, "notes/create", params, &created))
			return created.CreatedNote.ID
		}
		mine := m.post(map[string]any{"text": "mine"})
		reply := theirs(map[string]any{"text": "a reply", "cw": "careful", "replyId": mine})
		answer := m.post(map[string]any{"text": "an answer", "replyId": reply})
		quote := m.post(map[string]any{"text": "a quote", "renoteId": reply})
		const want = "careful, spoilers"
		check := func(what string, got *string) {
			t.Helper()
			if got == nil || *got != want {
				t.Errorf("%s: got the warning %v, want %q", what, got, want)
			}
		}
		thread, err := m.ReadThread(t.Context(), m.actor, c.ID, reply, "")
		must(t, err)
		check("the note", api.NewThread(thread).Note.CW)
		thread, err = m.ReadThread(t.Context(), m.actor, c.ID, answer, "")
		must(t, err)
		check("replied to", api.NewThread(thread).Note.Reply.Note.CW)
		thread, err = m.ReadThread(t.Context(), m.actor, c.ID, quote, "")
		must(t, err)
		check("quoted", api.NewThread(thread).Note.Renote.Note.CW)
		eventually(t, "the notification", func() bool {
			page, err := m.ReadNotifications(t.Context(), m.actor, c.ID, service.NotificationsRequest{Limit: 10})
			must(t, err)
			for _, n := range api.NewNotificationPage(page).Items {
				if n.MisskeyType == "reply" {
					check("in the notification", n.Note.CW)
					return true
				}
			}
			return false
		})
	})
}

// Some servers allow two or three calls a second for what a page needs. An
// account with these limits reads and answers threads one after the other.
func TestMisskeyShortLimits(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		if m.in.Unlimited == "" {
			t.Skip("the server has no such limits")
		}
		limited := m.in.NewLimitedAccount(t)
		c, err := m.connectKey(limited.Token)
		must(t, err)
		note := m.mustPost(c, public("a question"))
		for range 4 {
			_, err := m.ReadThread(t.Context(), m.actor, c.ID, note.ID, "")
			must(t, err)
		}
		reply := public("an answer")
		reply.ReplyID = note.ID
		for range 3 {
			m.mustPost(c, reply)
		}
		thread, err := m.ReadThread(t.Context(), m.actor, c.ID, note.ID, "")
		must(t, err)
		if n := len(thread.Replies.Items); n != 3 {
			t.Errorf("got %d replies, want 3", n)
		}

		// What is too much stays an error that names the limit, and comes
		// soon.
		var limits atomic.Int32
		var asking sync.WaitGroup
		start := time.Now()
		for range 40 {
			asking.Go(func() {
				_, err := m.ReadThread(t.Context(), m.actor, c.ID, note.ID, "")
				if errors.Is(err, misskey.ErrRateLimited) {
					limits.Add(1)
				} else if err != nil {
					t.Error(err)
				}
			})
		}
		asking.Wait()
		if limits.Load() == 0 || time.Since(start) > 15*time.Second {
			t.Errorf("%d of 40 met the limit, after %v", limits.Load(), time.Since(start))
		}
	})
}
