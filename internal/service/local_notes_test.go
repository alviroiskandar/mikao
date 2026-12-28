package service_test

import (
	"log/slog"
	"net/http"
	"slices"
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

// A note that was made is made, but its author learns at once who sees it.
func TestOtherAudienceThanAskedFor(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	followers := local("x")
	followers.Visibility = misskey.VisibilityFollowers
	for name, test := range map[string]struct {
		post  service.Post
		makes map[string]any
		says  []string
	}{
		"as asked for":      {local("x"), nil, nil},
		"leaves":            {local("x"), map[string]any{"localOnly": false}, []string{"does not stay"}},
		"leaves, no field":  {local("x"), map[string]any{"localOnly": nil}, []string{"does not stay"}},
		"stays":             {public("x"), map[string]any{"localOnly": true}, []string{"keeps the note to itself"}},
		"narrower":          {public("x"), map[string]any{"visibility": "home"}, []string{`"home" now, and not "public"`}},
		"wider":             {followers, map[string]any{"visibility": "public"}, []string{`"public" now, and not "followers"`}},
		"both":              {followers, map[string]any{"visibility": "home", "localOnly": false}, []string{"does not stay", `"home"`}},
		"unknown":           {public("x"), map[string]any{"visibility": "<all>"}, []string{"does not know", `not "public"`}},
		"not described":     {public("x"), map[string]any{"visibility": nil}, nil},
		"nor who wrote it":  {local("x"), map[string]any{"localOnly": false, "user": map[string]any{}}, []string{"does not stay"}},
		"both as asked for": {followers, nil, nil},
	} {
		f.server.SetMaking(test.makes)
		before, key := len(f.server.Posts()), service.NewSubmissionKey()
		times := []string{"", ", asked again"} // The first answer may have got lost.
		if name == "stays" || name == "nor who wrote it" {
			// Then nothing tells whether it had to stay because of another
			// note, or the note cannot be read.
			times = times[:1]
		}
		for _, time := range times {
			posted, err := f.Post(t.Context(), actor, c.ID, key, test.post)
			must(t, err)
			if (posted.Warning == "") != (test.says == nil) || strings.Contains(posted.Warning, "<") {
				t.Errorf("%s%s: got %q", name, time, posted.Warning)
			}
			for _, says := range test.says {
				if !strings.Contains(posted.Warning, says) {
					t.Errorf("%s%s: got %q, want %q", name, time, posted.Warning, says)
				}
			}
		}
		if n := len(f.server.Posts()) - before; n != 1 {
			t.Errorf("%s: %d notes were posted", name, n)
		}
	}

	note := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "local", More: map[string]any{"localOnly": true}})[0]
	reply := public("x")
	reply.ReplyID = note
	f.server.SetMaking(nil)
	key := service.NewSubmissionKey()
	for range 2 {
		posted, err := f.Post(t.Context(), actor, c.ID, key, reply)
		if err != nil || posted.Warning != "" {
			t.Errorf("a reply that has to stay: got %q, %v", posted.Warning, err)
		}
	}
	f.server.SetMaking(map[string]any{"localOnly": false})
	posted, err := f.Renote(t.Context(), actor, c.ID, service.NewSubmissionKey(), note, "")
	if err != nil || !strings.Contains(posted.Warning, "does not stay") {
		t.Errorf("a renote: got %q, %v", posted.Warning, err)
	}
}

