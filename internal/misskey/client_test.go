package misskey

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"
	"unicode"

	"mikao/internal/netguard"
)

// fakeServer runs h as a Misskey server and returns a client for it, with
// a count of the requests that arrived.
func fakeServer(t *testing.T, h http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	return clientFor(t, srv.Listener.Addr().String()), &count
}

func clientFor(t *testing.T, address string) *Client {
	t.Helper()
	guard, err := netguard.New(address)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse("http://" + address)
	if err != nil {
		t.Fatal(err)
	}
	return New(guard, origin, NewKey(secret))
}

func answer(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
}

func misskeyError(code string) string {
	return `{"error":{"message":"Because.","code":"` + code + `","id":"x","kind":"client"}}`
}

// hangUp drops the connection after reading the request.
func hangUp(_ http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	panic(http.ErrAbortHandler)
}

// cutOff sends only a part of the answer.
func cutOff(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, r.Body)
	w.Header().Set("Content-Length", "1000")
	_, _ = io.WriteString(w, `{"version":`)
}

func read(c *Client) error  { _, err := c.Meta(context.Background()); return err }
func write(c *Client) error { return c.DeleteNote(context.Background(), "n") }
func upload(c *Client) error {
	_, err := c.Upload(context.Background(), NewFile{Name: "a", Content: strings.NewReader("abc")})
	return err
}

// checkError compares the kind and makes sure that the error has no other
// kind and hides the key.
func checkError(t *testing.T, err, kind error) {
	t.Helper()
	_ = details(t, err)
	if !errors.Is(err, kind) {
		t.Errorf("got %v, want %v", err, kind)
	}
	for _, other := range []error{
		ErrKeyRefused, ErrPermissionMissing, ErrAccountSuspended, ErrAccountDeleted, ErrAccountMoved,
		ErrRateLimited, ErrNotFound, ErrRefused, ErrUnavailable, ErrNotMisskey, ErrTurnedAway, ErrOutcomeUnknown,
	} {
		if !errors.Is(kind, other) && errors.Is(err, other) {
			t.Errorf("%v is also %v", err, other)
		}
	}
	checkSecret(t, err)
}

func details(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("got %v, want an *Error", err)
	}
	return e
}

func TestTypesHideTheirKey(t *testing.T) {
	key := NewKey(secret)
	for _, v := range []any{Approval{Key: key}, &Client{key: key}, Client{key: key}} {
		checkSecret(t, v)
	}
}

