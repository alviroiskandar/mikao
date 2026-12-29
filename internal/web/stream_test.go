package web

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	apitypes "mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/config"
	"mikao/internal/misskeytest"
	"mikao/internal/secret"
	"mikao/internal/service"
)

// longTimes are so long that only messages can end a stream in time.
var longTimes = service.StreamTimes{
	Check: time.Hour, Linger: 20 * time.Millisecond, Retry: 20 * time.Millisecond, RetryMax: 100 * time.Millisecond, Stable: time.Hour,
	Ping: time.Hour, Answer: time.Hour, Settle: 10 * time.Millisecond, Pace: time.Millisecond, Again: 10 * time.Millisecond, Recount: time.Hour, Look: time.Hour, Confirm: 10 * time.Millisecond,
}

// streamingSite is a site whose servers stream, on a port of its own.
type streamingSite struct {
	*connectedSite
	url string
}

func newStreamingSite(t *testing.T, times service.StreamTimes) *streamingSite {
	t.Helper()
	server, other := misskeytest.NewFake(t), misskeytest.NewFake(t)
	server.SetStreaming(true)
	other.SetStreaming(true)
	keyFile := filepath.Join(t.TempDir(), "mikao.key")
	if _, err := secret.CreateFile(keyFile); err != nil {
		t.Fatal(err)
	}
	site := newSite(t, nil,
		service.WithMisskey(misskeytest.Guard(t, server, other), secret.NewKeyring(keyFile)),
		service.WithStreams(slog.New(slog.DiscardHandler), times))
	t.Cleanup(site.service.CloseStreams)
	listening := httptest.NewServer(site)
	t.Cleanup(listening.Close)
	return &streamingSite{&connectedSite{site, server, other}, listening.URL}
}

// tab is a page in a browser with an open stream.
type tab struct {
	*websocket.Conn
	t *testing.T
}

// dial returns the status of the answer too.
func (s *streamingSite) dial(b *browser, address, connection string, header http.Header) (*websocket.Conn, int, error) {
	s.t.Helper()
	header = header.Clone()
	if header == nil {
		header = http.Header{"Origin": {s.url}}
	}
	var cookies []string
	for name, value := range b.cookies {
		cookies = append(cookies, name+"="+value)
	}
	header.Set("Cookie", strings.Join(cookies, "; "))
	conn, resp, err := websocket.Dial(s.t.Context(), s.url+accountsAPI+address+"/stream?connection="+connection, //nolint:bodyclose // the package says that it need not be closed
		&websocket.DialOptions{HTTPHeader: header})
	if resp == nil {
		return conn, 0, err
	}
	return conn, resp.StatusCode, err
}

func (s *streamingSite) open(b *browser, c service.Connection) tab {
	s.t.Helper()
	conn, _, err := s.dial(b, c.Address(), c.ID.String(), nil)
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = conn.CloseNow() })
	return tab{conn, s.t}
}

func (t tab) ask(timeline service.TimelineName, watch ...string) {
	t.t.Helper()
	data, _ := json.Marshal(apitypes.StreamRequest{Timeline: &timeline, Watch: watch})
	if err := t.Write(t.t.Context(), websocket.MessageText, data); err != nil {
		t.t.Fatal(err)
	}
}

func (t tab) read() (apitypes.StreamMessage, error) {
	ctx, cancel := context.WithTimeout(t.t.Context(), 10*time.Second)
	defer cancel()
	var m apitypes.StreamMessage
	_, data, err := t.Read(ctx)
	if err == nil {
		err = json.Unmarshal(data, &m)
	}
	return m, err
}

func (t tab) next(kind apitypes.StreamMessageType) apitypes.StreamMessage {
	t.t.Helper()
	for {
		m, err := t.read()
		if err != nil {
			t.t.Fatalf("waiting for %s: %v", kind, err)
		}
		if m.Type == kind {
			return m
		}
	}
}

