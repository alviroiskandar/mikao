package web

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/go-chi/chi/v5"

	apitypes "mikao/internal/api"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// The codes with which a stream is closed. A browser does not learn why a
// WebSocket was refused, so mikao accepts it first and then says so.
// web/src/live/stream.ts and docs/api/stream.md have the same.
const (
	// closeLoggedOut: the session has ended.
	closeLoggedOut websocket.StatusCode = 4401
	// closeUnusable: the connection does not exist, cannot be used, or is
	// not the one that the page shows.
	closeUnusable websocket.StatusCode = 4403
	// closeTooMany: later there may be room again.
	closeTooMany websocket.StatusCode = 4429
	// closeAgain: another stream can be opened soon.
	closeAgain websocket.StatusCode = 4503
)

const (
	// streamPing is how often a browser is asked whether it is there. It
	// also keeps proxies from closing a quiet connection.
	streamPing = 25 * time.Second
	// streamWrite limits how long a browser may take for a message, or to
	// answer a ping.
	streamWrite = 10 * time.Second
	// streamRequestPause is the shortest time between two requests of a
	// browser. It asks once for each change of what it shows.
	streamRequestPause = 20 * time.Millisecond
)

// streams has the WebSocket through which an open page of an account is
// told what happens there; docs/design/05-misskey-access.md.
type streams struct {
	auth     *auth
	accounts *accounts
	log      *slog.Logger
	ping     time.Duration
}

func (s *streams) register(r chi.Router) {
	r.Get(accountsAPI+"{account}/stream", s.serve)
}

func (s *streams) serve(w http.ResponseWriter, r *http.Request) {
	private(w)
	if !strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		_, _, err := s.find(r)
		if err == nil {
			err = errNoUpgrade
		}
		writeError(w, r, s.log, err)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// sameOrigin has checked it for all routes, and knows MIKAO_ORIGIN.
		InsecureSkipVerify: true,
	})
	if err != nil {
		return // It has answered.
	}
	conn.SetReadLimit(maxBody)
	s.stream(r, conn)
}

// find returns who asks and for which connection.
func (s *streams) find(r *http.Request) (service.Login, service.Connection, error) {
	ctx, cancel := context.WithTimeout(r.Context(), apiTimeout)
	defer cancel()
	r = r.WithContext(ctx)
	login, err := s.auth.login(r)
	if err != nil {
		return service.Login{}, service.Connection{}, err
	}
	if login == nil {
		return service.Login{}, service.Connection{}, errNotLoggedIn
	}
	written, _ := accountIn(r.URL.EscapedPath(), accountsAPI)
	c, err := s.accounts.find(r, *login, written)
	return *login, c, err
}

// stream sends what happens until the browser or something else ends that,
// and closes the WebSocket.
func (s *streams) stream(r *http.Request, conn *websocket.Conn) {
	end := func(code websocket.StatusCode) { _ = conn.Close(code, "") }
	login, c, err := s.find(r)
	// Somebody else may have logged in since the page was loaded, with an
	// account of the same name.
	if err == nil && r.URL.Query().Get("connection") != c.ID.String() {
		err = errOtherConnection
	}
	if err != nil {
		end(s.closeCode(r, err))
		return
	}

	// That of the request means nothing after the upgrade.
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	token, client := cookie(r, sessionCookie), s.auth.client(r)
	stream, err := s.accounts.service.OpenStream(ctx, login.Actor(), c.ID, service.ActionConnectionReadTimeline, func(ctx context.Context) error {
		// It counts as use of the session: the page shows, or the browser
		// would close the stream.
		now, err := s.accounts.service.Authenticate(ctx, token, client)
		if err == nil && now.User.ID != login.User.ID {
			err = service.ErrNoSession
		}
		return err
	})
	if err != nil {
		end(s.closeCode(r, err))
		return
	}
	defer stream.Close()

	go func() {
		defer cancel()
		s.listen(ctx, conn, stream)
	}()
	go func() {
		defer cancel()
		s.keepAlive(ctx, conn)
	}()
	for {
		e, err := stream.Next(ctx)
		if ctx.Err() != nil {
			end(websocket.StatusNormalClosure) // The browser has gone.
			return
		}
		if err != nil {
			// The others go on: once ctx ends, so does the WebSocket, before
			// it could say why. But nothing of the account may use it.
			stream.Close()
			end(s.closeCode(r, err))
			return
		}
		if send(ctx, conn, apitypes.NewStreamMessage(e)) != nil {
			_ = conn.CloseNow()
			return
		}
	}
}

func send(ctx context.Context, conn *websocket.Conn, m apitypes.StreamMessage) error {
	data, err := json.Marshal(m)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, streamWrite)
	defer cancel()
	return conn.Write(ctx, websocket.MessageText, data)
}

// listen does what the page asks for, until it is gone or asks for
// something wrong.
func (s *streams) listen(ctx context.Context, conn *websocket.Conn, stream *service.Stream) {
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var request apitypes.StreamRequest
		if json.Unmarshal(data, &request) != nil {
			return
		}
		timelines := request.Timelines
		if request.Timeline != nil {
			timelines = append(timelines, *request.Timeline)
		}
		stream.Unwatch(request.Unwatch...)
		if stream.Follow(timelines...) != nil || stream.Watch(request.Watch...) != nil {
			return
		}
		select {
		case <-time.After(streamRequestPause):
		case <-ctx.Done():
			return
		}
	}
}

// keepAlive returns when the browser does not answer any more.
func (s *streams) keepAlive(ctx context.Context, conn *websocket.Conn) {
	for {
		select {
		case <-time.After(s.ping):
		case <-ctx.Done():
			return
		}
		limited, cancel := context.WithTimeout(ctx, streamWrite)
		err := conn.Ping(limited)
		cancel()
		if err != nil || send(ctx, conn, apitypes.StreamMessage{Type: apitypes.StreamAlive}) != nil {
			return
		}
	}
}

// closeCode tells the browser what to do after an error.
func (s *streams) closeCode(r *http.Request, err error) websocket.StatusCode {
	switch {
	case errors.Is(err, errNotLoggedIn), errors.Is(err, service.ErrNoSession), errors.Is(err, service.ErrNotAllowed):
		return closeLoggedOut
	case errors.Is(err, errNotFound), errors.Is(err, service.ErrNotFound), errors.Is(err, errOtherConnection), saysUnusable(err), errors.Is(err, service.ErrNotSupported),
		errors.Is(err, misskey.ErrPermissionMissing), errors.Is(err, misskey.ErrAccountSuspended), errors.Is(err, misskey.ErrAccountDeleted):
		return closeUnusable
	case errors.Is(err, service.ErrTooManyStreams):
		return closeTooMany
	case errors.Is(err, service.ErrStreamBehind), errors.Is(err, service.ErrKeyReplaced), errors.Is(err, service.ErrStreamsClosed):
		return closeAgain
	}
	s.log.Error("a stream failed", "path", r.URL.Path, "error", err)
	return closeAgain
}
