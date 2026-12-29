package misskey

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

// uploadLimits leave time to pass a file on from a browser with a slow
// connection. The caller's context may end it earlier. Once the file is
// sent, netguard's limit on the time to the header applies as always, so
// the outcome is unknown if Misskey takes longer to process the file.
var uploadLimits = netguard.Limits{Total: 30 * time.Minute, Body: 1 << 20}

// retryPause is the shortest time before a read is repeated.
const retryPause = 200 * time.Millisecond

// A read that comes too early for a limit of the server is repeated as
// often as limitWaits, if the server asks to wait no longer than
// maxLimitWait. limitSpread is the most that is added, so that not all who
// wait ask at the same moment.
const (
	limitWaits   = 2
	maxLimitWait = 2 * time.Second
	limitSpread  = 250 * time.Millisecond
)

// Client calls one server, for one account or anonymously. It may be
// used concurrently.
type Client struct {
	origin netguard.Origin
	key    Key
	api    *http.Client
	list   *http.Client
	upload *http.Client
	stream *http.Client
	turn   func(context.Context) (leave func(), err error)
	wait   func() (leave func())
}

// New returns a Client. With the zero Key it makes anonymous calls.
func New(g *netguard.Guard, origin netguard.Origin, key Key) *Client {
	return &Client{
		origin: origin,
		key:    key,
		api:    g.Client(netguard.API),
		list:   g.Client(netguard.List),
		upload: g.Client(uploadLimits),
		stream: g.Client(netguard.Streaming),
	}
}

// InTurn returns a Client that calls wait before each call, and leave when
// the answer has been read and decoded. This limits how many answers are in
// memory. Two calls do without: uploads, which can take long and have short
// answers, and RevokeKey, which must not fail because of others.
func (c *Client) InTurn(wait func(context.Context) (leave func(), err error)) *Client {
	limited := *c
	limited.turn = wait
	return &limited
}

// WaitingOut returns a Client whose reads wait if the server allows them
// again within a moment, instead of failing at once. Before they wait they
// call wait, and leave afterwards. If wait returns nil, too many wait
// already, and the read fails. Nothing that changes something ever waits:
// whoever wants it done should know when it is.
func (c *Client) WaitingOut(wait func() (leave func())) *Client {
	patient := *c
	patient.wait = wait
	return &patient
}

// Quotes reports whether a text of the server contains the client's key,
// which the server knows. Such a text must not be stored or shown.
func (c *Client) Quotes(text string) bool {
	return !c.key.IsZero() && strings.Contains(text, c.key.Reveal())
}

type request struct {
	endpoint string
	path     string // under /api/, if it is not the endpoint
	params   any    // sent as JSON
	file     *formfile.Body
	list     bool // allows a longer answer
	urgent   bool // does not wait for its turn
	// write marks calls that change something. They are not repeated.
	write bool
	// impatient reads do not wait for a limit of the server.
	impatient bool
	anonymous bool // leaves out the key
	// decode reads the answer. It is nil if there is nothing to read.
	decode func([]byte) error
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
// if err is another one, or if waiting is of no use or not wanted.
func (c *Client) waitForLimit(ctx context.Context, r request, err error) bool {
	var e *Error
	if r.write || r.impatient || c.wait == nil || !errors.As(err, &e) || !errors.Is(e.Kind, ErrRateLimited) ||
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
	if r.write || !errors.As(err, &e) || !e.transient {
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
	if !r.anonymous && !c.key.usable() {
		return &Error{Endpoint: r.endpoint, Kind: ErrKeyRefused, Detail: "the key has characters no key has; nothing was sent"}
	}
	if err := ctx.Err(); err != nil {
		return &Error{Endpoint: r.endpoint, Kind: err}
	}
	if c.turn != nil && r.file == nil && !r.urgent {
		leave, err := c.turn(ctx)
		if err != nil {
			kind := ErrBusy
			if errors.Is(err, context.Canceled) {
				kind = context.Canceled
			}
			return &Error{Endpoint: r.endpoint, Kind: kind, Detail: "nothing was sent"}
		}
		defer leave()
	}

	// Nothing is sent before there is a connection, which includes the
	// TLS handshake.
	var connected atomic.Bool
	req, err := c.newRequest(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { connected.Store(true) },
	}), r)
	if err != nil {
		return err
	}
	// mayHaveActed reports whether Misskey can have received enough to
	// change something. It ignores a file that is cut short.
	mayHaveActed := func() bool {
		return r.write && connected.Load() && (r.file == nil || r.file.Complete())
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
			return c.refusal(r, resp, data, mayHaveActed())
		}
	}
	if err != nil {
		if r.file != nil && !r.file.Complete() {
			if cause := r.file.Err(); cause != nil {
				return fmt.Errorf("%s: %w", r.endpoint, cause)
			}
		}
		return c.transportError(ctx, r, err, connected.Load(), mayHaveActed())
	}

	if err := decodeAnswer(resp.StatusCode, data, r.decode); err != nil {
		e := &Error{Endpoint: r.endpoint, Kind: ErrNotMisskey, Status: resp.StatusCode, Detail: clean(err.Error(), c.key)}
		if mayHaveActed() {
			e.Kind = ErrOutcomeUnknown
		}
		return e
	}
	return nil
}

