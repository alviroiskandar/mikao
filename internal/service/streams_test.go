package service_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskeytest"
	"mikao/internal/redistest"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// patient has times so long that nothing in a test happens because of
// them, but for what has to happen at once.
var patient = service.StreamTimes{
	Check: time.Hour, Linger: time.Hour, Retry: 20 * time.Millisecond, RetryMax: 100 * time.Millisecond, Stable: time.Hour,
	Ping: time.Hour, Answer: time.Hour, Settle: 10 * time.Millisecond, Pace: time.Millisecond, Again: 20 * time.Millisecond, Recount: time.Hour, Look: time.Hour, Confirm: 10 * time.Millisecond,
}

const forLong = 10 * time.Second

// lines is a log that several may write.
type lines struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// streaming is a mikao whose servers stream.
type streaming struct {
	*connected
	alice service.User
	as    service.Actor
	log   *lines
}

func newStreaming(t *testing.T, times service.StreamTimes) *streaming {
	t.Helper()
	f := newConnected(t)
	f.server.SetStreaming(true)
	f.other.SetStreaming(true)
	log := &lines{}
	f.Service = f.process(
		service.WithMisskey(f.guard, secret.NewKeyring(f.keyFile)),
		service.WithRedis(redistest.New(t), quiet()),
		service.WithStreams(slog.New(slog.NewTextHandler(log, nil)), times))
	// Before the pool and the servers are closed.
	t.Cleanup(f.CloseStreams)
	alice := f.add("alice", authz.User)
	return &streaming{f, alice, service.AsUser(alice.ID), log}
}

// reader is somebody with an open stream.
type reader struct {
	*service.Stream
	t *testing.T
	// early has what came while something else was waited for.
	early *[]service.StreamEvent
}

// Next is that of the stream, but first returns what came early.
func (r reader) Next(ctx context.Context) (service.StreamEvent, error) {
	if r.early == nil || len(*r.early) == 0 {
		return r.Stream.Next(ctx)
	}
	e := (*r.early)[0]
	*r.early = (*r.early)[1:]
	return e, nil
}

func (f *streaming) open(id uuid.UUID, check func(context.Context) error) reader {
	f.t.Helper()
	st, err := f.OpenStream(f.t.Context(), f.as, id, service.ActionConnectionReadTimeline, check)
	must(f.t, err)
	f.t.Cleanup(st.Close)
	return reader{Stream: st, t: f.t}
}

// home opens a stream of the home timeline and waits until it is live.
func (f *streaming) home(id uuid.UUID) reader {
	f.t.Helper()
	r := f.open(id, nil)
	must(f.t, r.Follow(service.TimelineHome))
	r.live(service.TimelineHome)
	return r
}

// next returns the next event of a kind.
func (r reader) next(kind service.StreamEventKind) service.StreamEvent {
	r.t.Helper()
	for {
		ctx, cancel := context.WithTimeout(r.t.Context(), forLong)
		e, err := r.Next(ctx)
		cancel()
		if err != nil {
			r.t.Fatalf("waiting for an event of the kind %d: %v", kind, err)
		}
		if e.Kind == kind {
			return e
		}
	}
}

func (r reader) live(name service.TimelineName) {
	r.t.Helper()
	for r.next(service.StreamLive).Timeline != name {
		continue
	}
}

// ends returns why the stream ends.
func (r reader) ends() error {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), forLong)
	defer cancel()
	for {
		if _, err := r.Next(ctx); err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				r.t.Error("the stream goes on")
			}
			return err
		}
	}
}

// nothing checks that no event of a kind comes soon.
func (r reader) nothing(kind service.StreamEventKind) {
	r.t.Helper()
	ctx, cancel := context.WithTimeout(r.t.Context(), 100*time.Millisecond)
	defer cancel()
	for {
		e, err := r.Next(ctx)
		if errors.Is(err, context.DeadlineExceeded) {
			return
		}
		if err != nil {
			r.t.Fatal(err)
		}
		if e.Kind == kind {
			r.t.Errorf("got %+v", e)
		}
	}
}

// soon waits for what other goroutines do.
func soon(t *testing.T, what string, done func() bool) {
	t.Helper()
	for end := time.Now().Add(forLong); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("waited in vain: %s", what)
		}
	}
}

