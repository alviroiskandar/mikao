package service_test

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/mastodontest"
	"mikao/internal/misskey"
	"mikao/internal/redistest"
	"mikao/internal/service"
)

// live is a reading whose server streams.
type live struct {
	*reading
	log *lines
}

func newLive(t *testing.T, change func(*service.StreamTimes)) *live {
	t.Helper()
	f := newWithMastodon(t)
	f.mastodon.SetStreaming(true)
	times, log := patient, &lines{}
	times.Confirm = 50 * time.Millisecond // longer than the server takes to end a subscription
	if change != nil {
		change(&times)
	}
	f.Service = f.process(service.WithRedis(redistest.New(t), quiet()), service.WithStreams(slog.New(slog.NewTextHandler(log, nil)), times))
	t.Cleanup(f.CloseStreams)
	alice := f.add("alice", authz.User)
	f.mastodon.SetAccount("ali", mastodontest.FakeAccount{ID: "1", Username: "ali"})
	c, token := f.connectMastodon(alice, f.mastodon, "ali")
	f.mastodon.Calls()
	return &live{&reading{f, service.AsUser(alice.ID), c, token}, log}
}

func (f *live) open(names ...service.TimelineName) reader {
	f.t.Helper()
	st, err := f.OpenStream(f.t.Context(), f.owner, f.c.ID, service.ActionConnectionReadTimeline, nil)
	must(f.t, err)
	f.t.Cleanup(st.Close)
	r := reader{Stream: st, t: f.t}
	must(f.t, r.Follow(names...))
	// One is for the notifications. The number of unread ones can come between.
	var early []service.StreamEvent
	for live := 0; live <= len(names); {
		ctx, cancel := context.WithTimeout(f.t.Context(), forLong)
		e, err := r.Next(ctx)
		cancel()
		must(f.t, err)
		if e.Kind == service.StreamLive {
			live++
		} else {
			early = append(early, e)
		}
	}
	r.early = &early
	return r
}

func (f *live) wantNames(what string, want ...string) {
	f.t.Helper()
	soon(f.t, what, func() bool {
		_, _, names := f.mastodon.Streams()
		return slices.Equal(names, want)
	})
}

func TestMastodonStreamTells(t *testing.T) {
	t.Parallel()
	f := newLive(t, nil)
	r := f.open(service.TimelineHome)
	f.wantNames("one stream has all of the account", "user")
	if e := r.next(service.StreamUnread); e.Unread != 0 {
		t.Errorf("got %+v", e)
	}
	wantError(t, "a timeline that the server has not", r.Follow(service.TimelineSocial), service.ErrNoTimeline)

	first := f.mastodon.AddStatuses(status{By: "bob", HTML: "<p>Hello</p>"})[0]
	reply := f.mastodon.AddStatuses(status{By: "eve", HTML: "<p>Hi</p>", ReplyTo: first})[0]
	hidden := f.mastodon.AddStatuses(status{By: "eve", HTML: "secret", More: map[string]any{"filtered": mastodontest.Filtered("No", "hide", "home")}})[0]
	f.mastodon.Calls()
	f.mastodon.TellStatus("user", "update", first)
	if e := r.next(service.StreamNote); e.Note.ID != first || *e.Note.Text != "Hello" || e.Timeline != service.TimelineHome {
		t.Errorf("got %+v", e)
	}
	f.wantCalls("a post")
	f.mastodon.TellStatus("user", "update", hidden)
	f.mastodon.TellStatus("user", "update", reply)
	if e := r.next(service.StreamNote); e.Note.ID != reply || e.Note.Reply == nil || *e.Note.Reply.Text != "Hello" {
		t.Errorf("got %+v", e.Note)
	}
	f.wantCalls("a reply", "/api/v1/statuses")

	// An edited post is read again, and a deleted one is gone.
	must(t, r.Watch(first, reply))
	f.mastodon.TellStatus("user", "status.update", first)
	if e := r.next(service.StreamNoteChanged); e.NoteID != first || e.Note == nil {
		t.Errorf("got %+v", e)
	}
	f.mastodon.TellStatus("user", "delete", reply)
	if e := r.next(service.StreamNoteDeleted); e.NoteID != reply {
		t.Errorf("got %+v", e)
	}
}