func TestErrorKinds(t *testing.T) {
	t.Parallel()
	const html = "<html>Sign in</html>"
	for _, c := range []struct {
		status              int
		body                string
		read, write, upload error
	}{
		{401, misskeyError("AUTHENTICATION_FAILED"), ErrKeyRefused, ErrKeyRefused, ErrKeyRefused},
		{403, misskeyError("PERMISSION_DENIED"), ErrPermissionMissing, ErrPermissionMissing, ErrPermissionMissing},
		{403, misskeyError("YOUR_ACCOUNT_SUSPENDED"), ErrAccountSuspended, ErrAccountSuspended, ErrAccountSuspended},
		{403, misskeyError("USER_IS_DELETED"), ErrAccountDeleted, ErrAccountDeleted, ErrAccountDeleted},
		{403, misskeyError("YOUR_ACCOUNT_MOVED"), ErrAccountMoved, ErrAccountMoved, ErrAccountMoved},
		{403, misskeyError("ROLE_PERMISSION_DENIED"), ErrRefused, ErrRefused, ErrRefused},
		{401, misskeyError("CREDENTIAL_REQUIRED"), ErrRefused, ErrRefused, ErrRefused},
		{429, misskeyError("RATE_LIMIT_EXCEEDED"), ErrRateLimited, ErrRateLimited, ErrRateLimited},
		{429, html, ErrRateLimited, ErrRateLimited, ErrRateLimited},
		{400, misskeyError("NO_SUCH_NOTE"), ErrNotFound, ErrNotFound, ErrNotFound},
		{404, misskeyError("NO_SUCH_USER"), ErrNotFound, ErrNotFound, ErrNotFound},
		{400, misskeyError("NO_FOLLOW_REQUEST"), ErrNotFound, ErrNotFound, ErrNotFound},
		{403, misskeyError("USER_SUSPENDED"), ErrNotFound, ErrNotFound, ErrNotFound},
		{400, misskeyError("ALREADY_REACTED"), ErrRefused, ErrRefused, ErrRefused},
		{404, misskeyError("UNKNOWN_API_ENDPOINT"), ErrNotMisskey, ErrNotMisskey, ErrNotMisskey},
		{413, "", ErrRefused, ErrRefused, ErrRefused},
		{400, "", ErrNotMisskey, ErrNotMisskey, ErrRefused},
		// A proxy cannot judge the key.
		{401, html, ErrNotMisskey, ErrNotMisskey, ErrNotMisskey},
		{403, html, ErrTurnedAway, ErrTurnedAway, ErrTurnedAway},
		{404, html, ErrNotMisskey, ErrNotMisskey, ErrNotMisskey},
		{400, `{"statusCode":400,"error":"Bad Request","message":"m"}`, ErrNotMisskey, ErrNotMisskey, ErrRefused},
		{403, `{"error":{"code":"no code","message":"m"}}`, ErrTurnedAway, ErrTurnedAway, ErrTurnedAway},
		{400, misskeyError(strings.Repeat("A", 100)), ErrNotMisskey, ErrNotMisskey, ErrRefused},

		{408, html, ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{500, misskeyError("INTERNAL_ERROR"), ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{400, misskeyError("INTERNAL_ERROR"), ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{500, misskeyError("FAILED_TO_RESOLVE_REMOTE_USER"), ErrRefused, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{502, html, ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{503, html, ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{504, html, ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{520, html, ErrUnavailable, ErrOutcomeUnknown, ErrOutcomeUnknown},

		{200, html, ErrNotMisskey, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{304, "", ErrNotMisskey, ErrOutcomeUnknown, ErrOutcomeUnknown},
		{200, `{"ok":`, ErrNotMisskey, ErrOutcomeUnknown, ErrOutcomeUnknown},
	} {
		t.Run(fmt.Sprint(c.status, c.body), func(t *testing.T) {
			t.Parallel()
			client, count := fakeServer(t, answer(c.status, c.body))
			err := read(client)
			checkError(t, err, c.read)
			if e := details(t, err); e.Status != c.status {
				t.Errorf("got status %d", e.Status)
			}
			count.Store(0)
			checkError(t, write(client), c.write)
			checkError(t, upload(client), c.upload)
			if n := count.Load(); n != 2 {
				t.Errorf("two writes made %d requests", n)
			}
		})
	}
}

func TestErrorKeepsCodeOfUnknownOutcome(t *testing.T) {
	client, _ := fakeServer(t, answer(500, misskeyError("INTERNAL_ERROR")))
	err := write(client)
	checkError(t, err, ErrOutcomeUnknown)
	if e := details(t, err); e.Endpoint != "notes/delete" || e.Code != "INTERNAL_ERROR" || e.Message != "Because." {
		t.Errorf("got %+v", e)
	}
}

func TestReadsAreRepeatedOnce(t *testing.T) {
	good := `{"version":"1","uri":"u"}`
	for name, c := range map[string]struct {
		first http.HandlerFunc
		tries int32
	}{
		"bad gateway":     {answer(502, ""), 2},
		"unavailable":     {answer(503, ""), 2},
		"gateway timeout": {answer(504, ""), 2},
		"hang up":         {hangUp, 2},
		"cut off":         {cutOff, 2},
		"rate limit":      {answer(429, ""), 1},
		"internal error":  {answer(500, misskeyError("INTERNAL_ERROR")), 1},
		"refusal":         {answer(400, misskeyError("X")), 1},
		"not JSON":        {answer(200, "x"), 1},
		"redirect":        {func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusFound) }, 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var n atomic.Int32
			client, count := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if n.Add(1) == 1 {
					c.first(w, r)
				} else {
					answer(200, good)(w, r)
				}
			})
			if err := read(client); (err == nil) != (c.tries == 2) || count.Load() != c.tries {
				t.Errorf("got %v after %d tries, want %d tries", err, count.Load(), c.tries)
			}
			client, count = fakeServer(t, c.first)
			if err := read(client); err == nil || count.Load() != c.tries {
				t.Errorf("always failing: got %v after %d tries, want %d", err, count.Load(), c.tries)
			}
		})
	}
}

func TestReadIsNotRepeatedAfterTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	client, count := fakeServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(502)
		cancel()
	})
	if _, err := client.Meta(ctx); err == nil || count.Load() != 1 {
		t.Errorf("got %v after %d tries", err, count.Load())
	}
}

func TestWritesAreSentOnce(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]http.HandlerFunc{
		"hang up":  hangUp,
		"cut off":  cutOff,
		"redirect": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", http.StatusTemporaryRedirect) },
	} {
		t.Run(name, func(t *testing.T) {
			var broken atomic.Bool
			client, count := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if broken.Load() {
					fail(w, r)
				} else {
					answer(204, "")(w, r)
				}
			})
			// net/http itself repeats some requests, but only on a
			// connection that was used before.
			if err := write(client); err != nil {
				t.Fatal(err)
			}
			broken.Store(true)
			checkError(t, write(client), ErrOutcomeUnknown)
			if n := count.Load(); n != 2 {
				t.Errorf("got %d requests, want 2", n)
			}
		})
	}
}