func wantStreams(t *testing.T, server *misskeytest.Fake, open, opened int) {
	t.Helper()
	soon(t, fmt.Sprintf("%d streams of %d are open", open, opened), func() bool {
		nowOpen, soFar := server.Streams()
		return nowOpen == open && soFar == opened
	})
}

func TestTwoReadersShareAStream(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	first, second := f.home(c.ID), f.open(c.ID, nil)
	must(t, second.Follow(service.TimelineHome))
	second.live(service.TimelineHome)
	wantStreams(t, f.server, 1, 1)

	ids := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "Hello"})
	for _, r := range []reader{first, second} {
		if e := r.next(service.StreamNote); e.Note.ID != ids[0] || *e.Note.Text != "Hello" || e.Timeline != service.TimelineHome {
			t.Errorf("got %+v", e)
		}
	}

	// Each gets the timelines that it has asked for, and each note of them.
	must(t, second.Follow(service.TimelineHome, service.TimelineLocal))
	second.live(service.TimelineLocal)
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "for both"})
	first.next(service.StreamNote)
	in := []service.TimelineName{second.next(service.StreamNote).Timeline, second.next(service.StreamNote).Timeline}
	slices.Sort(in)
	if !slices.Equal(in, []service.TimelineName{service.TimelineHome, service.TimelineLocal}) {
		t.Errorf("the note came in %v", in)
	}
	must(t, second.Follow(service.TimelineLocal))
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "for ali", OnlyFor: "ali"})
	first.next(service.StreamNote)
	second.nothing(service.StreamNote)
	must(t, second.Follow())
	soon(t, "the local timeline is left", func() bool {
		_, channels := f.server.Watched()
		return slices.Equal(channels, []string{"homeTimeline", "main"})
	})
	second.Close()
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "Hello"})
	first.next(service.StreamNote)
	wantStreams(t, f.server, 1, 1)
}

// What is for one connection must never reach another one, not even one to
// the same server or the same account.
func TestStreamsAreApart(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	bob := f.add("bob", authz.User)
	ofAlice, _ := f.connect(f.alice, f.server, "ali")
	second, _ := f.connect(f.alice, f.server, "second")
	ofBob, _ := f.connect(bob, f.server, "ali") // the same account
	ali, other := f.home(ofAlice.ID), f.home(second.ID)
	if _, err := f.OpenStream(t.Context(), f.as, ofBob.ID, service.ActionConnectionReadTimeline, nil); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("the connection of another user: got %v", err)
	}
	admin := f.add("admin", authz.Superadmin)
	if _, err := f.OpenStream(t.Context(), service.AsUser(admin.ID), ofBob.ID, service.ActionConnectionReadTimeline, nil); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("for an administrator: got %v", err)
	}
	f.as = service.AsUser(bob.ID)
	bobs := f.home(ofBob.ID)
	wantStreams(t, f.server, 3, 3)

	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "for ali", OnlyFor: "ali"})
	f.server.Notify(misskeytest.FakeNotification{For: "second", Type: "test"})
	ali.next(service.StreamNote)
	bobs.next(service.StreamNote)
	other.next(service.StreamNotification)
	other.nothing(service.StreamNote)
	ali.nothing(service.StreamNotification)

	// When one ends, the other goes on.
	_, err := f.DisableConnection(t.Context(), commandLine, ofBob.ID)
	must(t, err)
	wantError(t, "of bob", bobs.ends(), service.ErrDisabledByAdministrator)
	wantStreams(t, f.server, 2, 3)
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "for ali", OnlyFor: "ali"})
	ali.next(service.StreamNote)
}

func TestStreamClosesAfterTheLastReader(t *testing.T) {
	t.Parallel()
	times := patient
	times.Linger = time.Second // The second reader has to be faster.
	f := newStreaming(t, times)
	c, _ := f.connect(f.alice, f.server, "ali")
	first := f.home(c.ID)
	first.Close()
	first.Close()
	second := f.home(c.ID) // The next page follows soon.
	time.Sleep(times.Linger + times.Linger/2)
	wantStreams(t, f.server, 1, 1)
	second.Close()
	wantStreams(t, f.server, 0, 1)
	f.home(c.ID)
	wantStreams(t, f.server, 1, 2)
}

