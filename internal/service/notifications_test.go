package service_test

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

type notified = misskeytest.FakeNotification

// notifying is a fixture with an account that gets notifications.
type notifying struct {
	*connected
	alice service.User
	actor service.Actor
	c     service.Connection
	key   string
}

func newNotifying(t *testing.T) *notifying {
	t.Helper()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, key := f.connect(alice, f.server, "ali")
	return &notifying{f, alice, service.AsUser(alice.ID), c, key}
}

func (n *notifying) read(r service.NotificationsRequest) service.NotificationPage {
	n.t.Helper()
	page, err := n.ReadNotifications(n.t.Context(), n.actor, n.c.ID, r)
	must(n.t, err)
	return page
}

func (n *notifying) mark(seen string) service.ReadMark {
	n.t.Helper()
	mark, err := n.MarkNotificationsRead(n.t.Context(), n.actor, n.c.ID, &seen)
	must(n.t, err)
	return mark
}

func (n *notifying) wantUnread(what string, want int) {
	n.t.Helper()
	if got := n.server.Unread("ali"); got != want {
		n.t.Errorf("%s: %d are unread, want %d", what, got, want)
	}
}

func groupIDs(page service.NotificationPage) []string {
	ids := []string{}
	for _, g := range page.Groups {
		ids = append(ids, g.Members[0].ID)
	}
	return ids
}

func follows(n int) []notified {
	list := make([]notified, n)
	for i := range list {
		list[i] = notified{For: "ali", Type: "follow", By: fmt.Sprint("f", i)}
	}
	return list
}

func TestNotificationsPaging(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	page := n.read(service.NotificationsRequest{})
	if len(page.Groups) != 0 || page.Older != "" || page.Newest != "" || page.Unread == nil || *page.Unread != 0 {
		t.Errorf("without any: got %+v", page)
	}
	id := n.server.Notify(follows(5)...)
	n.server.Notify(notified{For: "bo", Type: "follow", By: "uma"})
	n.server.Calls()
	page = n.read(service.NotificationsRequest{Limit: 2})
	wantIDs(t, "newest", groupIDs(page), id[4], id[3])
	if page.Newest != id[4] || *page.Unread != 5 {
		t.Errorf("got %+v", page)
	}
	calls := n.server.Calls()
	slices.Sort(calls)
	wantIDs(t, "calls for the first page", calls, "i", "i/notifications")
	page = n.read(service.NotificationsRequest{Limit: 2, Until: page.Older})
	wantIDs(t, "older", groupIDs(page), id[2], id[1])
	if page.Unread != nil {
		t.Errorf("an older part tells of %d unread ones", *page.Unread)
	}
	wantIDs(t, "calls for another page", n.server.Calls(), "i/notifications")
	page = n.read(service.NotificationsRequest{Limit: 2, Until: page.Older})
	wantIDs(t, "oldest", groupIDs(page), id[0])
	if end := n.read(service.NotificationsRequest{Until: page.Older}); len(end.Groups) != 0 || end.Older != "" {
		t.Errorf("the end: got %+v", end)
	}
	n.wantUnread("after reading", 5)
}

// Misskey counts notifications that it does not show. A page of nothing
// else must not look like the end.
func TestHiddenNotifications(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	id := n.server.Notify(follows(1)...)
	for range 30 {
		n.server.Notify(notified{For: "ali", Type: "receiveFollowRequest", By: "uma", Hidden: true})
	}
	page := n.read(service.NotificationsRequest{})
	wantIDs(t, "beyond the hidden ones", groupIDs(page), id[0])
	if *page.Unread != 31 {
		t.Errorf("got %d unread ones", *page.Unread)
	}
	if mark := n.mark(page.Newest); !mark.Marked || len(mark.Newer.Groups) != 0 {
		t.Errorf("got %+v", mark)
	}
	n.wantUnread("with hidden ones on top", 0)
}

