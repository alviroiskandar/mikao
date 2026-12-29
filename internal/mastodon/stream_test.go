package mastodon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// streamServer runs serve with each WebSocket that is opened.
func streamServer(t *testing.T, serve func(context.Context, *websocket.Conn)) *Stream {
	t.Helper()
	c, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "/api/v1/streaming" || r.Header.Get("Authorization") != "Bearer "+secret {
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
	s, err := c.OpenStream(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func event(stream, kind, payload string) string {
	data, _ := json.Marshal(map[string]any{"stream": []string{stream}, "event": kind, "payload": payload})
	return string(data)
}

func TestStreamMessages(t *testing.T) {
	const status = `{"id":"12","account":{"id":"1","username":"uma","acct":"uma"},"visibility":"public","content":"<p>Hello</p>"}`
	s := streamServer(t, func(ctx context.Context, conn *websocket.Conn) {
		for range 2 {
			_, data, err := conn.Read(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if got := string(data); got != `{"stream":"public:local","type":"subscribe"}` && got != `{"stream":"user","type":"unsubscribe"}` {
				t.Errorf("got %s", got)
			}
		}
		for _, m := range []string{
			// None of these is of use, and none may end the stream.
			"", "nonsense", "[]", `{"stream":1}`, `{"error":"Error unsubscribing from channel"}`,
			event("user", "conversation", "{}"), event("user", "update", `{"id":"12"}`), event("user", "update", "nonsense"),
			event("user", "delete", "../1"), event("hashtag", "update", status), event("user", "notification", `{"id":"1"}`),

			event("public:local", "update", status), event("user", "status.update", status), event("public", "delete", "12"),
			event("user", "notification", `{"id":"9","type":"mention","account":{"id":"1","username":"uma","acct":"uma"},"status":`+status+`}`),
			`{"error":"Access token does not have the required scopes ` + secret + `","status":401}`,
		} {
			if err := conn.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
				t.Error(err)
			}
		}
		<-ctx.Done()
	})
	if err := errors.Join(s.Subscribe(t.Context(), StreamPublicLocal), s.Unsubscribe(t.Context(), StreamUser)); err != nil {
		t.Fatal(err)
	}
	read := func(kind StreamKind, stream string) StreamMessage {
		t.Helper()
		m, err := s.Read(t.Context())
		if err != nil || m.Kind != kind || m.Stream != stream || m.Size == 0 {
			t.Fatalf("got %+v, %v", m, err)
		}
		return m
	}
	if m := read(StreamPosted, StreamPublicLocal); m.Status.ContentHTML != "<p>Hello</p>" {
		t.Errorf("got %+v", m.Status)
	}
	if m := read(StreamEdited, StreamUser); m.Status.ID != "12" {
		t.Errorf("got %+v", m.Status)
	}
	if m := read(StreamDeleted, StreamPublic); m.StatusID != "12" {
		t.Errorf("got %+v", m)
	}
	if m := read(StreamNotified, StreamUser); m.Notification.ID != "9" || m.Notification.Status == nil {
		t.Errorf("got %+v", m.Notification)
	}
	_, err := s.Read(t.Context())
	var refused *Error
	if !errors.As(err, &refused) || refused.Status != http.StatusUnauthorized || refused.Call != StreamCall || strings.Contains(err.Error(), secret) {
		t.Errorf("got %v", err)
	}
	if err := s.Subscribe(t.Context(), StreamUser); err == nil {
		t.Error("the stream goes on after an error")
	}
}

func TestStreamDoesNotOpen(t *testing.T) {
	for name, test := range map[string]struct {
		serve  http.HandlerFunc
		status int
	}{
		"a wrong token": {answers(http.StatusUnauthorized, secret), http.StatusUnauthorized},
		"no stream":     {answers(http.StatusNotFound, "<html>"), http.StatusNotFound},
		"a proxy fails": {answers(http.StatusBadGateway, ""), http.StatusBadGateway},
		"no answer":     {hangUp, 0},
		"elsewhere":     {answers(http.StatusMovedPermanently, "", "Location", "https://elsewhere.example/"), 0},
		"no WebSocket":  {answers(http.StatusOK, "{}"), http.StatusOK},
	} {
		t.Run(name, func(t *testing.T) {
			c, _ := fakeServer(t, test.serve)
			_, err := c.OpenStream(t.Context(), "")
			var e *Error
			if !errors.As(err, &e) || e.Call != StreamCall || e.Status != test.status || strings.Contains(err.Error(), secret) {
				t.Errorf("got %v", err)
			}
		})
	}
}

// The server names where its streams are. Whatever it says, the token goes to
// no address that is not allowed, and to none without encryption.
func TestStreamElsewhere(t *testing.T) {
	open := func(w http.ResponseWriter, r *http.Request) {
		if conn, err := websocket.Accept(w, r, nil); err == nil {
			_ = conn.CloseNow()
		}
	}
	there, count := fakeServer(t, open)
	s, err := there.OpenStream(t.Context(), "ws://"+there.origin.Host())
	if err != nil || count.Load() != 1 {
		t.Fatalf("got %v after %d calls", err, count.Load())
	}
	s.Close()
	here, count := fakeServer(t, open)
	for _, address := range []string{
		"ws://" + there.origin.Host(), "ws://streaming.example.com", "wss://10.0.0.1", "wss://localhost:4000", "wss://me@streaming.example.com",
		"wss://", "nonsense", "file:///etc/passwd",
	} {
		if _, err := here.OpenStream(t.Context(), address); err == nil {
			t.Errorf("%s: no error", address)
		}
	}
	if count.Load() != 0 {
		t.Error("the server itself was asked")
	}
	if _, err := New(here.guard, here.origin, Secret{}).OpenStream(t.Context(), ""); !errors.Is(err, ErrTokenRefused) {
		t.Errorf("without a token: got %v", err)
	}
}

func TestStreamEnds(t *testing.T) {
	s := streamServer(t, func(context.Context, *websocket.Conn) {})
	if _, err := s.Read(t.Context()); !errors.Is(err, ErrUnavailable) {
		t.Errorf("got %v", err)
	}
	s = streamServer(t, func(ctx context.Context, conn *websocket.Conn) {
		_ = conn.Write(ctx, websocket.MessageText, make([]byte, maxStreamMessage+1))
		<-ctx.Done()
	})
	if _, err := s.Read(t.Context()); err == nil {
		t.Error("a message that is too long: no error")
	}
	s = streamServer(t, func(ctx context.Context, _ *websocket.Conn) { <-ctx.Done() })
	go func() { _, _ = s.Read(t.Context()) }()
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := s.Ping(ctx); err == nil {
		t.Error("a silent server: no error")
	}
}