// Each way of ending access ends the stream at once. The times are so long
// that only the message can do it; the changes are made by another process.
func TestAccessEndsStreams(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		do   func(f *streaming, by *service.Service, c service.Connection) error
		want error
	}{
		"disabled by the owner": {func(f *streaming, by *service.Service, c service.Connection) error {
			_, err := by.DisableConnection(f.t.Context(), f.as, c.ID)
			return err
		}, service.ErrDisabled},
		"disabled by an administrator": {func(f *streaming, by *service.Service, c service.Connection) error {
			_, err := by.DisableConnection(f.t.Context(), commandLine, c.ID)
			return err
		}, service.ErrDisabledByAdministrator},
		"removed": {func(f *streaming, by *service.Service, c service.Connection) error {
			_, err := by.RemoveConnection(f.t.Context(), commandLine, c.ID)
			return err
		}, service.ErrNotFound},
		"another key": {func(f *streaming, by *service.Service, c service.Connection) error {
			_, err := by.ReplaceKey(f.t.Context(), f.as, c.ID, config.NewSecret(f.server.AddKey("ali")))
			return err
		}, service.ErrKeyReplaced},
		"user disabled": {func(f *streaming, by *service.Service, _ service.Connection) error {
			_, err := by.DisableUser(f.t.Context(), commandLine, f.alice.ID)
			return err
		}, service.ErrNotAllowed},
		"user deleted": {func(f *streaming, by *service.Service, _ service.Connection) error {
			_, err := by.DeleteUser(f.t.Context(), commandLine, f.alice.ID)
			return err
		}, service.ErrNotAllowed},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newStreaming(t, patient)
			by := f.process(service.WithMisskey(f.guard, secret.NewKeyring(f.keyFile)), service.WithRedis(redistest.New(t), quiet()))
			c, _ := f.connect(f.alice, f.server, "ali")
			r := f.home(c.ID)
			must(t, test.do(f, by, c))
			// The user and the connection are deleted together. A check that
			// just runs may find the one but not the other.
			if err := r.ends(); name != "user deleted" || !errors.Is(err, service.ErrNotFound) {
				wantError(t, name, err, test.want)
			}
			wantStreams(t, f.server, 0, 1)
			if _, err := f.OpenStream(t.Context(), f.as, c.ID, service.ActionConnectionReadTimeline, nil); name != "another key" && err == nil {
				t.Error("another stream opens")
			}
		})
	}
}

// Without a message, the check that is made anyway finds out.
func TestAccessEndsWithoutAMessage(t *testing.T) {
	t.Parallel()
	times := patient
	times.Check = 50 * time.Millisecond
	f := newStreaming(t, times)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	silent := f.process(service.WithRedis(redistest.At(t, redistest.Silent(t)), quiet()))
	_, err := silent.DisableConnection(t.Context(), commandLine, c.ID)
	must(t, err)
	wantError(t, "disabled", r.ends(), service.ErrDisabledByAdministrator)
	wantStreams(t, f.server, 0, 1)
}

func TestCheckOfTheReader(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	var ended atomic.Bool
	var checks atomic.Int32
	r := f.open(c.ID, func(context.Context) error {
		checks.Add(1)
		if ended.Load() {
			return service.ErrNoSession
		}
		return nil
	})
	other := f.home(c.ID)
	soon(t, "the first check", func() bool { return checks.Load() > 0 })
	ended.Store(true)
	// Any reason makes it look.
	must(t, f.EndOtherSessions(t.Context(), f.as, uuid.New()))
	wantError(t, "the session has ended", r.ends(), service.ErrNoSession)
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "Hello"})
	other.next(service.StreamNote)
}

func TestStreamEndsWithoutTheDatabase(t *testing.T) {
	t.Parallel()
	times := patient
	times.Check = 50 * time.Millisecond
	f := newStreaming(t, times)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	f.pool.Close()
	if err := r.ends(); errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "cannot be found out") {
		t.Errorf("got %v", err)
	}
	wantStreams(t, f.server, 0, 1)
}