func TestScheduledPostForOthers(t *testing.T) {
	t.Parallel()
	p := newPlanned(t)
	made := p.schedule(p.c, inAnHour(), local("x"))
	p.server.SetMaking(map[string]any{"localOnly": false})
	p.moveTo(made, time.Second)
	p.settled()
	got := p.want("posted", made, service.ScheduledPosted, service.ProblemOtherAudience)
	if got.NoteID == "" || !strings.Contains(got.ProblemDetail, "does not stay") {
		t.Errorf("got %+v", got)
	}
	problems := func(want int) {
		t.Helper()
		counts, err := p.CountScheduledProblems(t.Context(), p.actor)
		if err != nil || counts[p.c.ID] != want {
			t.Errorf("got %v, %v, want %d", counts, err, want)
		}
	}
	problems(1)
	// It comes before later ones, or its owner might not find it.
	p.server.SetMaking(nil)
	p.moveTo(p.schedule(p.c, inAnHour(), public("later")), time.Second)
	p.settled()
	list, err := p.ListScheduled(t.Context(), p.actor, p.c.ID)
	if err != nil || len(list.Posted) != 2 || list.Posted[0].ID != made.ID {
		t.Errorf("got %+v, %v", list, err)
	}
	// It is posted, whatever its owner says.
	_, err = p.ResolveScheduled(t.Context(), p.actor, p.c.ID, made.ID, 0, false)
	wantError(t, "not posted", err, service.ErrScheduledPosted)
	_, err = p.ResolveScheduled(t.Context(), p.actor, p.c.ID, made.ID, got.Version-1, true)
	wantError(t, "another version", err, service.ErrScheduledChanged)
	_, err = p.ResolveScheduled(t.Context(), p.actor, p.c.ID, made.ID, got.Version, true)
	must(t, err)
	now := p.want("known", made, service.ScheduledPosted, "")
	if now.NoteID != got.NoteID || !now.ChangedAt.Equal(got.ChangedAt) {
		t.Errorf("got %+v, want it like %+v", now, got)
	}
	problems(0)
	_, err = p.ResolveScheduled(t.Context(), p.actor, p.c.ID, made.ID, 0, true)
	wantError(t, "again", err, service.ErrScheduledPosted)
	p.settled()
	wantPosts(t, "once", p.server, "ali: x", "ali: later")
}

// Where notes cannot stay on their server, those in channels do not either.
func TestReplyOutsideOfAChannel(t *testing.T) {
	t.Parallel()
	f := newConnected(t)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	id := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "in a channel", More: map[string]any{
		"visibility": "home", "channel": map[string]string{"id": "c", "name": "Cooking"},
	}})[0]
	composer, err := f.ReadComposer(t.Context(), actor, c.ID, id, "")
	must(t, err)
	if got := composer.Target; len(got.Visibilities) != 1 || !got.LocalOnly || len(got.Recipients) != 0 {
		t.Errorf("in the channel: got %+v", got)
	}
	reply := service.Post{Text: "x", Visibility: misskey.VisibilitySpecified, ReplyID: id}
	send := func() error {
		_, err := f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), reply)
		return err
	}
	f.cache(nil, slog.New(slog.DiscardHandler))
	f.server.Fail("endpoint", misskeytest.FakeFailure{Status: http.StatusBadGateway})
	wantError(t, "not known", send(), misskey.ErrUnavailable)
	f.cache(nil, slog.New(slog.DiscardHandler))
	f.server.Fail("endpoint", misskeytest.FakeFailure{})
	f.server.SetIgnoring("localOnly")
	composer, err = f.ReadComposer(t.Context(), actor, c.ID, id, "")
	must(t, err)
	if got := composer.Target; len(got.Visibilities) != 3 || got.LocalOnly || !slices.Equal(recipientNames(composer), []string{"uma"}) {
		t.Errorf("outside: got %+v", got)
	}
	must(t, send())
	reply.Visibility = misskey.VisibilityPublic
	wantInputError(t, "wider than the note", send(), "visibility", "wider")
	if posts := f.server.Posts(); len(posts) != 1 || posts[0].Visibility != "specified" || posts[0].LocalOnly {
		t.Errorf("got %+v", posts)
	}
}

// What a server said a moment ago does not count here either: one that puts
// the reply into the channel would show it to everybody.
func TestReplyToAChannelAfterAnUpgrade(t *testing.T) {
	t.Parallel()
	f := newCached(t, nil)
	alice := f.add("alice", authz.User)
	actor := service.AsUser(alice.ID)
	c, _ := f.connect(alice, f.server, "ali")
	id := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "in a channel", More: map[string]any{
		"channel": map[string]string{"id": "c", "name": "Cooking"},
	}})[0]
	f.server.SetIgnoring("localOnly")
	_, err := f.ReadComposer(t.Context(), actor, c.ID, "", "")
	must(t, err)
	f.server.SetIgnoring()
	reply := service.Post{Text: "secret", Visibility: misskey.VisibilitySpecified, ReplyID: id}
	_, err = f.Post(t.Context(), actor, c.ID, service.NewSubmissionKey(), reply)
	wantInputError(t, "direct", err, "visibility", "channel")
	wantPosts(t, "nothing", f.server)
}