func TestNothingSentIsNoUnknownOutcome(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := l.Addr().String()
	_ = l.Close()
	err = write(clientFor(t, address))
	checkError(t, err, ErrUnavailable)
	if !errors.Is(err, netguard.ErrUnreachable) {
		t.Errorf("the chain of %v lacks the reason", err)
	}

	// A server that does not speak TLS never gets the request.
	client, count := fakeServer(t, answer(204, ""))
	guard, err := netguard.New(client.origin.Host())
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse("https://" + client.origin.Host())
	if err != nil {
		t.Fatal(err)
	}
	checkError(t, write(New(guard, origin, NewKey(secret))), ErrUnavailable)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	checkError(t, client.DeleteNote(ctx, "n"), context.Canceled)

	client.key = NewKey(secret + "\n")
	checkError(t, write(client), ErrKeyRefused)
	if n := count.Load(); n != 0 {
		t.Errorf("%d requests arrived", n)
	}
}

func TestGivingUp(t *testing.T) {
	t.Parallel()
	arrived := make(chan struct{}, 1)
	client, _ := fakeServer(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived <- struct{}{}
		<-r.Context().Done()
	})
	for _, c := range []struct {
		call func(context.Context) error
		kind error
	}{
		{func(ctx context.Context) error { _, err := client.Meta(ctx); return err }, context.Canceled},
		{func(ctx context.Context) error { return client.DeleteNote(ctx, "n") }, ErrOutcomeUnknown},
	} {
		ctx, cancel := context.WithCancel(t.Context())
		go func() { <-arrived; cancel() }()
		err := c.call(ctx)
		checkError(t, err, c.kind)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("%v does not tell that the caller gave up", err)
		}
	}

	// The time limit of the client itself.
	client.api.Timeout = time.Second
	checkError(t, read(client), ErrUnavailable)
	<-arrived
	checkError(t, write(client), ErrOutcomeUnknown)
}

func TestRetryAfter(t *testing.T) {
	t.Parallel()
	for header, want := range map[string]time.Duration{
		"":                              0,
		"soon":                          0,
		"-5":                            0,
		"0":                             time.Second,
		"7":                             7 * time.Second,
		"2000000000":                    maxRetryAfter,
		"99999999999999999999":          0,
		"Mon, 02 Jan 2006 15:04:05 GMT": time.Second,
	} {
		client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Retry-After", header)
			answer(429, misskeyError("RATE_LIMIT_EXCEEDED"))(w, r)
		})
		err := write(client)
		checkError(t, err, ErrRateLimited)
		if got := details(t, err).RetryAfter; got != want {
			t.Errorf("%q: got %v, want %v", header, got, want)
		}
	}
	date := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
	if d := retryAfter(date); d < 59*time.Minute || d > time.Hour {
		t.Errorf("%s: got %v", date, d)
	}
}

// limited answers that a call comes too early, so many times, and then as
// it should.
func limited(times int32, retryAfter string) http.HandlerFunc {
	var n atomic.Int32
	return func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) > times {
			answer(http.StatusOK, `{"version":"1","uri":"https://misskey.example"}`)(w, r)
			return
		}
		w.Header().Set("Retry-After", retryAfter)
		answer(http.StatusTooManyRequests, misskeyError("RATE_LIMIT_EXCEEDED"))(w, r)
	}
}

func TestReadsWaitOutLimits(t *testing.T) {
	t.Parallel()
	place := func() func() { return func() {} }
	for name, c := range map[string]struct {
		times      int32
		retryAfter string
		wait       func() func()
		within     time.Duration
		call       func(context.Context, *Client) error
		calls      int32
		kind       error
	}{
		"once":            {times: 1, retryAfter: "1", wait: place, calls: 2},
		"twice":           {times: 2, retryAfter: "1", wait: place, calls: 3},
		"no longer":       {times: 3, retryAfter: "1", wait: place, calls: 3, kind: ErrRateLimited},
		"too long":        {times: 1, retryAfter: "3", wait: place, calls: 1, kind: ErrRateLimited},
		"nobody knows":    {times: 1, wait: place, calls: 1, kind: ErrRateLimited},
		"too many wait":   {times: 1, retryAfter: "1", wait: func() func() { return nil }, calls: 1, kind: ErrRateLimited},
		"without waiting": {times: 1, retryAfter: "1", calls: 1, kind: ErrRateLimited},
		"no time":         {times: 1, retryAfter: "1", wait: place, within: time.Second / 2, calls: 1, kind: ErrRateLimited},
		"a write": {times: 1, retryAfter: "1", wait: place, calls: 1, kind: ErrRateLimited,
			call: func(ctx context.Context, c *Client) error { return c.DeleteNote(ctx, "n") }},
		"a note": {times: 1, retryAfter: "1", wait: place, calls: 1, kind: ErrRateLimited,
			call: func(ctx context.Context, c *Client) error {
				_, err := c.CreateNote(ctx, NewNote{Text: "a", Visibility: VisibilityHome})
				return err
			}},
		"an upload": {times: 1, retryAfter: "1", wait: place, calls: 1, kind: ErrRateLimited,
			call: func(_ context.Context, c *Client) error { return upload(c) }},
		"a MiAuth key": {times: 1, retryAfter: "1", wait: place, calls: 1, kind: ErrRateLimited,
			call: func(ctx context.Context, c *Client) error { _, err := c.CheckMiAuth(ctx, "s"); return err }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			client, calls := fakeServer(t, limited(c.times, c.retryAfter))
			if c.wait != nil {
				client = client.WaitingOut(c.wait)
			}
			ctx := t.Context()
			if c.within > 0 {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, c.within)
				defer cancel()
			}
			if c.call == nil {
				c.call = func(ctx context.Context, c *Client) error { _, err := c.Meta(ctx); return err }
			}
			err := c.call(ctx, client)
			if c.kind == nil && err != nil {
				t.Error(err)
			}
			if c.kind != nil {
				checkError(t, err, c.kind)
			}
			if n := calls.Load(); n != c.calls {
				t.Errorf("the server was asked %d times, want %d", n, c.calls)
			}
		})
	}
}