func TestMastodonStreamNotifies(t *testing.T) {
	t.Parallel()
	f := newLive(t, nil)
	r := f.open()
	r.next(service.StreamUnread)
	post := f.mastodon.AddStatuses(status{By: "ali", HTML: "mine"})[0]
	ids := f.mastodon.Notify(
		mastodontest.FakeNotification{Type: "favourite", By: "bob", Status: post},
		mastodontest.FakeNotification{Type: "reblog", By: "bob", Status: post},
		mastodontest.FakeNotification{Type: "follow_request", By: "eve"},
	)
	for i, id := range ids {
		f.mastodon.TellNotification(id)
		if e := r.next(service.StreamNotification); e.Notification.Members[0].ID != id {
			t.Errorf("got %+v", e.Notification)
		}
		if e := r.next(service.StreamUnread); e.Unread != i+1 || e.FollowRequests != (i == 2) {
			t.Errorf("after %d: got %+v", i+1, e)
		}
	}
	// They can come in another order than that of their ids.
	ids = append(ids, f.mastodon.Notify(slices.Repeat([]mastodontest.FakeNotification{{Type: "follow", By: "bob"}}, 3)...)...)
	for _, i := range []int{4, 5, 3} {
		f.mastodon.TellNotification(ids[i])
	}
	for i := 3; i < 6; i++ {
		if e := r.next(service.StreamNotification); e.Notification.Members[0].ID != ids[i] {
			t.Errorf("got %s, want %s", e.Notification.Members[0].ID, ids[i])
		}
	}
	r.next(service.StreamUnread)

	// Nothing tells that they are read, so mikao asks at once.
	f.mastodon.AskToFollow("eve")
	mark, err := f.MarkNotificationsRead(t.Context(), f.owner, f.c.ID, &ids[5])
	if err != nil || !mark.Marked {
		t.Errorf("got %+v, %v", mark, err)
	}
	for {
		if e := r.next(service.StreamUnread); e.Unread == 0 && e.FollowRequests {
			break
		}
	}
}

// What a public stream sends is the same for everybody.
func TestMastodonPublicStreams(t *testing.T) {
	t.Parallel()
	f := newLive(t, nil)
	r := f.open(service.TimelineLocal, service.TimelineGlobal)
	f.wantNames("both", "public", "public:local", "user")
	may := func(who string, automatic, manual []string) map[string]any {
		return map[string]any{"quote_approval": map[string]any{"automatic": automatic, "manual": manual, "current_user": who}}
	}
	posts := f.mastodon.AddStatuses(
		status{By: "bob", HTML: "a", More: may("automatic", []string{"public"}, nil)},
		status{By: "bob", HTML: "b", More: may("manual", nil, []string{"public"})},
		status{By: "bob", HTML: "c", More: may("denied", []string{"followers"}, nil)},
		status{By: "ali", HTML: "d", More: may("automatic", nil, nil)},
	)
	quotes := f.mastodon.AddStatuses(
		status{By: "eve", HTML: "look", Quotes: posts[0]},
		status{By: "eve", HTML: "look", Quotes: posts[0]},
		status{By: "eve", HTML: "look", Quotes: posts[0]},
	)
	for i, want := range []misskey.Quotable{misskey.QuotableYes, misskey.QuotableAsks, misskey.QuotableNo, misskey.QuotableYes} {
		f.mastodon.TellStatus("public", "update", posts[i])
		if e := r.next(service.StreamNote); e.Timeline != service.TimelineGlobal || e.Note.Extra.Quotable != want {
			t.Errorf("got %q for %+v", e.Note.Extra.Quotable, e.Note)
		}
	}

	// Whether the account may see a quoted post, only the server knows.
	f.mastodon.Calls()
	f.mastodon.TellStatus("public:local", "update", quotes[0])
	if e := r.next(service.StreamNote); e.Timeline != service.TimelineLocal || e.Note.Renote == nil || e.Note.Extra.Unchecked {
		t.Errorf("got %+v", e.Note)
	}
	f.wantCalls("a quote", "/api/v1/statuses")
	f.mastodon.Fail("/api/v1/statuses", 500)
	f.mastodon.TellStatus("public:local", "update", quotes[1])
	if e := r.next(service.StreamNote); e.Note.Renote != nil || e.Note.Extra.QuoteState != misskey.QuoteUnavailable {
		t.Errorf("without an answer: got %+v", e.Note)
	}
	f.mastodon.Fail("/api/v1/statuses", 0)
	f.mastodon.Before("/api/v1/statuses", func() { f.mastodon.DeleteStatus(quotes[2]) })
	f.mastodon.TellStatus("public:local", "update", quotes[2])
	r.nothing(service.StreamNote)

	// Away and back at once: the server ends the old subscription late, and
	// ignores a new one until then.
	must(t, r.Follow(service.TimelineGlobal))
	time.Sleep(5 * time.Millisecond)
	must(t, r.Follow(service.TimelineLocal, service.TimelineGlobal))
	r.live(service.TimelineLocal)
	time.Sleep(50 * time.Millisecond)
	f.wantNames("it is there again", "public", "public:local", "user")
	f.mastodon.TellStatus("public:local", "update", posts[0])
	r.next(service.StreamNote)
}

