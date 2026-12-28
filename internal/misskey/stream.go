package misskey

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/coder/websocket"
)

const (
	// streamHandshake limits the time until a stream is open.
	streamHandshake = 30 * time.Second
	// streamWrite limits the time to send a message.
	streamWrite = 10 * time.Second
	// maxStreamMessage is the size of a message, in bytes. A note takes a
	// few kilobytes, with those inside it.
	maxStreamMessage = 1 << 20
	// A server that sends more than streamRate units in a second is read
	// more slowly, after streamBurst. A message is a unit, or more if it is
	// long: one for each streamUnit bytes.
	streamRate  = 100
	streamBurst = 1000
	streamUnit  = 10 << 10
)

// The channels of a stream that mikao uses, by Misskey's names. All need
// the permission read:account.
const (
	ChannelMain           = "main" // what concerns the account itself
	ChannelHomeTimeline   = "homeTimeline"
	ChannelLocalTimeline  = "localTimeline"
	ChannelSocialTimeline = "hybridTimeline"
	ChannelGlobalTimeline = "globalTimeline"
)

// StreamKind says what a StreamMessage is about.
type StreamKind int

// The kinds, with the fields that they have. ID is the one that was given to
// Connect.
const (
	// StreamConnected: what happens from now on in the channel ID is sent.
	StreamConnected StreamKind = iota + 1
	// StreamNote: the timeline ID has the new Note. Whether the account may
	// read the notes inside it was not checked; see Note.IsUnchecked.
	StreamNote
	// StreamNotification: there is a new Notification.
	StreamNotification
	// StreamAllRead: all notifications are read.
	StreamAllRead
	// StreamAccount: the account has changed, and Unread and FollowRequests
	// are as here unless they are nil.
	StreamAccount
	// StreamNoteChanged: the note NoteID has other reactions or votes,
	// or another text on a server where notes can be edited.
	StreamNoteChanged
	// StreamNoteDeleted: the note NoteID was deleted.
	StreamNoteDeleted
)

// StreamMessage is what a server tells through a Stream.
type StreamMessage struct {
	Kind         StreamKind
	ID           string
	Note         *Note
	Notification *Notification
	NoteID       string
	// Unread is the number of unread notifications.
	Unread         *int
	FollowRequests *bool
	// Size is how many bytes the server has sent for it.
	Size int
}

// Stream is an open WebSocket to a server. Its methods may be called
// concurrently, but Read only by one.
type Stream struct {
	client *Client
	conn   *websocket.Conn

	// What the server may still send at once, and since when.
	units float64
	last  time.Time
}

const streamEndpoint = "streaming"

// OpenStream opens a WebSocket for the account. ctx is only for opening
// it. After an error, StreamRefused tells whether the key may be to blame.
//
// It does not wait for its turn, as its messages are limited apart.
func (c *Client) OpenStream(ctx context.Context) (*Stream, error) {
	r := request{endpoint: streamEndpoint}
	if c.key.IsZero() || !c.key.usable() {
		return nil, &Error{Endpoint: r.endpoint, Kind: ErrKeyRefused, Detail: "there is no key, or one with characters no key has; nothing was sent"}
	}
	ctx, cancel := context.WithTimeout(ctx, streamHandshake)
	defer cancel()
	// Misskey accepts the key in the URL too, where proxies log it.
	conn, resp, err := websocket.Dial(ctx, c.origin.String()+"/"+streamEndpoint, &websocket.DialOptions{ //nolint:bodyclose // the package says that it need not be closed
		HTTPClient: c.stream,
		HTTPHeader: http.Header{"Authorization": {"Bearer " + c.key.Reveal()}, "User-Agent": {"mikao"}},
	})
	if err != nil {
		if resp != nil && resp.StatusCode != http.StatusSwitchingProtocols {
			return nil, &Error{Endpoint: r.endpoint, Kind: ErrUnavailable, Status: resp.StatusCode, Detail: "the server does not open a stream"}
		}
		return nil, c.transportError(ctx, r, err, false, false)
	}
	conn.SetReadLimit(maxStreamMessage)
	return &Stream{client: c, conn: conn, units: streamBurst, last: time.Now()}, nil
}

// StreamRefused reports whether a stream did not open or has ended because
// the server refuses the account or its key. It does not say which, and a
// proxy may be to blame. A call of Me tells.
func StreamRefused(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Endpoint == streamEndpoint &&
		(e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden || e.refused)
}

// Close ends the stream at once. Whoever waits for it gets an error.
func (s *Stream) Close() { _ = s.conn.CloseNow() }

// Read waits for the next message that mikao understands. If ctx ends, so
// does the stream. After an error it cannot be used any more.
func (s *Stream) Read(ctx context.Context) (StreamMessage, error) {
	for {
		kind, data, err := s.conn.Read(ctx)
		if err != nil {
			return StreamMessage{}, s.failure(ctx, err)
		}
		if err := s.slowDown(ctx, len(data)); err != nil {
			return StreamMessage{}, s.failure(ctx, err)
		}
		if kind != websocket.MessageText {
			continue
		}
		if m, ok := decodeStreamMessage(data); ok {
			m.Size = len(data)
			return m, nil
		}
	}
}

// slowDown waits if the server sends too much.
func (s *Stream) slowDown(ctx context.Context, size int) error {
	now := time.Now()
	s.units = min(s.units+now.Sub(s.last).Seconds()*streamRate, streamBurst)
	s.last = now
	s.units -= 1 + float64(size)/streamUnit
	if s.units >= 0 {
		return nil
	}
	return sleep(ctx, time.Duration(-s.units/streamRate*float64(time.Second)))
}