func TestErrorTextOfServerIsBounded(t *testing.T) {
	message, err := json.Marshal("\x1b[31m\u202e" + secret + "\n" + strings.Repeat("x", 100000))
	if err != nil {
		t.Fatal(err)
	}
	client, _ := fakeServer(t, answer(400, `{"error":{"code":"X","message":`+string(message)+`}}`))
	err = write(client)
	checkError(t, err, ErrRefused)
	e := details(t, err)
	if e.Code != "X" || len(e.Message) > 2*maxText || !strings.Contains(e.Message, redacted) {
		t.Errorf("got %q, %q", e.Code, e.Message)
	}
	for _, r := range e.Error() + e.Message {
		if !unicode.IsPrint(r) {
			t.Errorf("%q in %q", r, e)
		}
	}
}

// net/http quotes answers it cannot parse.
func TestErrorHidesKeyInBrokenAnswer(t *testing.T) {
	t.Parallel()
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 "+secret+" "+secret+"\r\n\r\n")
		_ = conn.Close()
	})
	checkError(t, write(client), ErrOutcomeUnknown)
	checkError(t, read(client), ErrUnavailable)
}

func TestSwitchingProtocolsIsNoAnswer(t *testing.T) {
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: x\r\n\r\n")
		_, _ = io.Copy(io.Discard, conn)
		_ = conn.Close()
	})
	checkError(t, write(client), ErrOutcomeUnknown)
}

func TestTooLargeAnswer(t *testing.T) {
	t.Parallel()
	calls := map[string]func(*Client) error{
		"meta": func(c *Client) error { _, err := c.Meta(t.Context()); return err },
		"list": func(c *Client) error { _, err := c.HomeTimeline(t.Context(), Paging{}); return err },
		"emojis": func(c *Client) error {
			_, err := c.Emojis(t.Context(), func(Emoji) {})
			return err
		},
	}
	for _, test := range []struct {
		call     string
		size     int
		tooLarge bool
	}{
		{"meta", 1 << 20, false},
		{"meta", 1<<20 + 1, true},
		{"list", 8 << 20, false},
		{"list", 8<<20 + 1, true},
		{"emojis", 8 << 20, false},
		{"emojis", 8<<20 + 1, true},
	} {
		client, _ := fakeServer(t, answer(200, strings.Repeat(" ", test.size)))
		err := calls[test.call](client)
		if errors.Is(err, netguard.ErrTooLarge) != test.tooLarge {
			t.Errorf("%s of %d bytes: got %v", test.call, test.size, err)
		}
		if test.tooLarge {
			checkError(t, err, ErrUnavailable)
		}
	}
}

