package misskey

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/coder/websocket"

	"mikao/internal/netguard"
)

// streamServer runs serve with each WebSocket that is opened.
func streamServer(t *testing.T, serve func(context.Context, *websocket.Conn)) *Stream {
	t.Helper()
	c, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/streaming" || r.Header.Get("Authorization") != "Bearer "+secret {
			t.Errorf("got %s with %q", r.URL, r.Header)
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		serve(ctx, conn)
		_ = conn.CloseNow()
	})
	s, err := c.OpenStream(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func send(ctx context.Context, t *testing.T, conn *websocket.Conn, messages ...string) {
	for _, m := range messages {
		if err := conn.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
			t.Error(err)
		}
	}
}

func inChannel(channel, kind, body string) string {
	return `{"type":"channel","body":{"id":"` + channel + `","type":"` + kind + `","body":` + body + `}}`
}

func TestStreamMessages(t *testing.T) {
	const note = `{"id":"n1","user":{"id":"u","username":"uma"},"text":"Hello"}`
	s := streamServer(t, func(ctx context.Context, conn *websocket.Conn) {
		send(ctx, t, conn,
			// None of these is of use, and none may end the stream.
			"", "nonsense", "[]", `{"type":"channel"}`, `{"type":1}`, `{"type":"emojiAdded","body":{"id":"x"}}`,
			inChannel("homeTimeline", "note", `{"id":"n0"}`), inChannel("homeTimeline", "other", note),
			inChannel("main", "signin", `{"id":"x","ip":"192.0.2.1"}`), inChannel("main", "meUpdated", `{"id":"x"}`),
			inChannel("main", "unreadNotification", `{"id":"m1","type":"test"}`),
			`{"type":"noteUpdated","body":{"id":"n1","type":"unknown","body":{}}}`,

			`{"type":"connected","body":{"id":"homeTimeline"}}`,
			inChannel("homeTimeline", "note", note),
			inChannel("main", "notification", `{"id":"m1","type":"new in the next release","user":7}`),
			inChannel("main", "readAllNotifications", "null"),
			inChannel("main", "meUpdated", `{"unreadNotificationsCount":3,"hasPendingReceivedFollowRequest":true,"email":"a@example.com"}`),
			`{"type":"noteUpdated","body":{"id":"n1","type":"reacted","body":{"reaction":"x","userId":"u"}}}`,
			`{"type":"noteUpdated","body":{"id":"n1","type":"updated","body":{"text":"x"}}}`,
			`{"type":"noteUpdated","body":{"id":"n1","type":"deleted","body":{"deletedAt":"x"}}}`,
		)
		_, _, _ = conn.Read(ctx)
	})
	next := func() StreamMessage {
		t.Helper()
		m, err := s.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if m.Size == 0 {
			t.Errorf("%+v has no size", m)
		}
		return m
	}
	if m := next(); m.Kind != StreamConnected || m.ID != ChannelHomeTimeline {
		t.Errorf("got %+v", m)
	}
	if m := next(); m.Kind != StreamNote || m.ID != ChannelHomeTimeline || m.Note.ID != "n1" || *m.Note.Text != "Hello" {
		t.Errorf("got %+v", m)
	}
	if m := next(); m.Kind != StreamNotification || m.Notification.ID != "m1" {
		t.Errorf("got %+v", m)
	}
	if m := next(); m.Kind != StreamAllRead {
		t.Errorf("got %+v", m)
	}
	if m := next(); m.Kind != StreamAccount || *m.Unread != 3 || !*m.FollowRequests {
		t.Errorf("got %+v", m)
	}
	for range 2 {
		if m := next(); m.Kind != StreamNoteChanged || m.NoteID != "n1" {
			t.Errorf("got %+v", m)
		}
	}
	if m := next(); m.Kind != StreamNoteDeleted || m.NoteID != "n1" {
		t.Errorf("got %+v", m)
	}
}

