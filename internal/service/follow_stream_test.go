package service_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"mikao/internal/config"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

// followed collects what is told, on lines like "n00001" and "missed".
type followed struct {
	t     *testing.T
	told  chan string
	ended chan error
	stop  context.CancelFunc
}

func newFollowed(t *testing.T, run func(context.Context, func(missed bool, ids []string)) error) *followed {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	f := &followed{t, make(chan string, 5000), make(chan error, 1), stop}
	go func() {
		f.ended <- run(ctx, func(missed bool, ids []string) {
			if missed {
				f.told <- "missed"
			}
			for _, id := range ids {
				f.told <- id
			}
		})
	}()
	return f
}

func (f *streaming) follow(c service.Connection, actor service.Actor, since string) *followed {
	return newFollowed(f.t, func(ctx context.Context, tell func(bool, []string)) error {
		return f.FollowTimeline(ctx, actor, c.ID, service.TimelineHome, since, func(arrived service.Followed[misskey.Note]) error {
			tell(arrived.Missed, noteIDs(arrived.Items))
			return nil
		})
	})
}

func (f *followed) want(what string, want ...string) {
	f.t.Helper()
	for i, one := range want {
		select {
		case got := <-f.told:
			if got != one {
				f.t.Fatalf("%s: got %s as number %d, want %v", what, got, i+1, want)
			}
		case err := <-f.ended:
			f.t.Fatalf("%s: it has ended: %v", what, err)
		case <-time.After(forLong):
			f.t.Fatalf("%s: waited in vain for %s", what, one)
		}
	}
	select {
	case got := <-f.told:
		f.t.Errorf("%s: got %s too", what, got)
	case <-time.After(50 * time.Millisecond):
	}
}

func (f *followed) wantEnd(want error) {
	f.t.Helper()
	select {
	case err := <-f.ended:
		wantError(f.t, "the end", err, want)
	case <-time.After(forLong):
		f.t.Error("it does not end")
	}
}

func (f *streaming) isLive() {
	f.t.Helper()
	soon(f.t, "the timeline is live", func() bool {
		_, channels := f.server.Watched()
		return slices.Contains(channels, "homeTimeline")
	})
	time.Sleep(50 * time.Millisecond) // It asks for what came before.
}

// hasBegun waits until a list is followed from what it has now. It is looked at
// first, and again once the stream is live.
func (f *streaming) hasBegun(endpoint string) {
	f.t.Helper()
	looked := 0
	soon(f.t, "it has looked twice", func() bool {
		for _, call := range f.server.Calls() {
			if call == endpoint {
				looked++
			}
		}
		return looked >= 2
	})
	time.Sleep(50 * time.Millisecond) // for the answer
}

func (f *streaming) post(n int) []string {
	notes := make([]misskeytest.FakeNote, n)
	for i := range notes {
		notes[i] = misskeytest.FakeNote{By: "uma", Text: "Hello"}
	}
	return f.server.AddNotes(notes...)
}

func TestFollowTimeline(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	f.post(5)
	before := f.countAudit()
	following := f.follow(c, commandLine, "")
	f.hasBegun("notes/timeline")
	following.want("what was there before")
	following.want("new ones", f.post(3)...)

	// A note of another server can have an older id.
	f.server.AddNotes(misskeytest.FakeNote{ID: "n00002a", By: "uma", Host: "far.example", Text: "late"})
	following.want("a late one", "n00002a")

	// A gap is caught up, in order and without doubles.
	f.server.SetStreaming(false)
	f.server.EndStreams(0)
	soon(t, "it is down", func() bool { open, _ := f.server.Streams(); return open == 0 })
	missed := f.post(250)
	f.server.SetStreaming(true)
	following.want("the missed ones", missed...)
	following.want("the next", f.post(1)...)

	// All that was one use of the account.
	if n := f.countAudit() - before; n != 1 {
		t.Errorf("%d entries in the audit log", n)
	}
	following.stop()
	following.wantEnd(context.Canceled)
}

func TestFollowTimelineSince(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	ids := f.post(5)
	f.follow(c, f.as, ids[1]).want("since the second", ids[2:]...)

	err := f.FollowTimeline(t.Context(), f.as, c.ID, "x", "", nil)
	wantInputError(t, "a wrong name", err, "timeline", "must be")
	err = f.FollowTimeline(t.Context(), f.as, c.ID, service.TimelineHome, "?", nil)
	wantInputError(t, "a wrong id", err, "since", "is not the id")
	if n := f.countAudit(); n != 2 { // the user and the connection
		t.Errorf("%d entries in the audit log", n)
	}
	f.server.Fail("notes/local-timeline", misskeytest.FakeFailure{Status: 400, Code: "LTL_DISABLED"})
	wantError(t, "a timeline that is off", f.FollowTimeline(t.Context(), f.as, c.ID, service.TimelineLocal, "", nil), service.ErrTimelineOff)
}