func TestNotificationsAreGrouped(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	n.server.SetEmojis(map[string]string{"cat": "https://media.example/cat.png", "dog": "https://media.example/dog.png", "name": "https://media.example/name.png"})
	n.server.AddNotes(
		misskeytest.FakeNote{ID: "n1", By: "ali", Text: "mine :dog:", More: map[string]any{
			"reactionEmojis": map[string]string{"fox@remote.example": "https://remote.example/fox.png"},
		}},
		misskeytest.FakeNote{ID: "n2", By: "ali", Text: "other"},
		misskeytest.FakeNote{ID: "r1", By: "uma", RenoteID: "n1"},
		misskeytest.FakeNote{ID: "r2", By: "vic", RenoteID: "n1"},
		misskeytest.FakeNote{ID: "r3", By: "vic", RenoteID: "n2"},
		misskeytest.FakeNote{ID: "a1", By: "uma", Text: "answer", ReplyID: "n1"},
	)
	reaction := func(by, note, reaction string) notified {
		return notified{For: "ali", Type: "reaction", By: by, NoteID: note, Reaction: reaction}
	}
	id := n.server.Notify(
		reaction("uma", "n1", ":cat:"),
		notified{For: "ali", Type: "reply", By: "uma", NoteID: "a1"},
		reaction("uma", "n2", "👍"),
		reaction("vic", "n1", ":cat@.:"),
		reaction("wim", "n1", ":fox@remote.example:"),
		reaction("xia", "n1", ":gone:"),
		notified{For: "ali", Type: "renote", By: "uma", NoteID: "r1"},
		notified{For: "ali", Type: "renote", By: "vic", NoteID: "r2"},
		notified{For: "ali", Type: "renote", By: "vic", NoteID: "r3"},
		notified{For: "ali", Type: "follow", By: "uma"},
		notified{For: "ali", Type: "follow", By: "vic"},
	)
	n.server.Calls()
	found := n.read(service.NotificationsRequest{})
	wantIDs(t, "groups", groupIDs(found), id[10], id[9], id[8], id[7], id[5], id[2], id[1], id[0])
	emojis := 0
	for _, call := range n.server.Calls() {
		if call == "emojis" {
			emojis++
		}
	}
	if emojis != 1 {
		t.Errorf("the emoji were asked for %d times", emojis)
	}

	items := api.NewNotificationPage(found).Items
	by := func(n api.Notification) (names []string) {
		for _, u := range n.By {
			names = append(names, u.User.Username+" "+u.Reaction+" "+u.ReactionURL)
		}
		return names
	}
	renotes, reactions := items[3], items[4]
	wantIDs(t, "renoted by", by(renotes), "vic  ", "uma  ")
	if renotes.Note.ID != "n1" || renotes.Note.Text != "mine :dog:" || renotes.Note.Emojis["dog"] == "" {
		t.Errorf("a renote shows %+v, want the original", renotes.Note)
	}
	wantIDs(t, "reactions", by(reactions), "xia :gone: ",
		"wim :fox@remote.example: https://remote.example/fox.png", "vic :cat@.: https://media.example/cat.png")
	if reactions.Note.ID != "n1" || items[6].Note.ID != "a1" || items[0].Note != nil {
		t.Errorf("got %+v", items)
	}
}

// A user or note may be missing for any type, and a type unknown.
func TestNotificationsWithGaps(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	for _, kind := range append(slices.Clone(misskey.NotificationTypes), "inventedTomorrow") {
		n.server.Notify(notified{For: "ali", Type: string(kind)}, notified{For: "ali", Type: string(kind)})
	}
	n.server.Notify(notified{For: "ali", Type: "inventedTomorrow", More: map[string]any{"message": 7}})
	items := api.NewNotificationPage(n.read(service.NotificationsRequest{Limit: 100})).Items
	if len(items) != 2*len(misskey.NotificationTypes)+3 {
		t.Errorf("got %d", len(items))
	}
	if items[0].Type != api.NotificationOther || items[0].MisskeyType != "inventedTomorrow" || items[0].By == nil {
		t.Errorf("got %+v", items[0])
	}
}