// failure ends the stream and makes the error for that.
func (s *Stream) failure(ctx context.Context, err error) error {
	s.Close()
	result := s.client.transportError(ctx, request{endpoint: streamEndpoint}, err, true, false)
	var e *Error
	if errors.As(result, &e) {
		e.refused = websocket.CloseStatus(err) == websocket.StatusPolicyViolation
	}
	return result
}

func (s *Stream) send(ctx context.Context, kind string, body any) error {
	data, err := json.Marshal(map[string]any{"type": kind, "body": body})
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

// Ping asks whether the server is still there, and waits for the answer.
// Somebody must be reading meanwhile.
func (s *Stream) Ping(ctx context.Context) error {
	if err := s.conn.Ping(ctx); err != nil {
		return s.failure(ctx, err)
	}
	return nil
}

// Connect asks for what happens in a channel. The server confirms it with
// StreamConnected, also if the timeline is turned off and stays empty. The
// caller makes up the id, which must be new, so that what is still on its
// way after Disconnect can be told from what comes after another Connect.
// That of ChannelMain is always its name.
func (s *Stream) Connect(ctx context.Context, id, channel string) error {
	return s.send(ctx, "connect", map[string]any{"channel": channel, "id": id, "pong": true})
}

// Disconnect reverses Connect.
func (s *Stream) Disconnect(ctx context.Context, id string) error {
	return s.send(ctx, "disconnect", map[string]any{"id": id})
}

// WatchNote asks for changes of a note. 2026.12.1 allows 1536 of them, and
// forgets the first beyond that. It must be asked once for each.
func (s *Stream) WatchNote(ctx context.Context, id string) error {
	return s.send(ctx, "subNote", map[string]string{"id": id})
}

// UnwatchNote reverses WatchNote.
func (s *Stream) UnwatchNote(ctx context.Context, id string) error {
	return s.send(ctx, "unsubNote", map[string]string{"id": id})
}

// decodeStreamMessage returns false for what mikao does not use. That
// includes private things in the channel main, such as logins with their
// addresses.
func decodeStreamMessage(data []byte) (StreamMessage, bool) {
	var outer struct {
		Type string `json:"type"`
		Body struct {
			ID   string          `json:"id"`
			Type string          `json:"type"`
			Body json.RawMessage `json:"body"`
		} `json:"body"`
	}
	if json.Unmarshal(data, &outer) != nil || outer.Body.ID == "" {
		return StreamMessage{}, false
	}
	inner := outer.Body
	switch outer.Type {
	case "connected":
		return StreamMessage{Kind: StreamConnected, ID: inner.ID}, true
	case "noteUpdated":
		switch inner.Type {
		case "reacted", "unreacted", "pollVoted", "updated":
			return StreamMessage{Kind: StreamNoteChanged, NoteID: inner.ID}, true
		case "deleted":
			return StreamMessage{Kind: StreamNoteDeleted, NoteID: inner.ID}, true
		}
	case "channel":
		if inner.ID == ChannelMain {
			return decodeMain(inner.Type, inner.Body)
		}
		if inner.Type == "note" {
			n, err := decodeOne[Note](inner.Body)
			return StreamMessage{Kind: StreamNote, ID: inner.ID, Note: &n}, err == nil
		}
	}
	return StreamMessage{}, false
}

func decodeMain(kind string, body []byte) (StreamMessage, bool) {
	switch kind {
	case "notification":
		n, err := decodeOne[Notification](body)
		return StreamMessage{Kind: StreamNotification, ID: ChannelMain, Notification: &n}, err == nil
	case "readAllNotifications", "notificationFlushed":
		return StreamMessage{Kind: StreamAllRead, ID: ChannelMain}, true
	case "meUpdated":
		var me struct {
			Unread         *int  `json:"unreadNotificationsCount"`
			FollowRequests *bool `json:"hasPendingReceivedFollowRequest"`
		}
		err := json.Unmarshal(body, &me)
		return StreamMessage{Kind: StreamAccount, ID: ChannelMain, Unread: me.Unread, FollowRequests: me.FollowRequests},
			err == nil && (me.Unread != nil || me.FollowRequests != nil)
	}
	return StreamMessage{}, false
}

// IsUnchecked reports whether the note, as a stream sent it, may hold another
// one that the account may not read. What a stream sends was not checked for
// this reader. The answers of other calls were, so the note should be asked
// for again.
//
// That is so for any note it replies to, and for a note that it passes on or
// quotes if that is not for everybody, or if its author does not show all
// notes to everybody.
func (n Note) IsUnchecked() bool {
	return n.Reply != nil || n.Renote != nil && (n.Renote.mayBeHidden() || n.Renote.IsUnchecked())
}

func (n Note) mayBeHidden() bool {
	return !n.IsHidden && (n.Visibility != VisibilityPublic && n.Visibility != VisibilityHome || n.User.HidesNotes != nil)
}

// WithoutUnchecked returns the note with nothing of what makes it unchecked,
// but for who wrote that.
func (n Note) WithoutUnchecked() Note {
	if n.Reply != nil {
		n.Reply = n.Reply.hidden()
	}
	if n.Renote != nil {
		renote := n.Renote.WithoutUnchecked()
		if renote.mayBeHidden() {
			renote = *renote.hidden()
		}
		n.Renote = &renote
	}
	return n
}

func (n Note) hidden() *Note {
	return &Note{ID: n.ID, CreatedAt: n.CreatedAt, User: n.User, Visibility: n.Visibility, IsHidden: true}
}
