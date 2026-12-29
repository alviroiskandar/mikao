package mastodon

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"mikao/internal/formfile"
	"mikao/internal/netguard"
)

const (
	// retryPause is the shortest time before a read is repeated.
	retryPause = 200 * time.Millisecond
	// maxLimitWait is the longest time for which a read waits until a limit
	// allows it, limitWaits how often it does, and limitSpread how much
	// longer it waits at most, so that not all come back at once.
	maxLimitWait = 2 * time.Second
	limitWaits   = 2
	limitSpread  = 300 * time.Millisecond
)

// Client calls one server, for one account or anonymously. It may be
// used concurrently.
type Client struct {
	guard  *netguard.Guard
	origin netguard.Origin
	token  Secret
	api    *http.Client
	list   *http.Client
	upload *http.Client
	stream *http.Client
	turn   func(context.Context) (leave func(), err error)
	wait   func() (leave func())
}

// New returns a Client. With the zero Secret it makes anonymous calls.
func New(g *netguard.Guard, origin netguard.Origin, token Secret) *Client {
	return &Client{
		guard: g, origin: origin, token: token,
		api: g.Client(netguard.API), list: g.Client(netguard.List), upload: g.Client(uploadLimits), stream: g.Client(netguard.Streaming),
	}
}

// InTurn returns a Client that calls wait before each call, and leave when
// the answer has been read and decoded. This limits how many answers are in
// memory. Two calls do without: uploads, which can take long and have short
// answers, and RevokeToken, which must not fail because of others.
func (c *Client) InTurn(wait func(context.Context) (leave func(), err error)) *Client {
	limited := *c
	limited.turn = wait
	return &limited
}

// WaitingOut returns a Client whose reads wait if the server allows them
// again within a moment, instead of failing at once. Before they wait they
// call wait, and leave afterwards. If wait returns nil, too many wait
// already, and the read fails. What changes something never waits.
func (c *Client) WaitingOut(wait func() (leave func())) *Client {
	patient := *c
	patient.wait = wait
	return &patient
}

// Quotes reports whether a text of the server contains the client's token,
// which the server knows. Such a text must not be stored or shown.
func (c *Client) Quotes(text string) bool {
	return !c.token.IsZero() && strings.Contains(text, c.token.Reveal())
}

type request struct {
	method string // GET if it is empty
	path   string
	name   string     // for errors, in place of a path with something in it
	query  url.Values // of the URL, so nothing secret
	// form is sent as the body. Its secrets must be in secrets too, which
	// keeps them out of errors.
	form      url.Values
	params    any            // sent as JSON, in place of form
	file      *formfile.Body // sent in place of both
	key       string         // see NewStatus.Key
	secrets   []Secret
	list      bool // allows a longer answer
	urgent    bool // does not wait for its turn
	anonymous bool // leaves out the token
	// change marks calls that change something. They are not repeated.
	change bool
	// decode reads the answer. It is nil if there is nothing to read.
	decode func(answer) error
}

// answer is a successful one.
type answer struct {
	status int
	header http.Header
	body   []byte
}

func (r request) call() string {
	name := r.name
	if name == "" {
		name = r.path
	}
	return r.httpMethod() + " " + name
}

func (r request) httpMethod() string {
	if r.method == "" {
		return http.MethodGet
	}
	return r.method
}

func (c *Client) do(ctx context.Context, r request) error {
	err := c.sendAgain(ctx, r)
	for range limitWaits {
		if !c.waitForLimit(ctx, r, err) {
			break
		}
		err = c.sendAgain(ctx, r)
	}
	return err
}

