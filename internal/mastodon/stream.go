package mastodon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/coder/websocket"

	"mikao/internal/limiter"
	"mikao/internal/netguard"
)

const (
	// streamHandshake limits the time until a stream is open.
	streamHandshake = 30 * time.Second
	// streamWrite limits the time to send a message.
	streamWrite = 10 * time.Second
	// maxStreamMessage is the size of a message, in bytes.
	maxStreamMessage = 1 << 20
)

// The names of what a stream can tell of.
const (
	// StreamUser has the home timeline and the notifications. Posts that the
	// account sees elsewhere are not in it.
	StreamUser        = "user"
	StreamPublic      = "public"
	StreamPublicLocal = "public:local"
)

// StreamKind says what a StreamMessage is about.
type StreamKind int

// The kinds, with the fields that they have.
const (
	// StreamPosted: there is a new Status.
	StreamPosted StreamKind = iota + 1
	// StreamEdited: the Status has changed.
	StreamEdited
	// StreamDeleted: the post StatusID is gone, or not in the timeline any
	// more.
	StreamDeleted
	// StreamNotified: there is a new Notification.
	StreamNotified
)

// StreamMessage is what a server tells through a Stream. It is rendered for
// the account in StreamUser. In the others it is for nobody: such a Status
// lacks what concerns the account, but for its filters, and its Quote was not
// checked for it.
type StreamMessage struct {
	Kind         StreamKind
	Stream       string
	Status       *Status
	StatusID     string
	Notification *Notification
	// Size is how many bytes the server has sent for it.
	Size int
}

// Stream is an open WebSocket to a server. Its methods may be called
// concurrently, but Read only by one.
type Stream struct {
	client *Client
	conn   *websocket.Conn
	pace   *limiter.Pace
}

// StreamCall is Error.Call for everything about streams.
const StreamCall = "streaming"

// OpenStream opens a WebSocket for the account. address is what the server
// itself names for it, Instance.Configuration.URLs.Streaming, which can be on
// another host; if it is empty, it is that of the server. ctx is only for
// opening it.
//
// It does not wait for its turn, as its messages are limited apart. The scopes
// read:statuses and read:notifications are enough.
func (c *Client) OpenStream(ctx context.Context, address string) (*Stream, error) {
	fail := func(kind error, detail string) (*Stream, error) {
		return nil, &Error{Call: StreamCall, Kind: kind, Detail: detail}
	}
	if c.token.IsZero() || !c.token.usable() {
		return fail(ErrTokenRefused, "there is no token, or one with characters no token has; nothing was sent")
	}
	at := c.origin
	if address != "" {
		// The guard knows WebSockets by the scheme that they begin with.
		if scheme, rest, ok := strings.Cut(address, "://"); ok && strings.HasPrefix(scheme, "ws") {
			address = "http" + strings.TrimPrefix(scheme, "ws") + "://" + rest
		}
		named, err := c.guard.Parse(address)
		if err != nil {
			return fail(ErrUnavailable, clean("the server names an address for streams that cannot be used: "+err.Error(), []Secret{c.token}))
		}
		at = named
	}
	ctx, cancel := context.WithTimeout(netguard.For(ctx, c.origin), streamHandshake)
	defer cancel()
	// Mastodon accepts the token in the URL too, where proxies log it.
	conn, resp, err := websocket.Dial(ctx, at.String()+"/api/v1/streaming", &websocket.DialOptions{ //nolint:bodyclose // the package says that it need not be closed
		HTTPClient: c.stream,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.token.Reveal()}, "User-Agent": {"mikao"}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			// Not necessarily an answer of Mastodon itself.
			return nil, &Error{Call: StreamCall, Kind: ErrUnavailable, Status: resp.StatusCode, Detail: "the server does not open a stream"}
		}
		return nil, c.streamError(ctx, err)
	}
	conn.SetReadLimit(maxStreamMessage)
	return &Stream{client: c, conn: conn, pace: limiter.NewPace()}, nil
}