// Nothing tells of favourites and boosts, so mikao looks from time to time.
func TestMastodonLooksAgain(t *testing.T) {
	t.Parallel()
	f := newLive(t, func(times *service.StreamTimes) { times.Look = 40 * time.Millisecond })
	r := f.open(service.TimelineHome)
	posts := f.mastodon.AddStatuses(status{By: "bob", HTML: "a"}, status{By: "bob", HTML: "b"})
	boost := f.mastodon.AddStatuses(status{By: "eve", Boosts: posts[0]})[0]
	must(t, r.Watch(posts[0], posts[1], boost))
	told := map[string]bool{}
	for len(told) < 2 {
		told[r.next(service.StreamNoteChanged).NoteID] = true
	}
	if told[boost] {
		t.Error("a boost was told")
	}
	r.nothing(service.StreamNoteChanged)

	_, err := f.React(t.Context(), f.owner, f.c.ID, posts[1], "\u2764")
	must(t, err)
	if e := r.next(service.StreamNoteChanged); e.NoteID != posts[1] || e.Note.MyReaction == "" {
		t.Errorf("got %+v", e)
	}
	// Somebody who opens the page later may have an older state.
	second := f.open(service.TimelineHome)
	must(t, second.Watch(posts[1]))
	if e := second.next(service.StreamNoteChanged); e.NoteID != posts[1] {
		t.Errorf("got %+v", e)
	}
	f.mastodon.DeleteStatus(posts[1])
	if e := r.next(service.StreamNoteDeleted); e.NoteID != posts[1] {
		t.Errorf("got %+v", e)
	}
	f.mastodon.Calls()
	time.Sleep(200 * time.Millisecond)
	if calls := f.mastodon.Calls(); slices.Contains(calls, "/api/v1/statuses/"+posts[1]) || slices.Contains(calls, "/api/v1/statuses/"+boost) {
		t.Errorf("it goes on asking: %v", calls)
	}
}

func TestMastodonStreamAndTheToken(t *testing.T) {
	t.Parallel()
	f := newLive(t, nil)
	r := f.open(service.TimelineHome)
	f.mastodon.Revoke(f.token)
	wantError(t, "a revoked token", r.ends(), service.ErrKeyInvalid)
	c, err := f.GetConnection(t.Context(), f.owner, f.c.ID)
	if err != nil || c.State != service.StateInvalid {
		t.Errorf("got %v, %v", c.State, err)
	}
	if strings.Contains(f.log.String(), f.token) {
		t.Errorf("the log has the token:\n%s", f.log)
	}
}

func (f *live) followHome(since string) *followed {
	return newFollowed(f.t, func(ctx context.Context, tell func(bool, []string)) error {
		return f.FollowTimeline(ctx, f.owner, f.c.ID, service.TimelineHome, since, func(arrived service.Followed[misskey.Note]) error {
			tell(arrived.Missed, noteIDs(arrived.Items))
			return nil
		})
	})
}

// looked waits until each path was asked for so many times.
func (f *live) looked(times int, paths ...string) {
	f.t.Helper()
	calls := map[string]int{}
	soon(f.t, "it looks", func() bool {
		for _, call := range f.mastodon.Calls() {
			calls[call]++
		}
		return !slices.ContainsFunc(paths, func(path string) bool { return calls[path] < times })
	})
}

func (f *live) post(n int) (posts []string) {
	for range n {
		posts = append(posts, f.mastodon.AddStatuses(status{By: "bob", HTML: "x"})...)
	}
	return posts
}

