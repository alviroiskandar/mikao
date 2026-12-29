package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"slices"
	"sync"
	"time"
	"uuid"

	"mikao/internal/db"
	"mikao/internal/mastodon"
	"mikao/internal/misskey"
)

// A Stream tells one reader, such as a browser tab, what happens in one
// account. All streams of a connection share one WebSocket to its server,
// which a hub holds; see hub.go. A hub belongs to one connection, one of
// its keys and one actor, and never serves another.

var (
	// ErrStreamBehind means that the reader of a stream was too slow. They
	// may open another one, and must ask for what they missed.
	ErrStreamBehind = errors.New("the reader of the stream is too slow")
	// ErrTooManyStreams means that the user, or all together, have as many
	// streams open as are allowed.
	ErrTooManyStreams = errors.New("too many open streams")
	// ErrStreamsClosed means that this process is about to end.
	ErrStreamsClosed = errors.New("streams are closed")
	// ErrKeyReplaced means that the connection has another key than when
	// the stream was opened. Another one can be opened.
	ErrKeyReplaced = errors.New("the connection has got another access token")
)

const (
	// streamsPerUser and maxStreams limit the open streams of a process,
	// and thereby the WebSockets to servers.
	streamsPerUser = 20
	maxStreams     = 2000
	// watchedPerStream is how many notes a stream can watch for changes.
	// watchedPerHub is a little less than what Misskey allows for each
	// WebSocket. Of further notes, changes are not told.
	watchedPerStream = 700
	watchedPerHub    = 1500
	// What a slow reader has not taken yet, in events and in bytes as the
	// server sent them.
	readerEvents = 256
	readerBytes  = 2 << 20
	// The same for what a server sends faster than it can be processed.
	serverMessages = 256
	serverBytes    = 4 << 20
	// How much a server without Abilities.TellsAll is asked for a connection in
	// the time of StreamTimes.Look: notesAtOnce notes in each of looksAtOnce
	// calls, and up to newAtOnce calls for new notes that lack something.
	notesAtOnce = mastodon.MaxStatuses
	looksAtOnce = 5
	newAtOnce   = 20
)

// StreamTimes says how patient streams are. Tests make them shorter.
type StreamTimes struct {
	// Check is how often it is checked whether a stream may go on, besides
	// whenever something says that it may not.
	Check time.Duration
	// Linger is how long the WebSocket to a server stays after its last
	// reader, who may only be going to the next page.
	Linger time.Duration
	// Retry is the time before a WebSocket that broke off is opened again.
	// It doubles up to RetryMax, until one has lasted for Stable. The
	// actual time is random, between half of it and all.
	Retry, RetryMax, Stable time.Duration
	// Ping is how often a server is asked whether it is there, and Answer
	// how long it may take to say so.
	Ping, Answer time.Duration
	// Settle is how long to wait before a changed note is read. Misskey
	// does not tell the account's own reaction to a note in the first two
	// seconds, and what else changes meanwhile needs no other call.
	Settle time.Duration
	// Pace is the time between such calls, and Again that between two for
	// the same note.
	Pace, Again time.Duration
	// Recount is how often the number of unread notifications is asked for,
	// in case that the server has not told of a change.
	Recount time.Duration
	// Look is how often a server is asked for what its stream does not tell,
	// unless it has Abilities.TellsAll, and how often a list that is followed
	// is asked for while there is no stream.
	Look time.Duration
	// Confirm is how long to wait after asking a server that confirms nothing.
	Confirm time.Duration
}

// DefaultStreamTimes are for real servers.
var DefaultStreamTimes = StreamTimes{
	Check: 30 * time.Second, Linger: 15 * time.Second,
	Retry: 2 * time.Second, RetryMax: 5 * time.Minute, Stable: time.Minute,
	Ping: 30 * time.Second, Answer: 15 * time.Second,
	Settle: 2500 * time.Millisecond, Pace: time.Second, Again: 10 * time.Second,
	Recount: 5 * time.Minute, Look: time.Minute, Confirm: time.Second,
}

// WithStreams says how streams behave and where their problems are logged.
func WithStreams(log *slog.Logger, times StreamTimes) Option {
	return func(s *Service) { s.streams = newStreams(s, log, times) }
}

// StreamEventKind says what a StreamEvent is about.
type StreamEventKind int