func (c *Client) newRequest(ctx context.Context, r request) (*http.Request, error) {
	path := r.path
	if path == "" {
		path = r.endpoint
	}
	var body io.Reader
	contentType := "application/json"
	if r.file != nil {
		body, contentType = r.file, r.file.ContentType()
	} else {
		params := r.params
		if params == nil {
			params = struct{}{}
		}
		data, err := json.Marshal(params)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	// net/http repeats a POST by itself only if it wrote none of it.
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin.String()+"/api/"+path, body)
	if err != nil {
		return nil, err
	}
	if r.file != nil {
		req.ContentLength = r.file.Length()
	}
	req.Header.Set("Content-Type", contentType)
	req.Header.Set("User-Agent", "mikao")
	if !r.anonymous && !c.key.IsZero() {
		req.Header.Set("Authorization", "Bearer "+c.key.Reveal())
	}
	return req, nil
}

// refusal makes the error for an answer with status 400 or higher.
func (c *Client) refusal(r request, resp *http.Response, data []byte, mayHaveActed bool) error {
	status := resp.StatusCode
	e := &Error{Endpoint: r.endpoint, Status: status}
	e.Code, e.Message = explanation(data, c.key)
	e.Kind = kindOf(status, e.Code, r.file != nil)
	switch {
	case mayHaveActed && (status >= 500 || status == http.StatusRequestTimeout || e.Code == internalError):
		// Misskey's own errors count as well: notes/create can fail
		// after it has made the note. An internal error says that something
		// went wrong, not when, whatever the status.
		e.Kind = ErrOutcomeUnknown
	case errors.Is(e.Kind, ErrRateLimited):
		e.RetryAfter = retryAfter(resp.Header.Get("Retry-After"))
	case status == http.StatusBadGateway, status == http.StatusServiceUnavailable, status == http.StatusGatewayTimeout:
		e.transient = true
	}
	return e
}

// transportError makes the error for a call without a complete answer.
func (c *Client) transportError(ctx context.Context, r request, err error, connected, mayHaveActed bool) error {
	// The text of url.Error has the URL, which for MiAuth holds a secret.
	var inURL *url.Error
	if errors.As(err, &inURL) {
		err = inURL.Err
	}
	e := &Error{Endpoint: r.endpoint, Kind: ErrUnavailable, Detail: clean(err.Error(), c.key)}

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
		e.Kind = ErrNotMisskey
	case timedOut:
	case isDial:
		e.transient = errors.Is(dial, netguard.ErrUnreachable)
	default:
		e.transient = connected && e.cause == nil
	}
	return e
}

func decodeAnswer(status int, data []byte, decode func([]byte) error) error {
	switch {
	case status < 200 || status > 299:
		return errors.New("unexpected status")
	case decode != nil:
		return decode(data)
	case len(data) > 0 && !json.Valid(data):
		// Something else answered, such as the login page of a proxy.
		return errors.New("the answer is not JSON")
	}
	return nil
}