func TestMastodonFollowsAcrossABreak(t *testing.T) {
	t.Parallel()
	f := newLive(t, func(times *service.StreamTimes) {
		times.Retry, times.RetryMax = 100*time.Millisecond, 200*time.Millisecond
	})
	f.post(3)
	home := f.followHome("")
	notifications := newFollowed(t, func(ctx context.Context, tell func(bool, []string)) error {
		return f.FollowNotifications(ctx, f.owner, f.c.ID, func(arrived service.Followed[service.NotificationGroup]) error {
			for _, group := range arrived.Items {
				tell(false, []string{group.Members[0].ID})
			}
			return nil
		})
	})
	// Both look at first, and once more when the stream is live.
	f.looked(2, "/api/v1/timelines/home", "/api/v1/notifications")
	time.Sleep(50 * time.Millisecond)
	tellAll := func(ids []string) {
		for _, id := range ids {
			f.mastodon.TellStatus("user", "update", id)
		}
	}
	posts := f.post(3)
	tellAll(posts)
	home.want("new ones", posts...)

	f.mastodon.EndStreams()
	missed := f.post(45) // more than a part
	heard := f.mastodon.Notify(slices.Repeat([]mastodontest.FakeNotification{{Type: "follow", By: "bob"}}, 2)...)
	home.want("after a break", missed...)
	notifications.want("after a break", heard...)
	posts = f.post(2)
	tellAll(append([]string{missed[44]}, posts...))
	home.want("and then", posts...)
	// The ids get longer: this one is "10", after "8" and "9".
	later := f.mastodon.Notify(mastodontest.FakeNotification{Type: "follow", By: "eve"})
	f.mastodon.TellNotification(heard[1])
	f.mastodon.TellNotification(later[0])
	notifications.want("and then", later...)
	home.stop()
	home.wantEnd(context.Canceled)
	notifications.stop()
	notifications.wantEnd(context.Canceled)
}

// The server sends at once what happens, before mikao takes the stream for live.
// If that was told then, what came during the break would count as told as well.
func TestMastodonTellsNothingBeforeItIsLive(t *testing.T) {
	t.Parallel()
	f := newLive(t, func(times *service.StreamTimes) { times.Confirm = time.Second })
	told := newFollowed(t, func(ctx context.Context, tell func(bool, []string)) error {
		return f.FollowNotifications(ctx, f.owner, f.c.ID, func(arrived service.Followed[service.NotificationGroup]) error {
			for _, group := range arrived.Items {
				tell(false, []string{group.Members[0].ID})
			}
			return nil
		})
	})
	f.looked(2, "/api/v1/notifications")
	f.mastodon.EndStreams()
	missed := f.mastodon.Notify(mastodontest.FakeNotification{Type: "follow", By: "bob"})
	soon(t, "another stream is asked for", func() bool {
		_, opened, names := f.mastodon.Streams()
		return opened == 2 && len(names) == 1
	})
	early := f.mastodon.Notify(mastodontest.FakeNotification{Type: "follow", By: "eve"})
	f.mastodon.TellNotification(early[0])
	told.want("both", missed[0], early[0])
}

// A server can work without its streams. mikao asks then, and does not say that
// it hears of everything.
func TestMastodonWithoutStreams(t *testing.T) {
	t.Parallel()
	f := newLive(t, func(times *service.StreamTimes) { times.Look = 50 * time.Millisecond })
	f.mastodon.SetStreaming(false)
	st, err := f.OpenStream(t.Context(), f.owner, f.c.ID, service.ActionConnectionReadTimeline, nil)
	must(t, err)
	defer st.Close()
	r := reader{Stream: st, t: t}
	must(t, r.Follow(service.TimelineHome))
	r.nothing(service.StreamLive)

	f.mastodon.Calls()
	home := f.followHome(f.post(2)[1])
	f.looked(2, "/api/v1/timelines/home")
	home.want("nothing yet")
	home.want("new ones", f.post(3)...)
	f.mastodon.Fail("/api/v1/timelines/home", 502)
	missed := f.post(2)
	time.Sleep(100 * time.Millisecond)
	f.mastodon.Fail("/api/v1/timelines/home", 0)
	home.want("after a failure", missed...)

	// It is there after all.
	f.mastodon.SetStreaming(true)
	r.live(service.TimelineHome)
	posts := f.post(1)
	f.mastodon.TellStatus("user", "update", posts[0])
	home.want("by the stream", posts...)
	home.stop()
	home.wantEnd(context.Canceled)
}

// An address that cannot be used is like no stream.
func TestMastodonStreamElsewhere(t *testing.T) {
	t.Parallel()
	f := newLive(t, nil)
	f.second.SetStreaming(true)
	f.mastodon.StreamAt("ws://" + f.second.Host)
	st, err := f.OpenStream(t.Context(), f.owner, f.c.ID, service.ActionConnectionReadTimeline, nil)
	must(t, err)
	defer st.Close()
	// That one does not know the token. The account is fine, says its server.
	soon(t, "it is tried again", func() bool {
		calls := 0
		for _, call := range f.second.Calls() {
			if call != "/api/v1/streaming" {
				t.Errorf("the other host was asked for %s", call)
			}
			calls++
		}
		return calls > 0
	})
	reader{Stream: st, t: t}.nothing(service.StreamLive)
	c, err := f.GetConnection(t.Context(), f.owner, f.c.ID)
	if err != nil || c.State != service.StateActive {
		t.Errorf("got %v, %v", c.State, err)
	}
}
