package service_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/misskeytest"
	"mikao/internal/service"
)

const createNote = "notes/create"

func local(text string) service.Post {
	p := public(text)
	p.LocalOnly = true
	return p
}

// A note that is to stay on the server is sent only to one that says that
// it knows the wish.
func TestLocalNotes(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		change   func(*misskeytest.Fake)
		composer service.LocalNotes
		err      error
	}{
		"kept":         {func(*misskeytest.Fake) {}, service.LocalNotesKept, nil},
		"ignored":      {func(f *misskeytest.Fake) { f.SetIgnoring("localOnly") }, service.LocalNotesLeave, service.ErrLocalNotesLeave},
		"does not say": {func(f *misskeytest.Fake) { f.SetUntold(true) }, service.LocalNotesUnsure, service.ErrLocalNotesUnsure},
		"no answer": {func(f *misskeytest.Fake) {
			f.Fail("endpoint", misskeytest.FakeFailure{Status: http.StatusBadGateway})
		}, service.LocalNotesUnsure, misskey.ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newConnected(t)
			test.change(f.server)
			alice := f.add("alice", authz.User)
			actor := service.AsUser(alice.ID)
			c, _ := f.connect(alice, f.server, "ali")
			ids := f.server.AddNotes(
				misskeytest.FakeNote{By: "uma", Text: "local", More: map[string]any{"localOnly": true}},
				misskeytest.FakeNote{By: "uma", Text: "in a channel", More: map[string]any{
					"localOnly": true, "channel": map[string]string{"id": "c", "name": "Cooking"},
				}},
			)
			composer, err := f.ReadComposer(t.Context(), actor, c.ID, "", "")
			if err != nil || composer.LocalNotes != test.composer {
				t.Errorf("got %+v, %v", composer, err)
			}
			_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("for all"))
			must(t, err)

			key := service.NewSubmissionKey()
			posts := map[string]func() error{
				"note": func() error { _, err := f.Post(t.Context(), actor, c.ID, key, local("x")); return err },
				"reply": func() error {
					p := public("x")
					p.ReplyID = ids[0]
					_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), p)
					return err
				},
				"quote": func() error {
					p := public("x")
					p.QuoteID = ids[0]
					_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), p)
					return err
				},
				"reply in a channel": func() error {
					p := public("x")
					p.ReplyID = ids[1]
					_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), p)
					return err
				},
				"renote": func() error {
					_, err := f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), ids[0], "")
					return err
				},
			}
			want := 1
			for what, post := range posts {
				if err := post(); test.err == nil {
					must(t, err)
					want++
				} else {
					wantError(t, what, err, test.err)
				}
			}
			if n := len(f.server.Posts()); n != want {
				t.Errorf("%d notes were sent, want %d", n, want)
			}
			// Nothing was sent, so the draft is as good as before.
			if test.err != nil {
				_, err = f.Post(t.Context(), actor, c.ID, key, public("for all after all"))
				must(t, err)
			}
		})
	}
}

// Whoever does not ask for it causes no call.
func TestLocalNotesAreAskedForOnlyIfNeeded(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	f.server.Calls()
	_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), public("x"))
	must(t, err)
	if n := count(f.server.Calls(), "endpoint"); n != 0 {
		t.Errorf("a note for all took %d calls", n)
	}
	for range 3 {
		_, err := f.ReadComposer(t.Context(), actor, c.ID, "", "")
		must(t, err)
	}
	if n := count(f.server.Calls(), "endpoint"); n != 1 {
		t.Errorf("three composers took %d calls", n)
	}
	_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), local("x"))
	must(t, err)
	if calls := f.server.Calls(); count(calls, "endpoint") != 1 || calls[len(calls)-1] != createNote {
		t.Errorf("a note that stays took %v", calls)
	}
}

// What a server said a moment ago does not count once it was upgraded.
func TestLocalNotesAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	composer := func(want service.LocalNotes) {
		t.Helper()
		got, err := f.ReadComposer(t.Context(), actor, c.ID, "", "")
		if err != nil || got.LocalNotes != want {
			t.Errorf("got %v, %v, want %v", got.LocalNotes, err, want)
		}
	}
	composer(service.LocalNotesKept)
	f.server.SetIgnoring("localOnly")
	composer(service.LocalNotesKept)
	_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), local("x"))
	wantError(t, "lost", err, service.ErrLocalNotesLeave)
	composer(service.LocalNotesLeave)
	f.server.SetIgnoring()
	_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), local("x"))
	must(t, err)
	composer(service.LocalNotesKept)
	wantPosts(t, "the second", f.server, "ali: x")
}

func TestScheduledLocalNotes(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	schedule := func(post service.Post) (service.ScheduledPost, error) {
		return p.Schedule(t.Context(), p.actor, p.c.ID, service.NewSubmissionKey(), inAnHour(), contentOf(post))
	}
	sent := func(what string, made service.ScheduledPost, state service.ScheduledState, problem service.ScheduleProblem) {
		t.Helper()
		p.moveTo(made, time.Second)
		p.settled()
		got := p.want(what, made, state, problem)
		if problem != "" && got.Problem.Explain() == "" {
			t.Errorf("%s: nobody explains %s", what, problem)
		}
	}
	made, err := schedule(local("kept"))
	must(t, err)
	sent("kept", made, service.ScheduledPosted, "")

	lost, err := schedule(local("lost meanwhile"))
	must(t, err)
	untold, err := schedule(local("not told"))
	must(t, err)
	reply := public("a reply")
	reply.ReplyID = p.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "local", More: map[string]any{"localOnly": true}})[0]
	forced, err := schedule(reply)
	must(t, err)

	p.server.SetIgnoring("localOnly")
	_, err = schedule(local("x"))
	wantError(t, "scheduled", err, service.ErrLocalNotesLeave)
	_, err = p.EditScheduled(t.Context(), p.actor, p.c.ID, lost.ID, 0, inAnHour(), contentOf(local("changed")))
	wantError(t, "changed", err, service.ErrLocalNotesLeave)
	sent("lost", lost, service.ScheduledFailed, "local_notes_leave")
	sent("forced", forced, service.ScheduledFailed, "local_notes_leave")

	p.server.SetUntold(true)
	_, err = schedule(local("x"))
	wantError(t, "scheduled", err, service.ErrLocalNotesUnsure)
	sent("not told", untold, service.ScheduledFailed, "local_notes_unsure")

	// It may answer when the time has come.
	p.server.SetIgnoring()
	p.server.SetUntold(false)
	p.server.Fail("endpoint", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	late, err := schedule(local("late"))
	must(t, err)
	sent("down", late, service.ScheduledPending, "server_unavailable")
	wantPosts(t, "until now", p.server, "ali: kept")
	p.server.Fail("endpoint", misskeytest.FakeFailure{})
	p.exec("UPDATE scheduled_posts SET next_try_at = now() WHERE id = $1", late.ID)
	p.settled()
	p.want("back", late, service.ScheduledPosted, "")
	if text := service.ErrLocalNotesLeave.Error(); !strings.Contains(text, "not sent") {
		t.Errorf("got %q", text)
	}
}
