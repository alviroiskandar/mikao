package mastodon

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode"

	"mikao/internal/netguard"
)

// fakeServer runs h as a Mastodon server and returns a client for it, with
// a count of the requests that arrived.
func fakeServer(t *testing.T, h http.HandlerFunc) (*Client, *atomic.Int32) {
	t.Helper()
	var count atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	address := srv.Listener.Addr().String()
	guard, err := netguard.New(address)
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse("http://" + address)
	if err != nil {
		t.Fatal(err)
	}
	return New(guard, origin, NewSecret(secret)), &count
}

func answers(status int, body string, header ...string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		for i := 0; i < len(header); i += 2 {
			w.Header().Add(header[i], header[i+1])
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}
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
	_, _ = io.WriteString(w, `{"id":`)
}

var testApp = App{"client", NewSecret("app-" + secret)}

func readCall(c *Client) error   { _, err := c.Me(context.Background()); return err }
func changeCall(c *Client) error { return c.RevokeToken(context.Background(), testApp) }

var kinds = []error{
	ErrTokenRefused, ErrScopeMissing, ErrForbidden, ErrRateLimited, ErrNotFound, ErrRefused, ErrLoginNeeded,
	ErrUnavailable, ErrBusy, ErrNotMastodon, ErrTurnedAway, ErrOutcomeUnknown,
}

func checkError(t *testing.T, err, kind error) {
	t.Helper()
	_ = checked(t, err, kind)
}

// checked compares the kind, makes sure that the error has no other kind and
// hides the secrets, and returns it.
func checked(t *testing.T, err, kind error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("got %v, want an *Error", err)
	}
	if !errors.Is(err, kind) {
		t.Errorf("got %v, want %v", err, kind)
	}
	for _, other := range kinds {
		if !errors.Is(kind, other) && errors.Is(err, other) {
			t.Errorf("%v is also %v", err, other)
		}
	}
	checkSecret(t, err)
	return e
}

func TestErrorKinds(t *testing.T) {
	t.Parallel()
	const (
		html    = "<html>Sign in</html>"
		apiText = `{"error":"\u30a2\u30af\u30bb\u30b9"}` // in the user's language
	)
	challenge := func(reason string) string {
		return `Bearer realm="Doorkeeper", error="` + reason + `", error_description="x"`
	}
	for name, c := range map[string]struct {
		status       int
		body         string
		challenge    string
		read, change error
	}{
		"revoked token":       {401, apiText, challenge("invalid_token"), ErrTokenRefused, ErrLoginNeeded},
		"proxy with password": {401, html, `Basic realm="x"`, ErrNotMastodon, ErrNotMastodon},
		"proxy with bearer":   {401, html, challenge("invalid_token"), ErrNotMastodon, ErrNotMastodon},
		"no reason":           {401, apiText, "", ErrNotMastodon, ErrLoginNeeded},
		"scope":               {403, apiText, challenge("insufficient_scope"), ErrScopeMissing, ErrScopeMissing},
		"disabled account":    {403, apiText, "", ErrForbidden, ErrForbidden},
		"blocked address":     {403, html, "", ErrTurnedAway, ErrTurnedAway},
		"not found":           {404, apiText, "", ErrNotFound, ErrNotFound},
		"gone":                {410, apiText, "", ErrNotFound, ErrNotFound},
		"no such page":        {404, html, "", ErrNotMastodon, ErrNotMastodon},
		"not valid":           {422, apiText, "", ErrRefused, ErrRefused},
		"other form":          {400, `{"error":{"code":"X"}}`, "", ErrNotMastodon, ErrNotMastodon},
		"wrong client":        {401, `{"error":"invalid_client","error_description":"x"}`, "", ErrRefused, ErrRefused},
		"rate limit":          {429, apiText, "", ErrRateLimited, ErrRateLimited},
		"limit of a proxy":    {429, html, "", ErrRateLimited, ErrRateLimited},
		"timeout":             {408, html, "", ErrUnavailable, ErrOutcomeUnknown},
		"internal error":      {500, apiText, "", ErrUnavailable, ErrOutcomeUnknown},
		"unavailable":         {503, apiText, "", ErrUnavailable, ErrOutcomeUnknown},
		"cloudflare":          {520, html, "", ErrUnavailable, ErrOutcomeUnknown},
		"not JSON":            {200, html, "", ErrNotMastodon, ErrOutcomeUnknown},
		"not modified":        {304, "", "", ErrNotMastodon, ErrOutcomeUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var header []string
			if c.challenge != "" {
				header = []string{"WWW-Authenticate", c.challenge}
			}
			client, count := fakeServer(t, answers(c.status, c.body, header...))
			if e := checked(t, readCall(client), c.read); e.Status != c.status || e.Call != "GET /api/v1/accounts/verify_credentials" {
				t.Errorf("got %+v", e)
			}
			count.Store(0)
			checkError(t, changeCall(client), c.change)
			if n := count.Load(); n != 1 {
				t.Errorf("a change made %d requests", n)
			}
		})
	}
}

