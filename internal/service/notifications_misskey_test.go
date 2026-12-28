//go:build misskey

package service_test

import (
	"slices"
	"testing"

	"mikao/internal/api"
	"mikao/internal/service"
)

func TestMisskeyReadNotifications(t *testing.T) {
	eachMisskey(t, func(t *testing.T, m *onMisskey) {
		c, err := m.connectKey(m.account.Token)
		must(t, err)
		uma, vic := m.in.NewAccount(t), m.in.NewAccount(t)
		call := func(token, endpoint string, params, out any) {
			t.Helper()
			must(t, m.in.Call(t.Context(), token, endpoint, params, out))
		}
		theirs := func(token string, params map[string]any) string {
			t.Helper()
			var created struct {
				CreatedNote struct{ ID string }
			}
			call(token, "notes/create", params, &created)
			return created.CreatedNote.ID
		}
		// Reading them has a tight limit, unlike their number.
		unread := func(n int) {
			t.Helper()
			eventually(t, "unread notifications", func() bool {
				counts, err := m.CountUnread(t.Context(), m.actor)
				must(t, err)
				return len(counts) == 1 && counts[0].Count != nil && *counts[0].Count == n
			})
		}
		read := func(r service.NotificationsRequest) api.NotificationPage {
			t.Helper()
			page, err := m.ReadNotifications(t.Context(), m.actor, c.ID, r)
			must(t, err)
			return api.NewNotificationPage(page)
		}
		mark := func(seen string) api.ReadMark {
			t.Helper()
			mark, err := m.MarkNotificationsRead(t.Context(), m.actor, c.ID, &seen)
			must(t, err)
			return api.NewReadMark(mark)
		}
		user := func(id string) map[string]string { return map[string]string{"userId": id} }
		expect := 1 // about the token of the test
		happens := func(run func()) {
			t.Helper()
			run()
			expect++
			unread(expect)
		}
		unread(expect)

		// One after the other, since the order is checked.
		n := m.post(map[string]any{"text": "mine"})
		at := "@" + m.account.Username
		var reply, quote string
		happens(func() { call(uma.Token, "following/create", user(m.account.ID), nil) })
		happens(func() { theirs(uma.Token, map[string]any{"text": at + " hello"}) })
		happens(func() { reply = theirs(uma.Token, map[string]any{"text": "a reply", "replyId": n}) })
		happens(func() { quote = theirs(uma.Token, map[string]any{"text": "a quote", "renoteId": n}) })
		for _, who := range []string{uma.Token, vic.Token} {
			happens(func() { theirs(who, map[string]any{"renoteId": n}) })
		}
		for _, who := range []string{uma.Token, vic.Token} {
			happens(func() {
				call(who, "notes/reactions/create", map[string]string{"noteId": n, "reaction": "👍"}, nil)
			})
		}
		happens(func() {
			m.post(map[string]any{"text": "?", "poll": map[string]any{"choices": []string{"a", "b"}, "expiredAfter": 1000}})
		})
		call(m.account.NativeToken, "i/update", map[string]bool{"isLocked": true}, nil)
		happens(func() { call(vic.Token, "following/create", user(m.account.ID), nil) })
		call(vic.NativeToken, "i/update", map[string]bool{"isLocked": true}, nil)
		happens(func() {
			call(m.account.Token, "following/create", user(vic.ID), nil)
			call(vic.Token, "following/requests/accept", user(m.account.ID), nil)
		})
		happens(func() {
			call(m.account.Token, "notifications/create", map[string]string{"header": "Backup", "body": "done"}, nil)
		})
		happens(func() { call(m.account.NativeToken, "notifications/test-notification", nil, nil) })

		page := read(service.NotificationsRequest{Limit: 50})
		if page.Unread == nil || *page.Unread != expect {
			t.Errorf("got %v unread ones, want %d", page.Unread, expect)
		}
		if page.FollowRequests == nil || !*page.FollowRequests {
			t.Error("nothing tells of the follow request")
		}
		var types []string
		found := map[string]api.Notification{}
		for _, item := range page.Items {
			types = append(types, string(item.Type))
			found[string(item.Type)] = item
		}
		if want := []string{
			"test", "app", "followRequestAccepted", "receiveFollowRequest", "pollEnded", "reaction",
			"renote", "quote", "reply", "mention", "follow", "createToken",
		}; !slices.Equal(types, want) {
			t.Errorf("got %v, want %v", types, want)
		}
		by := func(kind string) (ids []string) {
			for _, who := range found[kind].By {
				ids = append(ids, who.User.ID)
			}
			return ids
		}
		wantIDs(t, "reacted by", by("reaction"), vic.ID, uma.ID)
		wantIDs(t, "renoted by", by("renote"), vic.ID, uma.ID)
		wantIDs(t, "followed by", by("follow"), uma.ID)
		wantIDs(t, "requested by", by("receiveFollowRequest"), vic.ID)
		for kind, id := range map[string]string{"reaction": n, "renote": n, "reply": reply, "quote": quote} {
			if note := found[kind].Note; note == nil || note.ID != id {
				t.Errorf("%s: got the note %+v, want %s", kind, note, id)
			}
		}
		if got := found["app"]; got.Subject != "Backup" || got.Text != "done" {
			t.Errorf("got %+v", got)
		}
		if got := found["reaction"].By; got[0].Reaction != "👍" {
			t.Errorf("got %+v", got)
		}
		if older := read(service.NotificationsRequest{Until: found["mention"].ID, Limit: 1}); len(older.Items) != 1 || older.Items[0].Type != "follow" {
			t.Errorf("before the mention: got %+v", older.Items)
		}

		// Reading has marked nothing, nor does marking an old state.
		unread(expect)
		if got := mark(found["app"].ID); got.Marked || len(got.Newer.Items) != 1 || got.Newer.Items[0].Type != "test" {
			t.Errorf("got %+v, want what is newer", got)
		}
		unread(expect)
		if got := mark(*page.Newest); !got.Marked || len(got.Newer.Items) != 0 {
			t.Errorf("got %+v", got)
		}
		unread(0)

		// A request that was answered counts, and does not show.
		call(uma.Token, "following/delete", user(m.account.ID), nil)
		call(uma.Token, "following/create", user(m.account.ID), nil)
		unread(1)
		call(m.account.Token, "following/requests/reject", user(uma.ID), nil)
		page = read(service.NotificationsRequest{Limit: 1})
		if len(page.Items) == 0 || page.Items[0].Type != "test" || *page.Unread != 1 {
			t.Errorf("with an answered request: got %+v", page)
		}
		if got := mark(*page.Newest); !got.Marked {
			t.Errorf("got %+v", got)
		}
		unread(0)
	})
}