func TestMarkNotificationsRead(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	n.server.AddNotes(misskeytest.FakeNote{ID: "n1", By: "ali", Text: "mine"})
	reaction := func(by string) notified {
		return notified{For: "ali", Type: "reaction", By: by, NoteID: "n1", Reaction: "👍"}
	}
	first := n.server.Notify(reaction("uma"))[0]
	seen := n.read(service.NotificationsRequest{}).Newest

	// This one would be in the same group as the one that was seen.
	second := n.server.Notify(reaction("vic"))[0]
	n.server.Calls()
	mark := n.mark(seen)
	if mark.Marked || mark.Newer.Newest != second {
		t.Errorf("with a newer one: got %+v", mark)
	}
	wantIDs(t, "newer", groupIDs(mark.Newer), second)
	wantIDs(t, "calls", n.server.Calls(), "i/notifications")
	n.wantUnread("with a newer one", 2)

	// One arrives between the look and the mark, and is told of.
	var third string
	n.server.Before("notifications/mark-all-as-read", func() { third = n.server.Notify(reaction("wim"))[0] })
	mark = n.mark(second)
	if !mark.Marked || mark.Newer.Newest != third {
		t.Errorf("with one in between: got %+v", mark)
	}
	n.wantUnread("with one in between", 0)

	fourth := n.server.Notify(reaction("xia"), reaction("yan"))
	mark = n.mark(third)
	wantIDs(t, "the newest first", groupIDs(mark.Newer), fourth[1])
	n.server.Calls()
	if mark = n.mark(fourth[1]); !mark.Marked || len(mark.Newer.Groups) != 0 {
		t.Errorf("got %+v", mark)
	}
	wantIDs(t, "calls", n.server.Calls(), "i/notifications", "notifications/mark-all-as-read", "i/notifications")
	if first >= second {
		t.Fatal("the fake server's ids are out of order")
	}
}

// What Misskey has marked is not reported as a failure.
func TestMarkNotificationsReadWithoutTheLastLook(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	id := n.server.Notify(follows(1)...)[0]
	n.server.Before("notifications/mark-all-as-read", func() {
		n.server.Fail("i/notifications", misskeytest.FakeFailure{Status: http.StatusTooManyRequests, Code: "RATE_LIMIT_EXCEEDED"})
	})
	if mark := n.mark(id); !mark.Marked || !mark.Unchecked {
		t.Errorf("got %+v", mark)
	}
	n.wantUnread("without the last look", 0)

	// Before the mark, it is one.
	id = n.server.Notify(follows(1)...)[0]
	_, err := n.MarkNotificationsRead(t.Context(), n.actor, n.c.ID, &id)
	wantError(t, "without the first look", err, misskey.ErrRateLimited)
	n.wantUnread("without the first look", 1)
}

func TestMarkNotificationsReadWithoutSeeingAny(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	// Misskey counts it but does not show it.
	n.server.Notify(notified{For: "ali", Type: "receiveFollowRequest", By: "uma", Hidden: true})
	if mark := n.mark(""); !mark.Marked {
		t.Errorf("got %+v", mark)
	}
	n.wantUnread("hidden ones only", 0)

	id := n.server.Notify(follows(2)...)
	mark := n.mark("")
	wantIDs(t, "after none", groupIDs(mark.Newer), id[1], id[0])
	if mark.Marked || mark.Newer.Older != id[0] {
		t.Errorf("got %+v", mark)
	}
	n.wantUnread("after none", 2)

	mark, err := n.MarkNotificationsRead(t.Context(), n.actor, n.c.ID, nil)
	if err != nil || !mark.Marked {
		t.Errorf("whatever they are: got %+v, %v", mark, err)
	}
	n.wantUnread("whatever they are", 0)
}

func TestNotificationsFailures(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	bob := service.AsUser(n.add("bob", authz.User).ID)
	_, err := n.ReadNotifications(t.Context(), bob, n.c.ID, service.NotificationsRequest{})
	wantError(t, "somebody else reads", err, service.ErrNotFound)
	seen := "a/b"
	_, err = n.MarkNotificationsRead(t.Context(), n.actor, n.c.ID, &seen)
	wantInputError(t, "seen", err, "seen", "")
	seen = ""
	_, err = n.MarkNotificationsRead(t.Context(), bob, n.c.ID, &seen)
	wantError(t, "somebody else marks", err, service.ErrNotFound)
	for field, r := range map[string]service.NotificationsRequest{"limit": {Limit: 101}, "until": {Until: "../i"}} {
		_, err = n.ReadNotifications(t.Context(), n.actor, n.c.ID, r)
		wantInputError(t, field, err, field, "")
	}
	if calls := n.server.Calls(); len(calls) != 0 {
		t.Errorf("the server was asked %v", calls)
	}

	// Without the number, the page is still of use.
	n.server.Fail("i", misskeytest.FakeFailure{Status: http.StatusInternalServerError})
	if page := n.read(service.NotificationsRequest{}); page.Unread != nil {
		t.Errorf("got %d unread ones", *page.Unread)
	}
	n.server.Fail("i", misskeytest.FakeFailure{})

	n.server.Notify(follows(1)...)
	id := n.read(service.NotificationsRequest{}).Newest
	n.server.Fail("notifications/mark-all-as-read", misskeytest.FakeFailure{Status: http.StatusForbidden, Code: "PERMISSION_DENIED"})
	_, err = n.MarkNotificationsRead(t.Context(), n.actor, n.c.ID, &id)
	wantError(t, "no permission", err, misskey.ErrPermissionMissing)

	n.server.Notify(notified{For: "ali", Type: "app", More: map[string]any{"body": "the key is " + n.key}})
	_, err = n.ReadNotifications(t.Context(), n.actor, n.c.ID, service.NotificationsRequest{})
	wantError(t, "the key in an answer", err, misskey.ErrNotMisskey)
	n.server.Revoke(n.key)
	_, err = n.ReadNotifications(t.Context(), n.actor, n.c.ID, service.NotificationsRequest{})
	wantError(t, "revoked", err, misskey.ErrKeyRefused)
	n.wantState(n.c.ID, "invalid")
}