func TestReadsAreRepeatedOnce(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		first http.HandlerFunc
		tries int32
	}{
		"bad gateway":     {answers(502, ""), 2},
		"unavailable":     {answers(503, ""), 2},
		"gateway timeout": {answers(504, ""), 2},
		"hang up":         {hangUp, 2},
		"cut off":         {cutOff, 2},
		"rate limit":      {answers(429, ""), 1},
		"internal error":  {answers(500, `{"error":"x"}`), 1},
		"refusal":         {answers(422, `{"error":"x"}`), 1},
		"not JSON":        {answers(200, "x"), 1},
		"redirect":        {answers(302, "", "Location", "/"), 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var n atomic.Int32
			client, count := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if n.Add(1) == 1 {
					c.first(w, r)
				} else {
					answers(200, accountJSON)(w, r)
				}
			})
			if err := readCall(client); (err == nil) != (c.tries == 2) || count.Load() != c.tries {
				t.Errorf("got %v after %d tries, want %d tries", err, count.Load(), c.tries)
			}
			client, count = fakeServer(t, c.first)
			if err := readCall(client); err == nil || count.Load() != c.tries {
				t.Errorf("always failing: got %v after %d tries, want %d", err, count.Load(), c.tries)
			}
		})
	}
}

func TestChangesAreSentOnce(t *testing.T) {
	t.Parallel()
	for name, fail := range map[string]http.HandlerFunc{
		"hang up":  hangUp,
		"cut off":  cutOff,
		"redirect": answers(307, "", "Location", "/"),
	} {
		t.Run(name, func(t *testing.T) {
			client, count := fakeServer(t, fail)
			checkError(t, changeCall(client), ErrOutcomeUnknown)
			if n := count.Load(); n != 1 {
				t.Errorf("got %d requests", n)
			}
		})
	}
}

func TestUnreachableServer(t *testing.T) {
	guard, err := netguard.New("127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	origin, err := guard.Parse("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	client := New(guard, origin, NewSecret(secret))
	for _, call := range []func(*Client) error{readCall, changeCall} {
		err := call(client)
		checkError(t, err, ErrUnavailable)
		if !errors.Is(err, netguard.ErrUnreachable) {
			t.Errorf("got %v", err)
		}
	}
}

func TestCallerGivesUp(t *testing.T) {
	t.Parallel()
	arrived, done := make(chan struct{}, 1), make(chan struct{})
	client, count := fakeServer(t, func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		arrived <- struct{}{}
		<-done
	})
	defer close(done)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := client.Me(ctx)
	checkError(t, err, context.Canceled)
	if n := count.Load(); n != 0 {
		t.Errorf("got %d requests", n)
	}
	for change, call := range map[bool]func(context.Context) error{
		false: func(ctx context.Context) error { _, err := client.Me(ctx); return err },
		true:  func(ctx context.Context) error { return client.RevokeToken(ctx, testApp) },
	} {
		ctx, cancel := context.WithCancel(t.Context())
		go func() { <-arrived; cancel() }()
		err := call(ctx)
		if want := map[bool]error{false: context.Canceled, true: ErrOutcomeUnknown}[change]; !errors.Is(err, want) {
			t.Errorf("got %v, want %v", err, want)
		}
	}
}

func TestInTurn(t *testing.T) {
	client, count := fakeServer(t, answers(200, accountJSON))
	var waited, left int
	limited := client.InTurn(func(context.Context) (func(), error) { waited++; return func() { left++ }, nil })
	if err := errors.Join(readCall(limited), changeCall(limited)); err != nil || waited != 1 || left != 1 {
		t.Errorf("waited %d times, left %d times, %v", waited, left, err)
	}
	count.Store(0)
	for cause, want := range map[error]error{context.DeadlineExceeded: ErrBusy, context.Canceled: context.Canceled} {
		full := client.InTurn(func(context.Context) (func(), error) { return nil, cause })
		checkError(t, readCall(full), want)
	}
	if n := count.Load(); n != 0 {
		t.Errorf("got %d requests", n)
	}
}

func TestRetryAfter(t *testing.T) {
	t.Parallel()
	in := func(d time.Duration, layout string) string { return time.Now().Add(d).UTC().Format(layout) }
	const mastodons = "2006-01-02T15:04:05.000000Z"
	for _, c := range []struct {
		retry, reset string
		want         time.Duration
	}{
		{"", "", 0},
		{"soon", "later", 0},
		{"0", "", time.Second},
		{"7", in(time.Hour, mastodons), 7 * time.Second},
		{"2000000000", "", maxRetryAfter},
		{in(time.Hour, http.TimeFormat), "", time.Hour},
		{"", in(4*time.Minute, mastodons), 4 * time.Minute},
		{"", in(-time.Minute, mastodons), time.Second},
	} {
		client, _ := fakeServer(t, answers(429, `{"error":"x"}`, "Retry-After", c.retry, "X-RateLimit-Reset", c.reset))
		got := checked(t, readCall(client), ErrRateLimited).RetryAfter
		if d := c.want - got; d < 0 || d > 5*time.Second {
			t.Errorf("%q, %q: got %v, want %v", c.retry, c.reset, got, c.want)
		}
	}
}