func TestRequests(t *testing.T) {
	var path, body, auth string
	var response string
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		path, body, auth = r.URL.EscapedPath(), string(data), r.Header.Get("Authorization")
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || r.URL.RawQuery != "" {
			t.Errorf("got %s %s, %v", r.Method, r.URL, r.Header)
		}
		if response == "" {
			w.WriteHeader(204)
		}
		_, _ = io.WriteString(w, response)
	})
	ctx := t.Context()
	p := Paging{UntilID: "u", Limit: 3}
	renote := NewNote{RenoteID: "r", Visibility: VisibilityHome}
	full := NewNote{
		Text: "t", CW: "c", Visibility: VisibilitySpecified, VisibleUserIDs: []string{"a"}, LocalOnly: true, ReplyID: "b",
		FileIDs: []string{"f"}, Poll: &NewPoll{Choices: []string{"x", "y"}, ExpiresAt: time.UnixMilli(1234)},
	}
	createdNote := `{"createdNote":` + noteJSON + `}`

	for _, c := range []struct {
		path, body, response string
		call                 func() error
	}{
		{"meta", `{"detail":false}`, `{"version":"1","uri":"u"}`, func() error { _, err := client.Meta(ctx); return err }},
		{"emojis", `{}`, `{"emojis":[]}`, func() error { _, err := client.Emojis(ctx, func(Emoji) {}); return err }},
		{"i", `{}`, userJSON, func() error { _, err := client.Me(ctx); return err }},
		{"notes/timeline", `{"untilId":"u","limit":3}`, `[]`, func() error { _, err := client.HomeTimeline(ctx, p); return err }},
		{"notes/local-timeline", `{"sinceId":"s"}`, `[]`, func() error { _, err := client.LocalTimeline(ctx, Paging{SinceID: "s"}); return err }},
		{"notes/hybrid-timeline", `{}`, `[]`, func() error { _, err := client.SocialTimeline(ctx, Paging{}); return err }},
		{"notes/global-timeline", `{}`, `[]`, func() error { _, err := client.GlobalTimeline(ctx, Paging{}); return err }},
		{"notes/show", `{"noteId":"n"}`, noteJSON, func() error { _, err := client.Note(ctx, "n"); return err }},
		{"notes/children", `{"noteId":"n","untilId":"u","limit":3}`, `[]`, func() error { _, err := client.NoteChildren(ctx, "n", p); return err }},
		{"notes/conversation", `{"noteId":"n","limit":5,"offset":2}`, `[]`, func() error { _, err := client.NoteConversation(ctx, "n", 5, 2); return err }},
		{"users/show", `{"userId":"a"}`, userJSON, func() error { _, err := client.UserByID(ctx, "a"); return err }},
		{"users/show", `{"username":"a"}`, userJSON, func() error { _, err := client.UserByName(ctx, "a", ""); return err }},
		{"users/show", `{"username":"a","host":"h"}`, userJSON, func() error { _, err := client.UserByName(ctx, "a", "h"); return err }},
		{"users/notes", `{"userId":"a","withReplies":false,"untilId":"u","limit":3}`, `[]`, func() error { _, err := client.UserNotes(ctx, "a", false, p); return err }},
		{"users/followers", `{"userId":"a","untilId":"u","limit":3}`, `[]`, func() error { _, err := client.Followers(ctx, "a", p); return err }},
		{"users/following", `{"userId":"a"}`, `[]`, func() error { _, err := client.Following(ctx, "a", Paging{}); return err }},
		{"following/requests/list", `{"untilId":"u","limit":3}`, `[]`, func() error { _, err := client.FollowRequests(ctx, p); return err }},
		{"i/notifications", `{"untilId":"u","limit":3,"markAsRead":false}`, `[]`, func() error { _, err := client.Notifications(ctx, p); return err }},

		{"notes/create", `{"renoteId":"r","visibility":"home","localOnly":false}`, createdNote, func() error { _, err := client.CreateNote(ctx, renote); return err }},
		{"notes/create", `{"text":"t","cw":"c","visibility":"specified","visibleUserIds":["a"],"localOnly":true,"replyId":"b","fileIds":["f"],
			"poll":{"choices":["x","y"],"multiple":false,"expiresAt":1234}}`, createdNote, func() error { _, err := client.CreateNote(ctx, full); return err }},
		{"notes/delete", `{"noteId":"n"}`, "", func() error { return client.DeleteNote(ctx, "n") }},
		{"notes/reactions/create", `{"noteId":"n","reaction":":a:"}`, "", func() error { return client.React(ctx, "n", ":a:") }},
		{"notes/reactions/delete", `{"noteId":"n"}`, "", func() error { return client.Unreact(ctx, "n") }},
		{"notes/polls/vote", `{"noteId":"n","choice":0}`, "", func() error { return client.Vote(ctx, "n", 0) }},
		{"drive/files/update", `{"fileId":"f","comment":"c","isSensitive":true}`, `{"id":"f"}`, func() error { _, err := client.DescribeFile(ctx, "f", "c", true); return err }},
		{"drive/files/update", `{"fileId":"f","comment":null,"isSensitive":false}`, `{"id":"f"}`, func() error { _, err := client.DescribeFile(ctx, "f", "", false); return err }},
		{"following/create", `{"userId":"a"}`, userJSON, func() error { return client.Follow(ctx, "a") }},
		{"following/delete", `{"userId":"a"}`, userJSON, func() error { return client.Unfollow(ctx, "a") }},
		{"following/requests/accept", `{"userId":"a"}`, "", func() error { return client.AcceptFollowRequest(ctx, "a") }},
		{"following/requests/reject", `{"userId":"a"}`, "", func() error { return client.RejectFollowRequest(ctx, "a") }},
		{"following/requests/cancel", `{"userId":"a"}`, userJSON, func() error { return client.CancelFollowRequest(ctx, "a") }},
		{"notifications/mark-all-as-read", `{}`, "", func() error { return client.MarkNotificationsRead(ctx) }},
		{"i/revoke-token", `{"token":"` + secret + `"}`, "", func() error { return client.RevokeKey(ctx) }},
	} {
		if !slices.Contains(needed, c.path) {
			t.Errorf("%s is not among the endpoints that a server must have", c.path)
		}
		response = c.response
		if err := c.call(); err != nil {
			t.Errorf("%s: %v", c.path, err)
		}
		var got, want any
		if err := errors.Join(json.Unmarshal([]byte(body), &got), json.Unmarshal([]byte(c.body), &want)); err != nil {
			t.Fatal(err)
		}
		if path != "/api/"+c.path || !reflect.DeepEqual(got, want) {
			t.Errorf("got %s %s, want %s %s", path, body, c.path, c.body)
		}
		if auth != "Bearer "+secret {
			t.Errorf("%s: got Authorization %q", c.path, auth)
		}
	}

	anonymous := *client
	anonymous.key = Key{}
	response = `[]`
	if _, err := anonymous.LocalTimeline(ctx, Paging{}); err != nil || auth != "" {
		t.Errorf("without a key: got Authorization %q, %v", auth, err)
	}
}

