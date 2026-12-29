package misskeytest

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// fakeStreams is the part of a Fake that has the WebSockets, under its
// lock.
type fakeStreams struct {
	streaming bool
	silent    bool
	streams   map[*fakeStream]bool
	opened    map[string]int // by the username
}

// fakeStream is a WebSocket of an account.
type fakeStream struct {
	key      *FakeKey
	token    string
	channels map[string]string // the names by the ids
	watched  map[string]bool   // ids of notes
	out      chan []byte
	end      context.CancelFunc
	code     websocket.StatusCode // to close it with, or 0 to break it off
}

// SetStreaming lets the server open WebSockets, or refuse them, as it does
// by default. Those that are open stay.
func (f *Fake) SetStreaming(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.streaming = on
}

// SetSilent makes the server ignore whatever comes through WebSockets, pings
// included, but not close them, like one that has lost its network.
func (f *Fake) SetSilent(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.silent = on
}

func (f *Fake) isSilent() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.silent
}

// Streams returns how many WebSockets are open, and how many have been
// opened so far.
func (f *Fake) Streams() (open, opened int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, times := range f.opened {
		opened += times
	}
	return len(f.streams), opened
}

// StreamsOf is Streams for one account.
func (f *Fake) StreamsOf(username string) (open, opened int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams {
		if s.key.Username == username {
			open++
		}
	}
	return open, f.opened[username]
}

// Watched returns the ids of the notes whose changes are asked for, and the
// channels that are connected, by all WebSockets.
func (f *Fake) Watched() (notes, channels []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams {
		for id := range s.watched {
			notes = append(notes, id)
		}
		for _, channel := range s.channels {
			channels = append(channels, channel)
		}
	}
	slices.Sort(notes)
	slices.Sort(channels)
	return notes, channels
}

// EndStreams closes all WebSockets with a code, or breaks them off if it
// is 0.
func (f *Fake) EndStreams(code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams {
		s.code = websocket.StatusCode(code)
		s.end()
	}
}

// SendToStreams sends a text through all WebSockets.
func (f *Fake) SendToStreams(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams {
		s.push([]byte(text))
	}
}

func (s *fakeStream) push(data []byte) {
	select {
	case s.out <- data:
	default:
		s.end()
	}
}

func (s *fakeStream) send(kind string, body map[string]any) {
	data, _ := json.Marshal(map[string]any{"type": kind, "body": body})
	s.push(data)
}

func (s *fakeStream) toMain(kind string, body any) {
	if s.channels["main"] != "" {
		s.send("channel", map[string]any{"id": "main", "type": kind, "body": body})
	}
}

// ofUser calls do with the streams of the user of this name.
func (f *Fake) ofUser(username string, do func(*fakeStream)) {
	for s := range f.streams {
		if s.key.Username == username {
			do(s)
		}
	}
}

// streamNote sends a new note to the timelines that have it.
func (f *Fake) streamNote(n FakeNote) {
	for s := range f.streams {
		for endpoint, channel := range map[string]string{
			"notes/timeline": "homeTimeline", "notes/local-timeline": "localTimeline",
			"notes/hybrid-timeline": "hybridTimeline", "notes/global-timeline": "globalTimeline",
		} {
			if !inTimeline(n, endpoint, s.key) {
				continue
			}
			for id, connected := range s.channels {
				if connected == channel {
					s.send("channel", map[string]any{"id": id, "type": "note", "body": f.note(n, s.key, 0)})
				}
			}
		}
	}
}

// streamChange tells that something happened to a note.
func (f *Fake) streamChange(id, kind string, by *FakeKey) {
	body := map[string]any{}
	if by != nil {
		body["userId"] = by.ID
	}
	for s := range f.streams {
		if s.watched[id] {
			s.send("noteUpdated", map[string]any{"id": id, "type": kind, "body": body})
		}
	}
}

// streamAccount tells an account whether somebody asks to follow it.
func (f *Fake) streamAccount(id string) {
	for s := range f.streams {
		if s.key.ID == id {
			s.toMain("meUpdated", map[string]any{"id": id, "hasPendingReceivedFollowRequest": f.isAsked(id)})
		}
	}
}

const streamPath = "/streaming"

func (f *Fake) serveStream(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if r.URL.RawQuery != "" {
		f.problem("a stream was opened with a query")
	}
	f.mu.Lock()
	on, key := f.streaming && !f.down, f.keys[token]
	f.mu.Unlock()
	switch {
	case !on:
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	case key == nil || !slices.Contains(key.Permissions, "read:account"):
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OnPingReceived: func(context.Context, []byte) bool { return !f.isSilent() },
	})
	if err != nil {
		return
	}
	ctx, end := context.WithCancel(context.Background())
	defer end()
	s := &fakeStream{
		key: key, token: token, channels: map[string]string{}, watched: map[string]bool{},
		out: make(chan []byte, 4096), end: end,
	}
	f.mu.Lock()
	if f.streams == nil {
		f.streams, f.opened = map[*fakeStream]bool{}, map[string]int{}
	}
	f.streams[s] = true
	f.opened[key.Username]++
	f.mu.Unlock()

	go func() {
		defer end()
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			f.receive(s, data)
		}
	}()
	for ctx.Err() == nil {
		select {
		case data := <-s.out:
			if conn.Write(ctx, websocket.MessageText, data) != nil {
				end()
			}
		case <-ctx.Done():
		}
	}
	f.mu.Lock()
	delete(f.streams, s)
	code := s.code
	f.mu.Unlock()
	if code != 0 {
		_ = conn.Close(code, "The key "+token+" is no good.")
		return
	}
	_ = conn.CloseNow()
}

// receive does what a client asks for.
func (f *Fake) receive(s *fakeStream, data []byte) {
	var m struct {
		Type string
		Body struct {
			ID, Channel string
			Pong        bool
		}
	}
	if err := json.Unmarshal(data, &m); err != nil {
		f.problem("a stream got %q", data)
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.silent {
		return
	}
	switch m.Type {
	case "connect":
		if m.Body.ID == "" || s.channels[m.Body.ID] != "" || !m.Body.Pong {
			f.problem("a stream got %q", data)
		}
		s.channels[m.Body.ID] = m.Body.Channel
		s.send("connected", map[string]any{"id": m.Body.ID})
	case "disconnect":
		delete(s.channels, m.Body.ID)
	case "subNote":
		if s.watched[m.Body.ID] {
			f.problem("a stream watches %s twice", m.Body.ID)
		}
		s.watched[m.Body.ID] = true
	case "unsubNote":
		delete(s.watched, m.Body.ID)
	default:
		// "readNotification" would mark all as read.
		f.problem("a stream got %q", data)
	}
}

// waitForStreams waits until none is open.
func (f *Fake) waitForStreams() {
	f.EndStreams(0)
	for range 100 {
		if open, _ := f.Streams(); open == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