// waitForLimit waits until the server allows a read again. It returns false
// if err is another one, or if waiting is of no use.
func (c *Client) waitForLimit(ctx context.Context, r request, err error) bool {
	var e *Error
	if r.change || c.wait == nil || !errors.As(err, &e) || !errors.Is(e.Kind, ErrRateLimited) ||
		e.RetryAfter == 0 || e.RetryAfter > maxLimitWait {
		return false
	}
	pause := e.RetryAfter + rand.N(limitSpread) //nolint:gosec // spreads load, not a secret
	if end, ok := ctx.Deadline(); ok && time.Until(end) <= pause {
		return false // The limit says more than that the time is up.
	}
	leave := c.wait()
	if leave == nil {
		return false
	}
	defer leave()
	return sleep(ctx, pause) == nil
}

// sendAgain repeats a read once if the connection or a gateway failed.
func (c *Client) sendAgain(ctx context.Context, r request) error {
	err := c.send(ctx, r)
	var e *Error
	if r.change || !errors.As(err, &e) || !e.transient {
		return err
	}
	if sleep(ctx, retryPause+rand.N(retryPause)) != nil { //nolint:gosec // spreads load, not a secret
		return err
	}
	return c.send(ctx, r)
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

func (c *Client) send(ctx context.Context, r request) error {
	withToken := !r.anonymous && !c.token.IsZero()
	secrets := append([]Secret{c.token}, r.secrets...)
	if withToken && !c.token.usable() {
		return &Error{Call: r.call(), Kind: ErrTokenRefused, Detail: "the token has characters no token has; nothing was sent"}
	}
	if err := ctx.Err(); err != nil {
		return &Error{Call: r.call(), Kind: err}
	}
	if c.turn != nil && r.file == nil && !r.urgent {
		leave, err := c.turn(ctx)
		if err != nil {
			kind := ErrBusy
			if errors.Is(err, context.Canceled) {
				kind = context.Canceled
			}
			return &Error{Call: r.call(), Kind: kind, Detail: "nothing was sent"}
		}
		defer leave()
	}

	// Nothing is sent before there is a connection, which includes the
	// TLS handshake.
	var connected atomic.Bool
	req, err := c.newRequest(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	}), r, withToken)
	if err != nil {
		return &Error{Call: r.call(), Kind: ErrRefused, Detail: clean(err.Error(), secrets)}
	}

	// mayHaveActed reports whether the server can have received enough to
	// change something. It ignores a file that is cut short.
	mayHaveActed := func() bool {
		return r.change && connected.Load() && (r.file == nil || r.file.Complete())
	}

	client := c.api
	switch {
	case r.file != nil:
		client = c.upload
	case r.list:
		client = c.list
	}
	var data []byte
	resp, err := client.Do(req)
	if err == nil {
		// After "101 Switching Protocols" the body would never end.
		if resp.StatusCode >= 200 {
			data, err = io.ReadAll(resp.Body)
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			// The status says enough if the explanation is cut off.
			return refusal(r, resp, data, withToken, mayHaveActed(), secrets)
		}
	}
	if err != nil {
		if r.file != nil && !r.file.Complete() {
			if cause := r.file.Err(); cause != nil {
				return fmt.Errorf("%s: %w", r.call(), cause)
			}
		}
		return transportError(ctx, r, err, connected.Load(), mayHaveActed(), secrets)
	}

	if err := read(r, answer{resp.StatusCode, resp.Header, data}); err != nil {
		e := &Error{Call: r.call(), Kind: ErrNotMastodon, Status: resp.StatusCode, Detail: clean(err.Error(), secrets)}
		if mayHaveActed() {
			e.Kind = ErrOutcomeUnknown
		}
		return e
	}
	return nil
}