// Accounts of servers without this endpoint can be used all the same.
func TestHashtagNotes(t *testing.T) {
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if want := `{"tag":"猫","untilId":"u","limit":3}`; r.URL.Path != "/api/notes/search-by-tag" || string(body) != want {
			t.Errorf("got %s %s", r.URL, body)
		}
		_, _ = io.WriteString(w, "["+noteJSON+"]")
	})
	page, err := client.HashtagNotes(t.Context(), "猫", Paging{UntilID: "u", Limit: 3})
	if err != nil || len(page.Items) != 1 {
		t.Errorf("got %+v, %v", page, err)
	}
}

func TestMissingEndpoints(t *testing.T) {
	list := func(names ...string) string {
		data, err := json.Marshal(names)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	for _, r := range probes {
		if !slices.Contains(needed, r.endpoint) {
			t.Errorf("%s is not among the endpoints that a server must have", r.endpoint)
		}
	}
	all := append([]string{"endpoints", "admin/meta"}, needed...)
	for name, c := range map[string]struct {
		answer  http.HandlerFunc
		missing []string
		fails   bool
	}{
		"all":            {answer: answer(200, list(all...))},
		"one is missing": {answer: answer(200, list(slices.DeleteFunc(slices.Clone(all), func(s string) bool { return s == "emojis" })...)), missing: []string{"emojis"}},
		"empty":          {answer: answer(200, `[]`), fails: true},
		"another list":   {answer: answer(200, `["a"]`), fails: true},
		"another thing":  {answer: answer(200, `{"endpoints":[]}`), fails: true},
		"unknown":        {answer: answer(404, misskeyError("UNKNOWN_API_ENDPOINT")), fails: true},
		"refused":        {answer: answer(403, ``), fails: true},
	} {
		client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/endpoints" || r.Header.Get("Authorization") != "" {
				t.Errorf("%s: got %s, %v", name, r.URL, r.Header)
			}
			c.answer(w, r)
		})
		missing, err := client.MissingEndpoints(t.Context())
		if (err != nil) != c.fails || !slices.Equal(missing, c.missing) {
			t.Errorf("%s: got %v, %v", name, missing, err)
		}
	}
}

func TestKeysRevokeThemselves(t *testing.T) {
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		want   bool
		fails  bool
	}{
		"yes":           {answer: answer(400, misskeyError("INVALID_PARAM")), want: true},
		"no":            {answer: answer(400, misskeyError("ACCESS_DENIED"))},
		"another error": {answer: answer(401, misskeyError("CREDENTIAL_REQUIRED")), fails: true},
		"a proxy":       {answer: answer(403, ``), fails: true},
		"no error":      {answer: answer(204, ``), fails: true},
	} {
		client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			if body, _ := io.ReadAll(r.Body); r.URL.Path != "/api/i/revoke-token" || r.Header.Get("Authorization") != "" || string(body) != "{}" {
				t.Errorf("%s: got %s, %v, %s", name, r.URL, r.Header, body)
			}
			c.answer(w, r)
		})
		got, err := client.KeysRevokeThemselves(t.Context())
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: got %v, %v", name, got, err)
		}
	}
}