func TestStreamReconnects(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, key := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	must(t, r.Watch("n00001"))
	soon(t, "the note is watched", func() bool { notes, _ := f.server.Watched(); return len(notes) == 1 })

	f.server.SetStreaming(false)
	f.server.EndStreams(1012)
	r.next(service.StreamDown)
	missed := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "missed"})
	time.Sleep(300 * time.Millisecond) // It fails a few times.
	f.server.SetStreaming(true)
	r.live(service.TimelineHome)
	wantStreams(t, f.server, 1, 2)
	soon(t, "it asks for the same again", func() bool {
		notes, channels := f.server.Watched()
		return slices.Equal(notes, []string{"n00001"}) && slices.Equal(channels, []string{"homeTimeline", "main"})
	})
	// Whoever is told that it is live asks for what is missing.
	page, err := f.ReadTimeline(t.Context(), f.as, c.ID, service.TimelineHome, service.NotesRequest{})
	must(t, err)
	wantIDs(t, "after the gap", noteIDs(page.Notes), missed[0])
	next := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "next"})
	if e := r.next(service.StreamNote); e.Note.ID != next[0] {
		t.Errorf("got %+v", e.Note)
	}
	if text := f.log.String(); strings.Count(text, "has ended") != 1 || strings.Count(text, "is back") != 1 || strings.Contains(text, key) {
		t.Errorf("logged %s", text)
	}
}

func TestRefusedKeyEndsStreams(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, key := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	f.server.Revoke(key)
	f.server.EndStreams(1008)
	wantError(t, "revoked", r.ends(), service.ErrKeyInvalid)
	f.wantState(c.ID, "invalid")

	// Something in front of the server may refuse it for other reasons.
	c, _ = f.connect(f.alice, f.server, "second")
	r = f.home(c.ID)
	f.server.EndStreams(1008)
	r.next(service.StreamDown)
	r.live(service.TimelineHome)
	f.wantState(c.ID, "active")
	if text := f.log.String(); strings.Contains(text, key) {
		t.Errorf("logged %s", text)
	}
}

func TestSlowReader(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	slow, quick := f.home(c.ID), f.home(c.ID)
	got := make(chan int)
	go func() {
		n := 0
		for ; n < 1000; n++ {
			quick.next(service.StreamNote)
		}
		got <- n
	}()
	for range 1000 {
		f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: strings.Repeat("x", 100)})
		time.Sleep(100 * time.Microsecond)
	}
	if n := <-got; n != 1000 {
		t.Errorf("the quick one got %d notes", n)
	}
	wantError(t, "the slow one", slow.ends(), service.ErrStreamBehind)
	wantStreams(t, f.server, 1, 1)
	// They come back and catch up.
	f.home(c.ID)
}

func TestStreamLimits(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	var open []reader
	for range service.StreamsPerUser {
		open = append(open, f.open(c.ID, nil))
	}
	if _, err := f.OpenStream(t.Context(), f.as, c.ID, service.ActionConnectionReadTimeline, nil); !errors.Is(err, service.ErrTooManyStreams) {
		t.Errorf("one too many: got %v", err)
	}
	open[0].Close()
	f.open(c.ID, nil)
	wantStreams(t, f.server, 1, 1)
}

// Going through one's accounts must not leave a WebSocket for each.
func TestIdleStreamsMakeRoom(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	const more = 3
	_, err := f.ChangeSetting(t.Context(), commandLine, "connections-per-user", "100", nil)
	must(t, err)
	for i := range service.StreamsPerUser + more {
		c, _ := f.connect(f.alice, f.server, fmt.Sprintf("a%d", i))
		f.home(c.ID).Close()
	}
	soon(t, "the first ones close", func() bool {
		open, _ := f.server.Streams()
		return open <= service.StreamsPerUser
	})
}

func TestStreamedNotesAreComplete(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	f.server.SetEmojis(map[string]string{"cat": f.server.URL + "/cat.png"})
	c, key := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "a :cat:"})
	e := r.next(service.StreamNote)
	note := api.NewNote(*e.Note)
	if note.Emojis["cat"] != f.server.URL+"/cat.png" || !strings.HasPrefix(note.URL, f.server.URL) {
		t.Errorf("got %+v", note)
	}
	f.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "reaction", By: "uma", NoteID: note.ID, Reaction: ":cat:"})
	if n := api.NewNotification(*r.next(service.StreamNotification).Notification); n.By[0].ReactionURL != f.server.URL+"/cat.png" ||
		n.Note == nil || n.Note.ID != note.ID {
		t.Errorf("got %+v", n)
	}

	// A server that repeats the key is not listened to.
	f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "The key is " + key})
	soon(t, "it is logged", func() bool { return strings.Contains(f.log.String(), "repeats the key") })
	if text := f.log.String(); strings.Contains(text, key) {
		t.Errorf("logged %s", text)
	}
}