func (t tab) live(name service.TimelineName) {
	t.t.Helper()
	t.ask(name)
	for {
		if m := t.next(apitypes.StreamLive); m.Timeline != nil && *m.Timeline == name {
			return
		}
	}
}

func (t tab) wantClose(what string, want ...websocket.StatusCode) {
	t.t.Helper()
	for {
		if _, err := t.read(); err != nil {
			if got := websocket.CloseStatus(err); !slices.Contains(want, got) {
				t.t.Errorf("%s: it ends with %v, want the code %v", what, err, want)
			}
			return
		}
	}
}

func TestStreamOfTwoTabs(t *testing.T) {
	s := newStreamingSite(t, longTimes)
	c, key := s.connect(s.alice, s.server, "ali")
	other, _ := s.connect(s.alice, s.other, "ali")
	b := s.browser().login()
	first, second, elsewhere := s.open(b, c), s.open(b, c), s.open(b, other)
	for _, tab := range []tab{first, second, elsewhere} {
		tab.live(service.TimelineHome)
	}
	if open, opened := s.server.Streams(); open != 1 || opened != 1 {
		t.Errorf("%d streams are open, %d were", open, opened)
	}
	id := s.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: "Hello"})[0]
	for _, tab := range []tab{first, second} {
		if m := tab.next(apitypes.StreamNote); m.Note.ID != id || m.Note.Text != "Hello" || *m.Timeline != service.TimelineHome {
			t.Errorf("got %+v", m)
		}
	}
	first.ask(service.TimelineHome, id)
	for range 200 {
		if watched, _ := s.server.Watched(); len(watched) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := s.service.DeleteNote(t.Context(), service.AsUser(s.alice.ID), s.uma().ID, id); err != nil {
		t.Fatal(err)
	}
	if m := first.next(apitypes.StreamChanged); *m.NoteID != id || m.Note != nil {
		t.Errorf("got %+v", m)
	}
	s.server.Notify(misskeytest.FakeNotification{For: "ali", Type: "test"})
	for _, tab := range []tab{first, second} {
		if m := tab.next(apitypes.StreamNotification); m.Notification.Type != "test" {
			t.Errorf("got %+v", m)
		}
		if m := tab.next(apitypes.StreamUnread); *m.Unread != 1 || *m.FollowRequests {
			t.Errorf("got %+v", m)
		}
	}
	// Nothing of that is for the other account.
	s.other.Notify(misskeytest.FakeNotification{For: "ali", Type: "login"})
	for {
		m, err := elsewhere.read()
		if err != nil || m.Type == apitypes.StreamNote {
			t.Fatalf("got %+v, %v", m, err)
		}
		if m.Type == apitypes.StreamNotification {
			if m.Notification.Type != "login" {
				t.Errorf("got %+v", m.Notification)
			}
			break
		}
	}
	if strings.Contains(s.log.String(), key) {
		t.Error("the log has the key")
	}
}

func (s *streamingSite) uma() service.Connection {
	s.t.Helper()
	c, _ := s.connect(s.alice, s.server, "uma")
	return c
}

