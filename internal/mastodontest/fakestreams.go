package mastodontest

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// fakeStreams is the part of a Fake that has the WebSockets, under its lock.
type fakeStreams struct {
	streaming bool
	address   string
	streams   map[*fakeStream]bool
	opened    int
}

// fakeStream is a WebSocket of an account.
type fakeStream struct {
	name  string // of the account
	token string
	names map[string]bool // what it has asked for
	out   chan []byte
	end   context.CancelFunc
}

// unsubscribeTime is how long a Fake takes to end a subscription. Until then, it
// ignores another one, as Mastodon does.
const unsubscribeTime = 20 * time.Millisecond

// SetStreaming lets the server open WebSockets. By default it has none, like a
// server whose program for streams does not run. Those that are open stay.
func (f *Fake) SetStreaming(on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.streams.streaming = on
}

// StreamAt has the server name another address for its streams.
func (f *Fake) StreamAt(address string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.streams.address = address
}

// Streams returns how many WebSockets are open, how many were opened so far, and
// what those that are open have asked for.
func (f *Fake) Streams() (open, opened int, names []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams.streams {
		names = append(names, slices.Collect(maps.Keys(s.names))...)
	}
	slices.Sort(names)
	return len(f.streams.streams), f.streams.opened, names
}

// EndStreams closes all WebSockets.
func (f *Fake) EndStreams() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams.streams {
		s.end()
	}
}

// TellStatus sends an event about a post through a stream such as "user" or
// "public:local", if it was asked for: "update", "status.update" or "delete".
// In the public streams, the post is rendered for nobody.
func (f *Fake) TellStatus(stream, event, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tell(stream, event, func(s *fakeStream) any {
		if event == "delete" {
			return id
		}
		f.viewer = s.name
		o := f.statusObject(*f.status(id))
		if stream != "user" {
			delete(o, "favourited")
			delete(o, "reblogged")
			if approval, ok := o["quote_approval"].(object); ok {
				approval = maps.Clone(approval)
				approval["current_user"] = "denied"
				o["quote_approval"] = approval
			}
		}
		return o
	})
}

// TellNotification sends a notification that Notify has made.
func (f *Fake) TellNotification(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tell("user", "notification", func(s *fakeStream) any {
		f.viewer = s.name
		for _, n := range f.follows.notifications {
			if strconv.Itoa(n.id) == id {
				return f.notificationObject(n)
			}
		}
		return nil
	})
}

func (f *Fake) tell(stream, event string, payload func(*fakeStream) any) {
	for s := range f.streams.streams {
		if !s.names[stream] {
			continue
		}
		value := payload(s)
		text, isID := value.(string)
		if !isID {
			data, _ := json.Marshal(value)
			text = string(data)
		}
		data, _ := json.Marshal(object{"stream": []string{stream}, "event": event, "payload": text})
		s.out <- data
	}
}

// SendToStreams sends a text through all WebSockets.
func (f *Fake) SendToStreams(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for s := range f.streams.streams {
		s.out <- []byte(text)
	}
}

// serveStream answers the call that opens a WebSocket.
func (f *Fake) serveStream(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	f.mu.Lock()
	on, grant := f.streams.streaming, f.tokens[token]
	f.mu.Unlock()
	switch {
	case !on:
		w.WriteHeader(http.StatusNotFound)
		return
	case grant == nil:
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ctx, end := context.WithCancel(context.Background())
	defer end()
	s := &fakeStream{name: grant.name, token: token, names: map[string]bool{}, out: make(chan []byte, 4096), end: end}
	f.mu.Lock()
	if f.streams.streams == nil {
		f.streams.streams = map[*fakeStream]bool{}
	}
	f.streams.streams[s] = true
	f.streams.opened++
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
	delete(f.streams.streams, s)
	f.mu.Unlock()
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

func (f *Fake) receive(s *fakeStream, data []byte) {
	var m struct{ Type, Stream string }
	if json.Unmarshal(data, &m) != nil {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch m.Type {
	case "subscribe":
		if grant := f.tokens[s.token]; grant == nil || !slices.Contains(grant.scopes, "read:statuses") {
			s.out <- []byte(`{"error":"Access token does not have the required scopes","status":401}`)
			return
		}
		s.names[m.Stream] = true
	case "unsubscribe":
		time.AfterFunc(unsubscribeTime, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			delete(s.names, m.Stream)
		})
	}
}

// endStreamsOf closes the WebSockets with a token that is not valid any more.
func (f *Fake) endStreamsOf(token string) {
	for s := range f.streams.streams {
		if s.token == token {
			s.end()
		}
	}
}