func (c *Client) streamError(ctx context.Context, err error) error {
	err = transportError(ctx, request{}, err, true, false, []Secret{c.token})
	var e *Error
	if errors.As(err, &e) {
		e.Call = StreamCall
	}
	return err
}

// Close ends the stream at once. Whoever waits for it gets an error.
func (s *Stream) Close() { _ = s.conn.CloseNow() }

func (s *Stream) failure(ctx context.Context, err error) error {
	s.Close()
	return s.client.streamError(ctx, err)
}

// Read waits for the next message that mikao understands. If ctx ends, so does
// the stream. After an error it cannot be used any more. That is so too if the
// server refuses what Subscribe asked for, as it does not say what that was.
func (s *Stream) Read(ctx context.Context) (StreamMessage, error) {
	for {
		kind, data, err := s.conn.Read(ctx)
		if err != nil {
			return StreamMessage{}, s.failure(ctx, err)
		}
		if err := s.pace.Wait(ctx, len(data)); err != nil {
			return StreamMessage{}, s.failure(ctx, err)
		}
		if kind != websocket.MessageText {
			continue
		}
		m, ok, err := decodeStreamMessage(data)
		if err != nil {
			s.Close()
			var refused *Error
			if errors.As(err, &refused) {
				refused.Message = clean(refused.Message, []Secret{s.client.token})
			}
			return StreamMessage{}, err
		}
		if ok {
			m.Size = len(data)
			return m, nil
		}
	}
}

// Ping asks whether the server is still there, and waits for the answer.
// Somebody must be reading meanwhile.
func (s *Stream) Ping(ctx context.Context) error {
	if err := s.conn.Ping(ctx); err != nil {
		return s.failure(ctx, err)
	}
	return nil
}

// Subscribe asks for what happens from now on in one of the streams above. The
// server confirms nothing. It ignores this if it has not done yet what
// Unsubscribe asked for, so there must be some time between the two.
func (s *Stream) Subscribe(ctx context.Context, name string) error {
	return s.send(ctx, "subscribe", name)
}

// Unsubscribe reverses Subscribe.
func (s *Stream) Unsubscribe(ctx context.Context, name string) error {
	return s.send(ctx, "unsubscribe", name)
}

func (s *Stream) send(ctx context.Context, kind, name string) error {
	data, err := json.Marshal(map[string]string{"type": kind, "stream": name})
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, streamWrite)
	defer cancel()
	if err := s.conn.Write(ctx, websocket.MessageText, data); err != nil {
		return s.failure(ctx, err)
	}
	return nil
}

// decodeStreamMessage returns false for what mikao does not use, such as
// announcements and conversations.
func decodeStreamMessage(data []byte) (m StreamMessage, ok bool, err error) {
	var outer struct {
		Stream []string `json:"stream"`
		Event  string   `json:"event"`
		// Payload has JSON as a text, or is an id.
		Payload string `json:"payload"`
		Error   string `json:"error"`
		Status  int    `json:"status"`
	}
	if json.Unmarshal(data, &outer) != nil {
		return m, false, nil
	}
	if outer.Status != 0 {
		return m, false, &Error{Call: StreamCall, Kind: ErrUnavailable, Status: outer.Status, Message: outer.Error}
	}
	if len(outer.Stream) != 1 || !slices.Contains([]string{StreamUser, StreamPublic, StreamPublicLocal}, outer.Stream[0]) {
		return m, false, nil
	}
	m.Stream = outer.Stream[0]
	switch outer.Event {
	case "update", "status.update":
		m.Kind = StreamPosted
		if outer.Event != "update" {
			m.Kind = StreamEdited
		}
		s, err := decodeOne[Status]([]byte(outer.Payload))
		m.Status = &s
		return m, err == nil, nil
	case "delete":
		m.Kind, m.StatusID = StreamDeleted, outer.Payload
		return m, isID(outer.Payload), nil
	case "notification":
		n, err := decodeOne[Notification]([]byte(outer.Payload))
		m.Kind, m.Notification = StreamNotified, &n
		return m, err == nil, nil
	}
	return m, false, nil
}