// Whatever ends the session or the use of the connection closes the stream,
// with a code that says which it was.
func TestStreamEndsWithAccess(t *testing.T) {
	for name, test := range map[string]struct {
		do   func(s *streamingSite, b *browser, c service.Connection)
		want websocket.StatusCode
		or   websocket.StatusCode // is right as well
	}{
		"logout": {func(_ *streamingSite, b *browser, _ service.Connection) { b.send("POST", "/api/v1/logout", "{}") }, closeLoggedOut, 0},
		"ended from another session": {func(s *streamingSite, _ *browser, _ service.Connection) {
			b := s.browser().login()
			b.send("DELETE", "/api/v1/me/sessions", "")
		}, closeLoggedOut, 0},
		"password reset": {func(s *streamingSite, _ *browser, _ service.Connection) {
			_, _ = s.service.ResetPassword(t.Context(), service.AsCommandLine("test"), s.alice.ID, config.NewSecret(newPassword))
		}, closeLoggedOut, 0},
		"user disabled": {func(s *streamingSite, _ *browser, _ service.Connection) {
			_, _ = s.service.DisableUser(t.Context(), service.AsCommandLine("test"), s.alice.ID)
		}, closeLoggedOut, 0},
		"user deleted": {func(s *streamingSite, _ *browser, _ service.Connection) {
			_, _ = s.service.DeleteUser(t.Context(), service.AsCommandLine("test"), s.alice.ID)
		}, closeLoggedOut, closeUnusable}, // The connection is gone as well.
		"connection disabled": {func(s *streamingSite, _ *browser, c service.Connection) {
			s.disable(service.AsCommandLine("test"), c.ID)
		}, closeUnusable, 0},
		"connection removed": {func(s *streamingSite, _ *browser, c service.Connection) {
			_, _ = s.service.RemoveConnection(t.Context(), service.AsCommandLine("test"), c.ID)
		}, closeUnusable, 0},
		"another key": {func(s *streamingSite, _ *browser, c service.Connection) {
			_, _ = s.service.ReplaceKey(t.Context(), service.AsCommandLine("test"), c.ID, config.NewSecret(s.server.AddKey("ali")))
		}, closeAgain, 0},
		"mikao ends": {func(s *streamingSite, _ *browser, _ service.Connection) { s.service.CloseStreams() }, closeAgain, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newStreamingSite(t, longTimes)
			c, _ := s.connect(s.alice, s.server, "ali")
			b := s.browser().login()
			stream := s.open(b, c)
			stream.live(service.TimelineHome)
			start := time.Now()
			test.do(s, b, c)
			stream.wantClose(name, test.want, test.or)
			if took := time.Since(start); took > 5*time.Second {
				t.Errorf("it took %v", took)
			}
			for range 200 {
				if open, _ := s.server.Streams(); open == 0 {
					return
				}
				time.Sleep(10 * time.Millisecond)
			}
			t.Error("the stream of the server stays open")
		})
	}
}

// Without any message, a session that has expired is noticed all the same.
func TestStreamOfExpiredSession(t *testing.T) {
	times := longTimes
	times.Check = 50 * time.Millisecond
	s := newStreamingSite(t, times)
	c, _ := s.connect(s.alice, s.server, "ali")
	stream := s.open(s.browser().login(), c)
	stream.live(service.TimelineHome)
	s.exec("UPDATE sessions SET expires_at = now()")
	stream.wantClose("expired", closeLoggedOut)
}