// The kinds, with the fields that they have.
const (
	// StreamLive: from now on, the stream tells all that is new in Timeline,
	// or all notifications if that is empty. What came before has to be
	// asked for.
	StreamLive StreamEventKind = iota + 1
	// StreamDown: the server is not connected any more. Everything is live
	// again only after another StreamLive.
	StreamDown
	// StreamNote: Timeline has the new Note. Its id can be lower than those
	// of notes before, as Misskey derives the ids of notes from other
	// servers from when they were written.
	StreamNote
	// StreamNoteChanged: Note is how a watched note is now.
	StreamNoteChanged
	// StreamNoteDeleted: the watched note NoteID is gone.
	StreamNoteDeleted
	// StreamNotification: there is a new Notification.
	StreamNotification
	// StreamUnread: so many notifications are Unread, and FollowRequests
	// tells whether somebody asks to follow the account.
	StreamUnread
)

// StreamEvent is what a Stream tells. Several readers get the same one and
// must not change it.
type StreamEvent struct {
	Kind           StreamEventKind
	Timeline       TimelineName
	Note           *misskey.Note
	NoteID         string
	Notification   *NotificationGroup
	Unread         int
	FollowRequests bool
}

// Stream is what one reader watches. Next may be called by one at a time;
// the other methods may be called concurrently.
type Stream struct {
	hub    *hub
	names  []TimelineName // that the server has
	events *queue[StreamEvent]
	cancel context.CancelFunc
	closed sync.Once

	// Under the lock of the hub.
	timelines map[TimelineName]bool
	watched   map[string]bool
}

// streams has the hubs of a Service.
type streams struct {
	service *Service
	log     *slog.Logger
	times   StreamTimes

	ctx     context.Context // ends with closeAll
	cancel  context.CancelFunc
	running sync.WaitGroup

	mu     sync.Mutex
	hubs   map[hubKey]*hub
	byUser map[uuid.UUID]int // open streams, by the owner of the account
	open   int
}

func newStreams(s *Service, log *slog.Logger, times StreamTimes) *streams {
	ctx, cancel := context.WithCancel(context.Background())
	return &streams{
		service: s, log: log, times: times, ctx: ctx, cancel: cancel,
		hubs: map[hubKey]*hub{}, byUser: map[uuid.UUID]int{},
	}
}