func TestStreamRequests(t *testing.T) {
	got := make(chan map[string]any, 10)
	s := streamServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var m map[string]any
			if err := json.Unmarshal(data, &m); err != nil {
				t.Error(err)
			}
			got <- m
		}
	})
	ctx := t.Context()
	for _, test := range []struct {
		send func() error
		want string
	}{
		{func() error { return s.Connect(ctx, ChannelMain, ChannelMain) }, `{"body":{"channel":"main","id":"main","pong":true},"type":"connect"}`},
		{func() error { return s.Disconnect(ctx, ChannelMain) }, `{"body":{"id":"main"},"type":"disconnect"}`},
		{func() error { return s.WatchNote(ctx, "n1") }, `{"body":{"id":"n1"},"type":"subNote"}`},
		{func() error { return s.UnwatchNote(ctx, "n1") }, `{"body":{"id":"n1"},"type":"unsubNote"}`},
	} {
		if err := test.send(); err != nil {
			t.Fatal(err)
		}
		if m, _ := json.Marshal(<-got); string(m) != test.want {
			t.Errorf("got %s, want %s", m, test.want)
		}
	}
}

func TestStreamDoesNotOpen(t *testing.T) {
	quoting := "The key " + secret + " is no good."
	for name, test := range map[string]struct {
		answer  http.HandlerFunc
		kind    error
		refused bool
	}{
		"wrong key":  {answer(http.StatusUnauthorized, quoting), ErrUnavailable, true},
		"suspended":  {answer(http.StatusForbidden, quoting), ErrUnavailable, true},
		"down":       {answer(http.StatusBadGateway, quoting), ErrUnavailable, false},
		"no upgrade": {answer(http.StatusOK, quoting), ErrUnavailable, false},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://192.0.2.1/?i="+secret, http.StatusFound)
		}, ErrNotMisskey, false},
		"bad handshake": {func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Connection", "Upgrade")
			w.Header().Set("Upgrade", secret)
			w.WriteHeader(http.StatusSwitchingProtocols)
		}, ErrUnavailable, false},
		"hangs up": {hangUp, ErrUnavailable, false},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := fakeServer(t, test.answer)
			_, err := c.OpenStream(t.Context())
			checkError(t, err, test.kind)
			if StreamRefused(err) != test.refused {
				t.Errorf("refused: got %v for %v", !test.refused, err)
			}
		})
	}
}

func TestStreamGoesThroughTheGuard(t *testing.T) {
	guard, err := netguard.New("")
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse("https://localhost.example.com")
	if err != nil {
		t.Fatal(err)
	}
	_ = origin
	c := clientFor(t, "127.0.0.1:1")
	c.stream = guard.Client(netguard.Streaming)
	_, err = c.OpenStream(t.Context())
	checkError(t, err, ErrUnavailable)
	if !errors.Is(err, netguard.ErrNotHTTPS) {
		t.Errorf("got %v", err)
	}
}

func TestStreamEnds(t *testing.T) {
	for name, test := range map[string]struct {
		end     func(context.Context, *websocket.Conn)
		refused bool
	}{
		"key revoked": {func(_ context.Context, conn *websocket.Conn) { _ = conn.Close(1008, secret) }, true},
		"restart":     {func(_ context.Context, conn *websocket.Conn) { _ = conn.Close(1012, secret) }, false},
		"broken off":  {func(_ context.Context, conn *websocket.Conn) { _ = conn.CloseNow() }, false},
		"too large": {func(ctx context.Context, conn *websocket.Conn) {
			_ = conn.Write(ctx, websocket.MessageText, []byte(strings.Repeat(" ", maxStreamMessage+1)))
			_, _, _ = conn.Read(ctx)
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := streamServer(t, test.end)
			_, err := s.Read(t.Context())
			checkError(t, err, ErrUnavailable)
			if StreamRefused(err) != test.refused {
				t.Errorf("refused: got %v for %v", !test.refused, err)
			}
			if err := s.Connect(t.Context(), ChannelMain, ChannelMain); err == nil {
				t.Error("it can still be used")
			}
		})
	}
	t.Run("context", func(t *testing.T) {
		s := streamServer(t, func(ctx context.Context, conn *websocket.Conn) { _, _, _ = conn.Read(ctx) })
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(10*time.Millisecond, cancel)
		_, err := s.Read(ctx)
		checkError(t, err, context.Canceled)
	})
}