func TestStreamIsRefused(t *testing.T) {
	s := newStreamingSite(t, longTimes)
	c, _ := s.connect(s.alice, s.server, "ali")
	disabled, _ := s.connect(s.alice, s.server, "disabled")
	s.disable(service.AsUser(s.alice.ID), disabled.ID)
	s.add("bob", authz.Superadmin)
	alice, bob := s.browser().login(), s.browser().loginAs("bob")
	for name, test := range map[string]struct {
		by                  *browser
		address, connection string
		want                websocket.StatusCode
	}{
		"a stranger":         {s.browser(), c.Address(), c.ID.String(), closeLoggedOut},
		"somebody else":      {bob, c.Address(), c.ID.String(), closeUnusable},
		"no such account":    {alice, "nobody@" + c.Host, c.ID.String(), closeUnusable},
		"another connection": {alice, c.Address(), disabled.ID.String(), closeUnusable},
		"no connection":      {alice, c.Address(), "", closeUnusable},
		"a disabled one":     {alice, disabled.Address(), disabled.ID.String(), closeUnusable},
	} {
		conn, _, err := s.dial(test.by, test.address, test.connection, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if _, _, err := conn.Read(t.Context()); websocket.CloseStatus(err) != test.want {
			t.Errorf("%s: got %v, want %d", name, err, test.want)
		}
	}
	if _, opened := s.server.Streams(); opened != 0 {
		t.Errorf("%d streams were opened", opened)
	}
	checkError(t, "no WebSocket", alice.send("GET", accountsAPI+c.Address()+"/stream", ""), http.StatusUpgradeRequired, "upgrade_required")
	checkError(t, "a stranger without one", s.browser().send("GET", accountsAPI+c.Address()+"/stream", ""), http.StatusUnauthorized, "not_logged_in")
}

// A page of another site could otherwise read along with the reader's
// cookie.
func TestStreamForOtherSites(t *testing.T) {
	s := newStreamingSite(t, longTimes)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	for name, test := range map[string]struct {
		header http.Header
		want   int
	}{
		"another site":            {http.Header{"Origin": {"https://evil.example"}}, http.StatusForbidden},
		"no site":                 {http.Header{"Origin": {"null"}}, http.StatusForbidden},
		"a new browser elsewhere": {http.Header{"Origin": {"https://evil.example"}, "Sec-Fetch-Site": {"cross-site"}}, http.StatusForbidden},
		"our own":                 {http.Header{"Origin": {s.url}, "Sec-Fetch-Site": {"same-origin"}}, http.StatusSwitchingProtocols},
		"our own, behind a proxy": {http.Header{"Origin": {"https://mikao.example"}}, http.StatusSwitchingProtocols},
	} {
		conn, status, err := s.dial(b, c.Address(), c.ID.String(), test.header)
		if status != test.want {
			t.Errorf("%s: got %d, %v", name, status, err)
		}
		if err == nil {
			_ = conn.CloseNow()
		}
	}
}

func TestStreamRefusesNonsense(t *testing.T) {
	s := newStreamingSite(t, longTimes)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	for _, text := range []string{"x", `{"timeline":"x"}`, `{"timelines":["home","x"]}`, `{"watch":["a b"]}`, `{"watch":[1]}`, strings.Repeat(" ", maxBody+1)} {
		stream := s.open(b, c)
		_ = stream.Write(t.Context(), websocket.MessageText, []byte(text))
		for {
			if _, err := stream.read(); err != nil {
				if strings.Contains(err.Error(), "deadline") {
					t.Errorf("%.20q: the stream goes on", text)
				}
				break
			}
		}
	}
}

func TestStreamPings(t *testing.T) {
	s := newStreamingSite(t, longTimes)
	c, _ := s.connect(s.alice, s.server, "ali")
	h, err := Handler(Options{Service: s.service, Log: slog.New(slog.DiscardHandler), StreamPing: 30 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	listening := httptest.NewServer(h)
	t.Cleanup(listening.Close)
	s.url = listening.URL
	stream := s.open(s.browser().login(), c)
	for range 3 {
		stream.next(apitypes.StreamAlive)
	}
}

// A browser that does not read must not keep anything from another one.
func TestSlowBrowser(t *testing.T) {
	s := newStreamingSite(t, longTimes)
	c, _ := s.connect(s.alice, s.server, "ali")
	b := s.browser().login()
	slow, quick := s.open(b, c), s.open(b, c)
	slow.live(service.TimelineHome)
	quick.live(service.TimelineHome)
	quick.SetReadLimit(1 << 20)
	text := strings.Repeat("x", 50_000)
	const notes = 400
	go func() {
		for i := range notes {
			s.server.AddNotes(misskeytest.FakeNote{By: "uma", Text: fmt.Sprint(i, text)})
			time.Sleep(2 * time.Millisecond)
		}
	}()
	start := time.Now()
	for range notes {
		quick.next(apitypes.StreamNote)
	}
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %v", took)
	}
	slow.SetReadLimit(1 << 20)
	got := 0
	for {
		m, err := slow.read()
		if err != nil {
			break
		}
		if m.Type == apitypes.StreamNote {
			got++
		}
	}
	if got >= notes {
		t.Error("the slow one was not dropped")
	}
}