func TestFollowEmptyTimeline(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	following := f.follow(c, f.as, "")
	f.hasBegun("notes/timeline")
	following.want("the first", f.post(1)...)
}

func TestFollowAfterLongGap(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	f.post(1)
	following := f.follow(c, f.as, "")
	f.hasBegun("notes/timeline")
	f.server.SetStreaming(false)
	f.server.EndStreams(0)
	soon(t, "it is down", func() bool { open, _ := f.server.Streams(); return open == 0 })
	var missed []string
	for range 13 {
		missed = append(missed, f.post(100)...)
	}
	f.server.SetStreaming(true)
	want := append(slices.Clone(missed[:1000]), "missed")
	following.want("a thousand, and the newest", append(want, missed[1200:]...)...)
	following.want("the next", f.post(1)...)
}

func TestFollowWhileServerFails(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	f.post(1)
	following := f.follow(c, f.as, "")
	f.hasBegun("notes/timeline")
	f.server.Fail("notes/timeline", misskeytest.FakeFailure{Status: 500})
	f.server.SetStreaming(false)
	f.server.EndStreams(0)
	soon(t, "it is down", func() bool { open, _ := f.server.Streams(); return open == 0 })
	missed := f.post(2)
	f.server.SetStreaming(true)
	f.isLive()
	following.want("while the server fails")
	f.server.Fail("notes/timeline", misskeytest.FakeFailure{})
	following.want("afterwards", missed...)
}

func TestFollowEndsWithAccess(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	f.post(1)
	following := f.follow(c, commandLine, "")
	f.hasBegun("notes/timeline")
	// It goes on with another key.
	_, err := f.ReplaceKey(t.Context(), f.as, c.ID, config.NewSecret(f.server.AddKey("ali")))
	must(t, err)
	soon(t, "another stream", func() bool { open, opened := f.server.Streams(); return open == 1 && opened == 2 })
	f.isLive()
	following.want("with another key", f.post(1)...)
	_, err = f.DisableConnection(t.Context(), f.as, c.ID)
	must(t, err)
	following.wantEnd(service.ErrDisabled)

	stopped := errors.New("no more")
	_, err = f.EnableConnection(t.Context(), commandLine, c.ID)
	must(t, err)
	ended := make(chan error)
	go func() {
		ended <- f.FollowTimeline(t.Context(), f.as, c.ID, service.TimelineHome, "", func(service.Followed[misskey.Note]) error { return stopped })
	}()
	f.isLive()
	f.post(1)
	wantError(t, "the caller wants no more", <-ended, stopped)
}

func TestFollowNotifications(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	note := f.post(1)[0]
	reaction := misskeytest.FakeNotification{For: "ali", Type: "reaction", By: "uma", NoteID: note, Reaction: "x"}
	f.server.Notify(reaction)
	following := newFollowed(t, func(ctx context.Context, tell func(bool, []string)) error {
		return f.FollowNotifications(ctx, commandLine, c.ID, func(arrived service.Followed[service.NotificationGroup]) error {
			var ids []string
			for _, g := range arrived.Items {
				ids = append(ids, fmt.Sprintf("%s of %d", g.Members[0].ID, len(g.Members)))
			}
			tell(arrived.Missed, ids)
			return nil
		})
	})
	// What it finds by looking is grouped.
	f.hasBegun("i/notifications")
	f.server.Notify(reaction, reaction)
	following.want("one by one", "m00002 of 1", "m00003 of 1")
	f.server.SetStreaming(false)
	f.server.EndStreams(0)
	soon(t, "it is down", func() bool { open, _ := f.server.Streams(); return open == 0 })
	f.server.Notify(reaction, reaction, misskeytest.FakeNotification{For: "ali", Type: "test"})
	f.server.SetStreaming(true)
	following.want("together", "m00005 of 2", "m00006 of 1")
	following.stop()
	following.wantEnd(context.Canceled)
	if f.server.Unread("ali") != 6 {
		t.Error("some were marked as read")
	}
}