// OpenStream begins to tell what happens in an account. The caller must
// close the stream. Its notifications are told from the beginning, a
// timeline after Follow, and changes of notes after Watch.
//
// check says whether the caller may still have it, for reasons of their
// own, such as a session. It is called at once and from time to time, and
// may be nil. When it returns an error, or when the actor may not use the
// connection any more, the stream ends with that error.
//
// action is what the command line's use is recorded as, once.
func (s *Service) OpenStream(ctx context.Context, actor Actor, id uuid.UUID, action Action, check func(context.Context) error) (*Stream, error) {
	c, err := s.beginUse(ctx, actor, id, action, func(c ownedConnection) error {
		if err := c.usable(); err != nil {
			return err
		}
		if !Software(c.Software).abilities().Live {
			return ErrNotSupported
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return s.streams.add(actor, c.Connection, check)
}

// CloseStreams ends all streams and waits until nothing uses the database
// any more. No other can be opened afterwards.
func (s *Service) CloseStreams() {
	s.streams.mu.Lock()
	s.streams.cancel()
	s.streams.mu.Unlock()
	s.streams.running.Wait()
}

func (all *streams) add(actor Actor, c db.Connection, check func(context.Context) error) (*Stream, error) {
	all.mu.Lock()
	defer all.mu.Unlock()
	if all.ctx.Err() != nil {
		return nil, ErrStreamsClosed
	}
	if all.open >= maxStreams || all.byUser[c.OwnerID] >= streamsPerUser {
		return nil, ErrTooManyStreams
	}
	key := hubKey{c.ID, c.KeyGeneration, actor}
	h := all.hubs[key]
	if h == nil {
		all.makeRoom(c.OwnerID)
		h = newHub(all, key, c.OwnerID)
		all.hubs[key] = h
		all.running.Go(h.run)
	}
	ctx, cancel := context.WithCancel(all.ctx)
	st := &Stream{hub: h, names: Software(c.Software).abilities().Timelines, events: newQueue[StreamEvent](readerEvents, readerBytes), cancel: cancel, watched: map[string]bool{}}
	h.join(st)
	all.open++
	all.byUser[c.OwnerID]++
	if check != nil {
		all.running.Go(func() {
			if err := all.guard(ctx, c.OwnerID, check); ctx.Err() == nil {
				st.events.end(err)
			}
		})
	}
	return st, nil
}

// makeRoom ends the hubs of a user that only wait for another reader, if
// there are many. So a user never has more hubs than streams are allowed.
func (all *streams) makeRoom(user uuid.UUID) {
	var own, idle []*hub
	for _, h := range all.hubs {
		if h.owner == user {
			own = append(own, h)
			if h.isIdle() {
				idle = append(idle, h)
			}
		}
	}
	if len(own) < streamsPerUser {
		return
	}
	for _, h := range idle {
		all.remove(h)
	}
}

// remove ends a hub that has no readers. The caller holds the lock.
func (all *streams) remove(h *hub) {
	if all.hubs[h.key] == h {
		delete(all.hubs, h.key)
	}
	h.cancel()
}

// removeIdle is remove unless the hub has readers again.
func (all *streams) removeIdle(h *hub) {
	all.mu.Lock()
	defer all.mu.Unlock()
	if h.isIdle() {
		all.remove(h)
	}
}

// recount has the streams of a connection ask again how much is unread, after
// something of which its server does not tell.
func (all *streams) recount(connection uuid.UUID) {
	all.mu.Lock()
	defer all.mu.Unlock()
	for key, h := range all.hubs {
		if key.connection == connection {
			h.recount()
		}
	}
}

// Next waits for the next event. Any error but that of ctx is why the
// stream has ended.
func (st *Stream) Next(ctx context.Context) (StreamEvent, error) { return st.events.pop(ctx) }

// Close ends the stream.
func (st *Stream) Close() {
	st.closed.Do(func() {
		st.cancel()
		st.events.end(ErrStreamsClosed)
		h := st.hub
		h.leave(st)
		all := h.streams
		all.mu.Lock()
		defer all.mu.Unlock()
		all.open--
		if all.byUser[h.owner]--; all.byUser[h.owner] == 0 {
			delete(all.byUser, h.owner)
		}
	})
}

// Follow has the stream tell of new notes in some timelines, in place of
// those before.
func (st *Stream) Follow(names ...TimelineName) error {
	wanted := map[TimelineName]bool{}
	for _, name := range names {
		if !slices.Contains(Timelines, name) {
			return errTimelineName
		}
		if !slices.Contains(st.names, name) {
			return ErrNoTimeline
		}
		wanted[name] = true
	}
	st.hub.follow(st, wanted)
	return nil
}

// Watch has the stream tell of changes of notes.
func (st *Stream) Watch(ids ...string) error {
	for _, id := range ids {
		if err := checkNoteID("notes", id); err != nil {
			return err
		}
	}
	st.hub.watch(st, ids)
	return nil
}

// Unwatch reverses Watch.
func (st *Stream) Unwatch(ids ...string) { st.hub.unwatch(st, ids) }

// endsAccessFor reports whether an error means that somebody may not go on,
// and not that this could not be found out.
func endsAccessFor(err error) bool {
	for _, reason := range []error{
		ErrNoSession, ErrNotAllowed, ErrNotFound, ErrDisabled, ErrDisabledByAdministrator, ErrKeyInvalid, ErrKeyReplaced,
	} {
		if errors.Is(err, reason) {
			return true
		}
	}
	return false
}

const (
	// checkTime limits one check of access, checkTries how many may fail in
	// a row, and checkPause is the time between those.
	checkTime  = 5 * time.Second
	checkTries = 3
	checkPause = 2 * time.Second
)

// guard returns an error once a user has lost access, which check tells. If
// the database cannot tell, access has ended too, after a few tries.
func (all *streams) guard(ctx context.Context, user uuid.UUID, check func(context.Context) error) error {
	// First this, so that no change between it and the first check is
	// missed.
	look, stop := all.service.access.watch(user)
	defer stop()
	for {
		if err := checkAccess(ctx, check); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-look:
		case <-time.After(all.times.Check):
		}
	}
}

func checkAccess(ctx context.Context, check func(context.Context) error) (err error) {
	for try := range checkTries {
		if try > 0 && sleep(ctx, checkPause) != nil {
			return ctx.Err()
		}
		limited, cancel := context.WithTimeout(ctx, checkTime)
		err = check(limited)
		cancel()
		if err == nil || endsAccessFor(err) {
			return err
		}
	}
	return fmt.Errorf("whether a stream may go on cannot be found out: %w", err)
}

func sleep(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

// retryDelay grows with each time that it is asked for.
type retryDelay struct{ next, max time.Duration }

func (r *retryDelay) take() time.Duration {
	d := r.next
	r.next = min(2*r.next, r.max)
	// Random, so that not all come back at the same moment.
	return d/2 + rand.N(d/2+1) //nolint:gosec // spreads load, not a secret
}