func TestNoteParameters(t *testing.T) {
	const others = `{"name":"text","type":"String"},{"name":"visibility","type":"String"}`
	yes, no := NoteParameters{Known: true, LocalOnly: true}, NoteParameters{Known: true}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		want   NoteParameters
		fails  bool
	}{
		"takes it":          {answer: answer(200, `{"params":[`+others+`,{"name":"localOnly","type":"Boolean"}]}`), want: yes},
		"has more":          {answer: answer(200, `{"params":[`+others+`,{"name":"searchableBy"}]}`), want: NoteParameters{Known: true, SearchableBy: true}},
		"does not":          {answer: answer(200, `{"params":[`+others+`]}`), want: no},
		"no such endpoint":  {answer: answer(204, ``)},
		"null":              {answer: answer(200, `null`)},
		"empty list":        {answer: answer(200, `{"params":[]}`)},
		"another list":      {answer: answer(200, `{"params":[{"name":"localOnly"}]}`)},
		"another thing":     {answer: answer(200, `["localOnly"]`)},
		"cannot be asked":   {answer: answer(404, misskeyError("UNKNOWN_API_ENDPOINT"))},
		"only with a key":   {answer: answer(401, misskeyError("CREDENTIAL_REQUIRED"))},
		"too often":         {answer: answer(429, misskeyError("RATE_LIMIT_EXCEEDED")), fails: true},
		"failure":           {answer: answer(500, misskeyError("INTERNAL_ERROR")), fails: true},
		"a proxy":           {answer: answer(502, ``), fails: true},
		"a page of a proxy": {answer: answer(200, `<html>`), fails: true},
	} {
		client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			if body, _ := io.ReadAll(r.Body); r.URL.Path != "/api/endpoint" || r.Header.Get("Authorization") != "" || string(body) != `{"endpoint":"notes/create"}` {
				t.Errorf("%s: got %s, %v, %s", name, r.URL, r.Header, body)
			}
			c.answer(w, r)
		})
		got, err := client.NoteParameters(t.Context())
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%s: got %+v, %v", name, got, err)
		}
	}
}

func TestCreateNoteNeedsVisibility(t *testing.T) {
	client, count := fakeServer(t, answer(200, `{}`))
	if _, err := client.CreateNote(t.Context(), NewNote{Text: "secret plans"}); err == nil || count.Load() != 0 {
		t.Errorf("got %v after %d requests", err, count.Load())
	}
}

func TestCreatedNoteIsNoFailure(t *testing.T) {
	odd := with(t, noteJSON, `{"files":7,"createdAt":"yesterday"}`)
	client, _ := fakeServer(t, answer(200, `{"createdNote":`+odd+`}`))
	n, err := client.CreateNote(t.Context(), NewNote{Text: "a", Visibility: VisibilityHome})
	if err != nil || n.ID != "n1" {
		t.Errorf("got %+v, %v", n, err)
	}
	client, _ = fakeServer(t, answer(200, `{"createdNote":{}}`))
	_, err = client.CreateNote(t.Context(), NewNote{Text: "a", Visibility: VisibilityHome})
	checkError(t, err, ErrOutcomeUnknown)
}

func TestCheckMiAuth(t *testing.T) {
	const session = "s3ssion/../x"
	check := func(h http.HandlerFunc) (Approval, error) {
		client, count := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.URL.EscapedPath(); got != "/api/miauth/s3ssion%2F..%2Fx/check" {
				t.Errorf("got path %s", got)
			}
			if r.Header.Get("Authorization") != "" {
				t.Error("sent the key")
			}
			h(w, r)
		})
		a, err := client.CheckMiAuth(t.Context(), session)
		if n := count.Load(); n != 1 {
			t.Errorf("got %d requests, want 1", n)
		}
		return a, err
	}

	a, err := check(answer(200, `{"ok":true,"token":"`+secret+`","user":`+userJSON+`}`))
	if err != nil || !a.OK || a.Key.Reveal() != secret || a.User.ID != "u1" {
		t.Errorf("got %+v, %v", a, err)
	}
	// The key is given out once, so nothing may make it get lost.
	a, err = check(answer(200, `{"ok":true,"token":"`+secret+`","user":{"id":7}}`))
	if err != nil || a.Key.Reveal() != secret {
		t.Errorf("odd user: got %+v, %v", a, err)
	}
	a, err = check(answer(200, `{"ok":false}`))
	if err != nil || a.OK || !a.Key.IsZero() {
		t.Errorf("not approved: got %+v, %v", a, err)
	}

	for _, h := range []http.HandlerFunc{
		hangUp, answer(502, ""), answer(200, `{}`), answer(200, `{"ok":true}`), answer(200, "<html>"),
	} {
		_, err := check(h)
		checkError(t, err, ErrOutcomeUnknown)
		if strings.Contains(err.Error(), "s3ssion") {
			t.Errorf("shows the session: %v", err)
		}
	}
}