func TestStreamPing(t *testing.T) {
	s := streamServer(t, func(ctx context.Context, conn *websocket.Conn) {
		_, _, _ = conn.Read(ctx) // Reading answers pings.
		<-ctx.Done()
	})
	go func() { _, _ = s.Read(t.Context()) }()
	if err := s.Ping(t.Context()); err != nil {
		t.Error(err)
	}

	silent := streamServer(t, func(ctx context.Context, _ *websocket.Conn) { <-ctx.Done() })
	go func() { _, _ = silent.Read(t.Context()) }()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := silent.Ping(ctx); err == nil {
		t.Error("a silent server: no error")
	}
}

func TestStreamSlowsDown(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Stream{units: streamBurst, last: time.Now()}
		wait := func(messages, size int) time.Duration {
			start := time.Now()
			for range messages {
				if err := s.slowDown(t.Context(), size); err != nil {
					t.Fatal(err)
				}
			}
			return time.Since(start).Round(100 * time.Millisecond)
		}
		if got := wait(streamBurst, 0); got != 0 {
			t.Errorf("a burst takes %v", got)
		}
		if got := wait(5*streamRate, 0); got != 5*time.Second {
			t.Errorf("many messages take %v", got)
		}
		// Each counts as eleven.
		if got := wait(streamRate, 10*streamUnit); got != 11*time.Second {
			t.Errorf("long messages take %v", got)
		}
		time.Sleep(time.Hour)
		if got := wait(streamBurst, 0); got != 0 {
			t.Errorf("a burst after a pause takes %v", got)
		}
	})
}

func TestUncheckedNotes(t *testing.T) {
	text, limit := "secret", int64(-1)
	inside := func(change func(*Note)) *Note {
		n := &Note{ID: "i", User: User{ID: "u", Username: "uma"}, Visibility: VisibilityPublic, Text: &text, FileIDs: []string{"f"}}
		change(n)
		return n
	}
	plain := inside(func(*Note) {})
	followers := inside(func(n *Note) { n.Visibility = VisibilityFollowers })
	reserved := inside(func(n *Note) { n.User.HidesNotes = &limit })
	hidden := inside(func(n *Note) { n.User.HidesNotes, n.IsHidden, n.Text, n.FileIDs = &limit, true, nil, nil })
	for name, c := range map[string]struct {
		note      Note
		unchecked bool
		// shown is whether the text inside may stay.
		shown bool
	}{
		"nothing inside":       {note: Note{ID: "a"}},
		"a reply":              {note: Note{Reply: plain}, unchecked: true},
		"a renote for all":     {note: Note{Renote: plain}, shown: true},
		"a renote at home":     {note: Note{Renote: inside(func(n *Note) { n.Visibility = VisibilityHome })}, shown: true},
		"for followers":        {note: Note{Renote: followers}, unchecked: true},
		"of a reserved author": {note: Note{Renote: reserved}, unchecked: true},
		"hidden already":       {note: Note{Renote: hidden}},
		"a renote of a reply":  {note: Note{Renote: &Note{ID: "b", Visibility: VisibilityPublic, Reply: plain}}, unchecked: true},
		"a renote of a quote":  {note: Note{Renote: &Note{ID: "b", Visibility: VisibilityPublic, Renote: reserved}}, unchecked: true},
		"of a quote for all":   {note: Note{Renote: &Note{ID: "b", Visibility: VisibilityPublic, Renote: plain}}, shown: true},
	} {
		if got := c.note.IsUnchecked(); got != c.unchecked {
			t.Errorf("%s: got %v", name, got)
		}
		safe := c.note.WithoutUnchecked()
		data, err := json.Marshal(safe)
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(string(data), text); got != c.shown {
			t.Errorf("%s: what is left is %s", name, data)
		}
		if safe.ID != c.note.ID || (safe.Reply == nil) != (c.note.Reply == nil) || (safe.Renote == nil) != (c.note.Renote == nil) {
			t.Errorf("%s: got %+v", name, safe)
		}
	}
	if *plain.Text != text || plain.IsHidden || reserved.IsHidden {
		t.Error("the note itself was changed")
	}
}