func TestNotificationsAreRecordedForTheCommandLine(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	last := func() (action string) {
		n.scan(&action, "SELECT action FROM audit_log ORDER BY id DESC LIMIT 1")
		return action
	}
	_, err := n.ReadNotifications(t.Context(), commandLine, n.c.ID, service.NotificationsRequest{})
	must(t, err)
	if got := last(); got != "connection.read_notifications" {
		t.Errorf("recorded %s", got)
	}
	_, err = n.MarkNotificationsRead(t.Context(), commandLine, n.c.ID, nil)
	must(t, err)
	if got := last(); got != "connection.mark_notifications_read" {
		t.Errorf("recorded %s", got)
	}
}

func (n *notifying) count() map[string]int {
	n.t.Helper()
	counts, err := n.CountUnread(n.t.Context(), n.actor)
	must(n.t, err)
	found := map[string]int{}
	for _, c := range counts {
		found[c.Connection.Username] = -1
		if c.Count != nil {
			found[c.Connection.Username] = *c.Count
		}
	}
	return found
}

func TestCountUnread(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	n.cache(redistest.New(t), slog.New(slog.DiscardHandler))
	n.connect(n.alice, n.other, "bo")
	off, _ := n.connect(n.alice, n.server, "off")
	_, err := n.DisableConnection(t.Context(), n.actor, off.ID)
	must(t, err)
	_, gone := n.connect(n.alice, n.server, "gone")
	n.connect(n.add("bob", authz.User), n.server, "his")
	n.server.Revoke(gone)
	n.server.Notify(follows(3)...)
	n.server.Calls()
	n.other.Calls()

	want := map[string]int{"ali": 3, "bo": 0, "gone": -1}
	if got := n.count(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	n.server.Calls()
	n.other.Calls()
	// Again, from the cache; the refused key is not used any more.
	want = map[string]int{"ali": 3, "bo": 0}
	if got := n.count(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if calls := append(n.server.Calls(), n.other.Calls()...); len(calls) != 0 {
		t.Errorf("the servers were asked %v", calls)
	}
	n.mark(n.read(service.NotificationsRequest{}).Newest)
	if got := n.count()["ali"]; got != 0 {
		t.Errorf("%d are unread after marking", got)
	}

	_, err = n.CountUnread(t.Context(), commandLine)
	wantError(t, "the command line", err, service.ErrNotAllowed)
}

// A slow server holds up neither the numbers of other accounts nor any
// page, and only a few calls go on after nobody waits any more.
func TestCountUnreadOfSlowServers(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	release := make(chan struct{})
	var slow atomic.Bool
	var running, most atomic.Int32
	var fake *misskeytest.Fake
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if slow.Load() && r.URL.Path == "/api/i" {
			most.Store(max(most.Load(), running.Add(1)))
			defer running.Add(-1)
			select {
			case <-release:
			case <-r.Context().Done():
			}
		}
		fake.ServeHTTP(w, r)
	}))
	fake = misskeytest.NewFakeAt(server.Listener.Addr().String(), t.Errorf)
	server.Start()
	t.Cleanup(server.Close)
	n.guard = misskeytest.Guard(t, n.server, n.other, fake)
	n.cache(redistest.New(t), slog.New(slog.DiscardHandler))
	var slowest service.Connection
	for i := range service.CountsPerUser - 1 {
		slowest, _ = n.connect(n.alice, fake, fmt.Sprint("slow", i))
	}
	slow.Store(true)
	n.server.Notify(follows(2)...)

	start := time.Now()
	counted := make(chan map[string]int)
	go func() { counted <- n.count() }()
	n.read(service.NotificationsRequest{})
	if took := time.Since(start); took > time.Second {
		t.Errorf("a page of another account took %v", took)
	}
	if got := <-counted; got["ali"] != 2 || got["slow0"] != -1 {
		t.Errorf("got %v", got)
	}
	if took := time.Since(start); took > 2*service.CountWait {
		t.Errorf("counting took %v", took)
	}

	slow.Store(false)
	for i := range 3 {
		n.connect(n.alice, fake, fmt.Sprint("more", i))
	}
	slow.Store(true)
	n.count()
	if got := most.Load(); got != service.CountsPerUser {
		t.Errorf("%d calls at once, want %d", got, service.CountsPerUser)
	}
	// The list of a slow account does not wait long for its number either.
	start = time.Now()
	page, err := n.ReadNotifications(t.Context(), n.actor, slowest.ID, service.NotificationsRequest{})
	must(t, err)
	if took := time.Since(start); took > 2*service.CountWait || page.Unread != nil {
		t.Errorf("the notifications took %v: %+v", took, page)
	}
	// Their answers are there the next time.
	close(release)
	for end := time.Now().Add(15 * time.Second); n.count()["more2"] != 0; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("a server was never asked")
		}
	}
}