func TestUpload(t *testing.T) {
	const content = "some bytes"
	name := "\u5199\u771f \"1\".png"
	for _, size := range []int64{0, int64(len(content))} {
		client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+secret {
				t.Error("the key is not in the header")
			}
			if known := r.ContentLength > 0; known != (size > 0) {
				t.Errorf("got length %d for size %d", r.ContentLength, size)
			}
			form, err := r.MultipartReader()
			if err != nil {
				t.Error(err)
				return
			}
			var got []string
			for {
				part, err := form.NextPart()
				if err != nil {
					break
				}
				data, _ := io.ReadAll(part)
				got = append(got, part.FormName()+"="+string(data))
			}
			want := []string{"force=true", "isSensitive=true", "name=" + name, "comment=c", "file=" + content}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("got %q, want %q", got, want)
			}
			_, _ = io.WriteString(w, `{"id":"f1","name":"x","comment":"c"}`)
		})
		// One byte at a time, to pass every state of the reader.
		f, err := client.Upload(t.Context(), NewFile{
			Name: name, Comment: "c", Sensitive: true, Size: size, Content: iotest.OneByteReader(strings.NewReader(content)),
		})
		if err != nil || f.ID != "f1" {
			t.Errorf("got %+v, %v", f, err)
		}
	}
}

// Misskey must see the beginning of a file before the end is there.
// A server may answer with a file that it has already.
func TestUploadDescribesTheFile(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		comment, answered string
		described         bool
	}{
		"as sent":             {"c", "c", false},
		"another description": {"c", "other", true},
		"none was given":      {"", "other", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var described atomic.Bool
			client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.URL.Path == "/api/drive/files/update" {
					described.Store(strings.Contains(string(body), `"comment":"c"`))
					_, _ = io.WriteString(w, `{"id":"f","comment":"c"}`)
					return
				}
				_, _ = fmt.Fprintf(w, `{"id":"f","comment":%q}`, c.answered)
			})
			f, err := client.Upload(t.Context(), NewFile{Name: "a", Comment: c.comment, Content: strings.NewReader("some bytes")})
			if err != nil || f.ID != "f" || c.comment != "" && f.Comment != c.comment {
				t.Errorf("got %+v, %v", f, err)
			}
			if described.Load() != c.described {
				t.Errorf("described again: %v", described.Load())
			}
		})
	}
}

func TestUploadStreams(t *testing.T) {
	arrived := make(chan struct{})
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		form, err := r.MultipartReader()
		if err != nil {
			t.Error(err)
			return
		}
		for {
			part, err := form.NextPart()
			if err != nil {
				break
			}
			if part.FormName() == "file" {
				_, _ = io.ReadFull(part, make([]byte, 1000))
				close(arrived)
			}
		}
		_, _ = io.WriteString(w, `{"id":"f1"}`)
	})
	pr, pw := io.Pipe()
	go func() {
		// More than the buffers on the way hold back.
		_, _ = pw.Write(make([]byte, 1<<20))
		select {
		case <-arrived:
			_ = pw.Close()
		case <-time.After(10 * time.Second):
			_ = pw.CloseWithError(errors.New("nothing arrived"))
		}
	}()
	if _, err := client.Upload(t.Context(), NewFile{Content: pr}); err != nil {
		t.Error(err)
	}
}

func TestUploadCutShortIsNoUnknownOutcome(t *testing.T) {
	client, _ := fakeServer(t, answer(200, `{"id":"f1"}`))
	broken := errors.New("broken file")
	for name, c := range map[string]struct {
		file NewFile
		want error
	}{
		"failing": {NewFile{Content: io.MultiReader(strings.NewReader("abc"), iotest.ErrReader(broken))}, broken},
		"short":   {NewFile{Content: strings.NewReader("abc"), Size: 5}, nil},
		"long":    {NewFile{Content: strings.NewReader("abcdefg"), Size: 5}, nil},
	} {
		_, err := client.Upload(t.Context(), c.file)
		if err == nil || errors.Is(err, ErrOutcomeUnknown) || !strings.Contains(err.Error(), "reading the file") {
			t.Errorf("%s: got %v", name, err)
		}
		if c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}

	// The server hangs up in the middle.
	client, _ = fakeServer(t, func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	_, err := client.Upload(t.Context(), NewFile{Content: io.MultiReader(strings.NewReader("abc"), endless{})})
	checkError(t, err, ErrUnavailable)
}

type endless struct{}

func (endless) Read(p []byte) (int, error) { return len(p), nil }

func TestQuotes(t *testing.T) {
	client := clientFor(t, "127.0.0.1:1")
	if !client.Quotes("x"+secret+"y") || client.Quotes("x") || client.Quotes("") {
		t.Error("the key was not told from other text")
	}
	if (&Client{}).Quotes("x") {
		t.Error("no key is in every text")
	}
}