// What a stream sends was not checked for the reader, so a reply is asked for
// again.
func TestStreamedReplies(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	hidden := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "secret", OnlyFor: "bob"})[0]
	streamed := func(id string) {
		f.server.SendToStreams(fmt.Sprintf(`{"type":"channel","body":{"id":"homeTimeline1","type":"note","body":{
			"id":%q,"user":{"id":"iduma","username":"uma"},"text":"but this","replyId":%q,
			"reply":{"id":%q,"user":{"id":"iduma","username":"uma"},"text":"secret","files":[{"id":"f"}]}}}}`, id, hidden, hidden))
	}
	reply := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "but this", ReplyID: hidden})[0]
	check := func(what string) {
		t.Helper()
		e := r.next(service.StreamNote)
		note := api.NewNote(*e.Note)
		if note.ID != reply || note.Text != "but this" || note.Reply == nil || note.Reply.Note == nil ||
			!note.Reply.Note.Hidden || note.Reply.Note.Text != "" || len(note.Reply.Note.Files) != 0 {
			t.Errorf("%s: got %+v with %+v", what, note, note.Reply)
		}
		if strings.Contains(fmt.Sprintf("%+v", *e.Note.Reply), "secret") {
			t.Errorf("%s: it has %+v", what, e.Note.Reply)
		}
	}
	streamed(reply)
	check("read again")
	f.server.Fail("notes/show", misskeytest.FakeFailure{Status: 500})
	streamed(reply)
	check("the server fails")
	f.server.Fail("notes/show", misskeytest.FakeFailure{})
	f.server.DeleteNote(reply)
	streamed(reply)
	r.nothing(service.StreamNote)
}

// What a stream sends was not checked for the reader, so a renote is asked
// for again where the original may be hidden from the account.
func TestStreamedRenotes(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	hidden := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "secret", OnlyFor: "bob"})[0]
	for what, quote := range map[string]string{"a renote": "", "a quote": "see this"} {
		text := "null"
		if quote != "" {
			text = strconv.Quote(quote)
		}
		id := f.server.AddNotes(misskeytest.FakeNote{By: "vic", Text: quote, RenoteID: hidden})[0]
		streamed := func() {
			f.server.SendToStreams(fmt.Sprintf(`{"type":"channel","body":{"id":"homeTimeline1","type":"note","body":{
				"id":%q,"user":{"id":"idvic","username":"vic"},"text":%s,"visibility":"public","renoteId":%q,
				"renote":{"id":%q,"user":{"id":"iduma","username":"uma"},"text":"secret","visibility":"followers"}}}}`, id, text, hidden, hidden))
		}
		check := func(when string) {
			t.Helper()
			e := r.next(service.StreamNote)
			note := api.NewNote(*e.Note)
			if note.ID != id || note.Text != quote || note.Renote == nil || note.Renote.Note == nil || !note.Renote.Note.Hidden {
				t.Errorf("%s, %s: got %+v", what, when, note)
			}
			if text := e.Note.Renote.Text; text != nil {
				t.Errorf("%s, %s: it has the text %q", what, when, *text)
			}
		}
		check("hidden already") // This one was sent when it was added.
		f.server.Calls()
		streamed()
		check("read again")
		if calls := f.server.Calls(); !slices.Contains(calls, "notes/show") {
			t.Errorf("%s: the server was asked %v", what, calls)
		}
		f.server.Fail("notes/show", misskeytest.FakeFailure{Status: 500})
		streamed()
		check("the server fails")
		f.server.Fail("notes/show", misskeytest.FakeFailure{})
	}
}