func TestFollowRequestsAreTold(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	for _, want := range []bool{true, false} {
		n.server.Set(n.key, misskeytest.FakeKey{ID: "idali", Username: "ali", Permissions: misskeytest.Permissions, FollowRequests: want})
		n.server.Calls()
		counts, err := n.CountUnread(t.Context(), n.actor)
		must(t, err)
		if len(counts) != 1 || counts[0].FollowRequests == nil || *counts[0].FollowRequests != want {
			t.Errorf("got %+v, want %v", counts, want)
		}
		wantIDs(t, "calls", n.server.Calls(), "i")
		if page := n.read(service.NotificationsRequest{}); page.FollowRequests == nil || *page.FollowRequests != want {
			t.Errorf("got %+v, want %v", page, want)
		}
	}
	n.server.Fail("i", misskeytest.FakeFailure{Status: http.StatusInternalServerError})
	if page := n.read(service.NotificationsRequest{}); page.FollowRequests != nil {
		t.Errorf("got %+v, want it unknown", page)
	}
}

func TestCountUnreadKeepsFailures(t *testing.T) {
	t.Parallel()
	n := newNotifying(t)
	n.cache(redistest.New(t), slog.New(slog.DiscardHandler))
	n.connect(n.alice, n.other, "bo")
	n.other.SetDown(true)
	for range 3 {
		if got := n.count(); got["bo"] != -1 || got["ali"] != 0 {
			t.Errorf("got %v", got)
		}
	}
	// A read is repeated once.
	if calls := n.other.Calls(); len(calls) > 2 {
		t.Errorf("a server that is down was asked %v", calls)
	}
}

func TestNotificationsSince(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	c, _ := f.connect(alice, f.server, "ali")
	of := func(kind string) misskeytest.FakeNotification {
		return misskeytest.FakeNotification{For: "ali", Type: kind}
	}
	ids := f.server.Notify(of("test"), of("test"), of("login"))
	read := func(since string) (service.NotificationPage, error) {
		return f.ReadNotifications(t.Context(), service.AsUser(alice.ID), c.ID, service.NotificationsRequest{Since: since, Limit: 1})
	}
	page, err := read(ids[0])
	must(t, err)
	if len(page.Groups) != 2 || page.Groups[0].Members[0].ID != ids[2] || page.Newest != ids[2] || page.Older != "" || page.Unread != nil {
		t.Errorf("got %+v", page)
	}
	page, err = read(ids[2])
	must(t, err)
	if len(page.Groups) != 0 || page.Newest != "" {
		t.Errorf("after the last: got %+v", page)
	}
	_, err = read("?")
	wantInputError(t, "a wrong id", err, "since", "is not the id")
	_, err = f.ReadNotifications(t.Context(), service.AsUser(alice.ID), c.ID, service.NotificationsRequest{Since: ids[0], Until: ids[2]})
	wantInputError(t, "both", err, "since", "cannot be combined")
}