func TestErrorTextOfServerIsBounded(t *testing.T) {
	client, _ := fakeServer(t, answers(422, `{"error":"\u001b[31m\u202e`+secret+`\n`+strings.Repeat("x", 100000)+`"}`))
	e := checked(t, readCall(client), ErrRefused)
	if len(e.Message) > 2*maxText || !strings.Contains(e.Message, redacted) {
		t.Errorf("got %q", e.Message)
	}
	for _, r := range e.Error() + e.Message {
		if !unicode.IsPrint(r) {
			t.Errorf("%q in %q", r, e)
		}
	}
}

// net/http quotes answers it cannot parse.
func TestErrorHidesSecretsInBrokenAnswer(t *testing.T) {
	t.Parallel()
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		_, _ = io.WriteString(conn, "HTTP/1.1 "+secret+" app-"+secret+"\r\n\r\n")
		_ = conn.Close()
	})
	checkError(t, changeCall(client), ErrOutcomeUnknown)
	checkError(t, readCall(client), ErrUnavailable)
}

func TestTooLargeAnswer(t *testing.T) {
	t.Parallel()
	for size, tooLarge := range map[int]bool{1 << 20: false, 1<<20 + 1: true} {
		client, _ := fakeServer(t, answers(200, strings.Repeat(" ", size)))
		if err := readCall(client); errors.Is(err, netguard.ErrTooLarge) != tooLarge {
			t.Errorf("%d bytes: got %v", size, err)
		}
	}
}

func TestTokenThatNobodyHas(t *testing.T) {
	client, count := fakeServer(t, answers(200, accountJSON))
	client.token = NewSecret("a\r\nX: y")
	checkError(t, readCall(client), ErrTokenRefused)
	if n := count.Load(); n != 0 {
		t.Errorf("got %d requests", n)
	}
}

func TestQuotes(t *testing.T) {
	client := &Client{token: NewSecret(secret)}
	if !client.Quotes("x"+secret+"y") || client.Quotes("x") || (&Client{}).Quotes("x") {
		t.Error("the token was not told from other text")
	}
}

// sent is a request that arrived at a fake server.
type sent struct {
	method, path  string
	query, form   url.Values
	authorization string
}

// recorder answers everything with body and keeps the last request.
func recorder(t *testing.T, body *string) (*Client, *sent) {
	t.Helper()
	var last sent
	client, _ := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		form, err := url.ParseQuery(string(data))
		if err != nil {
			t.Error(err)
		}
		last = sent{r.Method, r.URL.EscapedPath(), r.URL.Query(), form, r.Header.Get("Authorization")}
		_, _ = io.WriteString(w, *body)
	})
	return client, &last
}

func TestReadsWaitOutLimits(t *testing.T) {
	t.Parallel()
	place := func() func() { return func() {} }
	for name, c := range map[string]struct {
		times      int32
		retryAfter time.Duration
		wait       func() func()
		call       func(*Client) error
		calls      int32
		kind       error
	}{
		"once":            {1, time.Second, place, readCall, 2, nil},
		"no longer":       {3, time.Second, place, readCall, 3, ErrRateLimited},
		"minutes":         {1, 5 * time.Minute, place, readCall, 1, ErrRateLimited},
		"too many wait":   {1, time.Second, func() func() { return nil }, readCall, 1, ErrRateLimited},
		"without waiting": {1, time.Second, nil, readCall, 1, ErrRateLimited},
		"a change":        {1, time.Second, place, changeCall, 1, ErrRateLimited},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var asked atomic.Int32
			client, calls := fakeServer(t, func(w http.ResponseWriter, r *http.Request) {
				if asked.Add(1) > c.times {
					answers(200, accountJSON)(w, r)
					return
				}
				answers(429, `{"error":"x"}`, "X-RateLimit-Reset", time.Now().Add(c.retryAfter).Format(time.RFC3339Nano))(w, r)
			})
			if c.wait != nil {
				client = client.WaitingOut(c.wait)
			}
			if err := c.call(client); c.kind != nil {
				checkError(t, err, c.kind)
			} else if err != nil {
				t.Error(err)
			}
			if n := calls.Load(); n != c.calls {
				t.Errorf("the server was asked %d times, want %d", n, c.calls)
			}
		})
	}
}