func TestChangesOfNotes(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	second, _ := f.connect(f.alice, f.server, "second")
	ids := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "one"}, misskeytest.FakeNote{By: "uma", Text: "two"})
	r, other := f.open(c.ID, nil), f.open(c.ID, nil)
	must(t, r.Watch(ids[0]))
	must(t, r.Watch(ids...))
	must(t, other.Watch(ids[1]))
	watched := func(want ...string) {
		t.Helper()
		soon(t, fmt.Sprintf("%v are watched", want), func() bool {
			notes, _ := f.server.Watched()
			return slices.Equal(notes, want)
		})
	}
	watched(ids...)

	f.server.Calls()
	react := func(id string) {
		t.Helper()
		_, err := f.React(t.Context(), f.as, second.ID, id, "\U0001f44d")
		must(t, err)
	}
	react(ids[0])
	e := r.next(service.StreamNoteChanged)
	if note := api.NewNote(*e.Note); e.NoteID != ids[0] || len(note.Reactions) != 1 || note.Reactions[0].Count != 1 || note.Reactions[0].Mine {
		t.Errorf("got %+v", note)
	}
	other.nothing(service.StreamNoteChanged)

	// One stream does not end what another one wants.
	r.Unwatch(ids...)
	watched(ids[1])
	react(ids[1])
	other.next(service.StreamNoteChanged)
	must(t, f.DeleteNote(t.Context(), f.as, f.uma().ID, ids[1]))
	if e := other.next(service.StreamNoteDeleted); e.NoteID != ids[1] {
		t.Errorf("got %+v", e)
	}
	other.Close()
	watched()
	r.nothing(service.StreamNoteDeleted)
	if err := r.Watch(`x"}`); err == nil {
		t.Error("a wrong id: no error")
	}
}

// uma returns a connection for the author of the notes.
func (f *streaming) uma() service.Connection {
	f.t.Helper()
	c, _ := f.connect(f.alice, f.server, "uma")
	return c
}

// A popular note must not cause a call for each reaction.
func TestManyChangesOfANote(t *testing.T) {
	t.Parallel()
	times := patient
	times.Settle, times.Again = 100*time.Millisecond, 200*time.Millisecond
	f := newStreaming(t, times)
	c, _ := f.connect(f.alice, f.server, "ali")
	id := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "one"})[0]
	r := f.open(c.ID, nil)
	must(t, r.Watch(id))
	soon(t, "the note is watched", func() bool { notes, _ := f.server.Watched(); return len(notes) == 1 })
	f.server.Calls()
	began := time.Now()
	for range 50 {
		f.server.SendToStreams(`{"type":"noteUpdated","body":{"id":"` + id + `","type":"reacted","body":{}}}`)
		time.Sleep(10 * time.Millisecond)
	}
	r.next(service.StreamNoteChanged)
	time.Sleep(300 * time.Millisecond)
	calls := 0
	for _, endpoint := range f.server.Calls() {
		if endpoint == "notes/show" {
			calls++
		}
	}
	// On a busy host, it all takes longer.
	if most := int(time.Since(began)/times.Again) + 1; calls < 2 || calls > most {
		t.Errorf("%d calls, want 2 to %d", calls, most)
	}
}

func TestUnreadInStreams(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	f.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "test"})
	r := f.open(c.ID, nil)
	want := func(unread int, requests bool) {
		t.Helper()
		if e := r.next(service.StreamUnread); e.Unread != unread || e.FollowRequests != requests {
			t.Errorf("got %d, %v, want %d, %v", e.Unread, e.FollowRequests, unread, requests)
		}
	}
	want(1, false)
	f.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "test"})
	want(2, false)
	_, err := f.MarkNotificationsRead(t.Context(), f.as, c.ID, nil)
	must(t, err)
	want(0, false)
	f.server.AddUsers(misskeytest.FakeUser{Username: "uma"})
	f.server.AddFollowRequest("uma", "ali")
	want(0, true)
	// The server does not tell of a rejection.
	must(t, f.RejectFollowRequest(t.Context(), f.as, c.ID, service.UserRef{ID: "iduma"}))
	want(0, false)
	f.server.AddFollowRequest("uma", "ali")
	want(0, true)
	// Another reader hears at once how it is.
	r = f.open(c.ID, nil)
	want(0, true)
	// Nothing in a stream marks anything as read.
	f.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "test"})
	want(1, true)
	if f.server.Unread("ali") != 1 {
		t.Error("it was marked as read")
	}
}