func (c *Client) newRequest(ctx context.Context, r request, withToken bool) (*http.Request, error) {
	target := c.origin.String() + r.path
	if len(r.query) > 0 {
		target += "?" + r.query.Encode()
	}
	var body io.Reader
	var contentType string
	switch {
	case r.file != nil:
		body, contentType = r.file, r.file.ContentType()
	case r.params != nil:
		data, err := json.Marshal(r.params)
		if err != nil {
			return nil, err
		}
		body, contentType = bytes.NewReader(data), "application/json"
	case r.form != nil:
		body, contentType = strings.NewReader(r.form.Encode()), "application/x-www-form-urlencoded"
	}
	// net/http repeats a POST by itself only if it wrote none of it.
	req, err := http.NewRequestWithContext(ctx, r.httpMethod(), target, body)
	if err != nil {
		return nil, err
	}
	if r.file != nil {
		req.ContentLength = r.file.Length()
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if r.key != "" {
		// In small letters: net/http takes the usual spelling for a promise
		// that the request can be repeated, and does so if the connection
		// breaks. But the server may have made the post and not have
		// remembered the key.
		req.Header["idempotency-key"] = []string{r.key}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "mikao")
	if withToken {
		req.Header.Set("Authorization", "Bearer "+c.token.Reveal())
	}
	return req, nil
}

// refusal makes the error for an answer with status 400 or higher.
func refusal(r request, resp *http.Response, data []byte, withToken, mayHaveActed bool, secrets []Secret) error {
	status := resp.StatusCode
	e := &Error{Call: r.call(), Status: status}
	var isMastodon bool
	e.Code, e.Message, isMastodon = explanation(data, secrets)
	e.Unexpected = unexpected(data, secrets)
	e.Kind = kindOf(status, resp.Header.Get("WWW-Authenticate"), e.Code, isMastodon, withToken)
	switch {
	case mayHaveActed && errors.Is(e.Kind, ErrUnavailable):
		e.Kind = ErrOutcomeUnknown
	case errors.Is(e.Kind, ErrRateLimited):
		e.RetryAfter = retryAfter(resp.Header)
	case status == http.StatusBadGateway, status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout:
		e.transient = true
	}
	return e
}

// transportError makes the error for a call without a complete answer.
func transportError(ctx context.Context, r request, err error, connected, mayHaveActed bool, secrets []Secret) error {
	// The text of url.Error has the URL.
	var inURL *url.Error
	if errors.As(err, &inURL) {
		err = inURL.Err
	}
	e := &Error{Call: r.call(), Kind: ErrUnavailable, Detail: clean(err.Error(), secrets)}

	// Other errors stay out of the chain: they can quote the server.
	var dial *netguard.DialError
	isDial := errors.As(err, &dial)
	switch {
	case isDial:
		e.cause = dial
	case ctx.Err() != nil:
		e.cause = ctx.Err()
	default:
		for _, known := range []error{netguard.ErrRedirect, netguard.ErrTooLarge, netguard.ErrNotHTTPS} {
			if errors.Is(err, known) {
				e.cause = known
			}
		}
	}

	var timeout interface{ Timeout() bool }
	timedOut := errors.As(err, &timeout) && timeout.Timeout()
	switch {
	case mayHaveActed && !isDial:
		e.Kind = ErrOutcomeUnknown
	case ctx.Err() != nil:
		e.Kind, e.cause = ctx.Err(), nil
	case errors.Is(err, netguard.ErrRedirect):
		e.Kind = ErrNotMastodon
	case timedOut:
	case isDial:
		e.transient = errors.Is(dial, netguard.ErrUnreachable)
	default:
		e.transient = connected && e.cause == nil
	}
	return e
}

func read(r request, a answer) error {
	switch {
	case a.status < 200 || a.status > 299:
		return errors.New("unexpected status")
	case r.decode != nil:
		return r.decode(a)
	case len(a.body) > 0 && !json.Valid(a.body):
		// Something else answered, such as the login page of a proxy.
		return errors.New("the answer is not JSON")
	}
	return nil
}

func readOne[T element](ctx context.Context, c *Client, r request) (T, error) {
	var v T
	r.decode = func(a answer) (err error) {
		v, err = decodeOne[T](a.body)
		return err
	}
	err := c.do(ctx, r)
	return v, err
}