// What the server does not tell of is found out after a while.
func TestUnreadIsAskedForAgain(t *testing.T) {
	t.Parallel()
	times := patient
	times.Recount = 50 * time.Millisecond
	f := newStreaming(t, times)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.open(c.ID, nil)
	r.next(service.StreamUnread)
	f.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "receiveFollowRequest", Hidden: true})
	if e := r.next(service.StreamUnread); e.Unread != 1 {
		t.Errorf("got %+v", e)
	}
	r.nothing(service.StreamUnread)
}

// Reading each note again must not take longer than they arrive, or the
// WebSocket would be closed again and again.
func TestManyReplies(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	ids := f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "secret"}, misskeytest.FakeNote{By: "uma", Text: "a reply", ReplyID: "n00001"})
	const replies = 200
	release := make(chan struct{})
	f.server.Before("notes/show", func() { <-release })
	for range replies {
		f.server.SendToStreams(fmt.Sprintf(`{"type":"channel","body":{"id":"homeTimeline1","type":"note","body":{
			"id":%q,"user":{"id":"iduma","username":"uma"},"text":"a reply","replyId":%q,
			"reply":{"id":%q,"user":{"id":"iduma","username":"uma"},"text":"secret"}}}}`, ids[1], ids[0], ids[0]))
	}
	time.Sleep(100 * time.Millisecond)
	close(release)
	hidden := 0
	for range replies + 1 { // and the note that is no reply
		if e := r.next(service.StreamNote); e.Note.Reply != nil && e.Note.Reply.IsHidden {
			hidden++
			if e.Note.Reply.Text != nil {
				t.Fatal("it is not hidden")
			}
		}
	}
	if hidden < replies/4 || hidden > 3*replies/4 {
		t.Errorf("%d of %d are hidden", hidden, replies)
	}
	wantStreams(t, f.server, 1, 1)
}

func TestSilentServer(t *testing.T) {
	t.Parallel()
	times := patient
	times.Ping, times.Answer = 50*time.Millisecond, 100*time.Millisecond
	f := newStreaming(t, times)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.home(c.ID)
	time.Sleep(300 * time.Millisecond)
	wantStreams(t, f.server, 1, 1) // It answers.
	f.server.SetSilent(true)
	r.next(service.StreamDown)
	f.server.SetSilent(false)
	r.live(service.TimelineHome)
}

func TestCloseStreams(t *testing.T) {
	t.Parallel()
	f := newStreaming(t, patient)
	c, _ := f.connect(f.alice, f.server, "ali")
	r := f.open(c.ID, func(context.Context) error { return nil })
	r.live("")
	f.CloseStreams()
	wantError(t, "an open one", r.ends(), service.ErrStreamsClosed)
	if _, err := f.OpenStream(t.Context(), f.as, c.ID, service.ActionConnectionReadTimeline, nil); !errors.Is(err, service.ErrStreamsClosed) {
		t.Errorf("another one: got %v", err)
	}
	wantStreams(t, f.server, 0, 1)
}

// Many come, go and change their minds while a server breaks off. The race
// detector looks on.
func TestStreamsConcurrently(t *testing.T) {
	t.Parallel()
	times := patient
	times.Linger, times.Check = time.Millisecond, 5*time.Millisecond
	f := newStreaming(t, times)
	var ids []uuid.UUID
	for _, name := range []string{"a", "b", "c"} {
		c, _ := f.connect(f.alice, f.server, name)
		ids = append(ids, c.ID)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	var working sync.WaitGroup
	for i := range 12 {
		working.Go(func() {
			for n := 0; ctx.Err() == nil; n++ {
				st, err := f.OpenStream(ctx, f.as, ids[(i+n)%len(ids)], service.ActionConnectionReadTimeline, func(context.Context) error { return nil })
				if err != nil {
					continue
				}
				for range 10 {
					_ = st.Follow(service.Timelines[n%4])
					_ = st.Watch("n00001", "n00002")
					short, cancel := context.WithTimeout(ctx, 5*time.Millisecond)
					_, _ = st.Next(short)
					cancel()
					st.Unwatch("n00001")
				}
				st.Close()
			}
		})
	}
	for i := 0; ctx.Err() == nil; i++ {
		f.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "Hello"})
		if i%50 == 49 {
			f.server.EndStreams(0)
		}
		time.Sleep(2 * time.Millisecond)
	}
	working.Wait()
	soon(t, "all are closed", func() bool { open, _ := f.server.Streams(); return open == 0 })
}
