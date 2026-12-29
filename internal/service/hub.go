package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	"golang.org/x/sync/errgroup"

	"mikao/internal/misskey"
)

// hubKey says for whom a hub is: one actor, one connection and one of its
// keys. Two connections never share a hub, not even if they are for the
// same account.
type hubKey struct {
	connection uuid.UUID
	generation int64
	actor      Actor
}

// hub holds the WebSocket of a connection and passes on what comes through
// it to all streams of the connection. It opens another one when that ends,
// and checks from time to time whether the connection may still be used.
type hub struct {
	streams *streams
	key     hubKey
	owner   uuid.UUID
	ctx     context.Context
	cancel  context.CancelFunc

	mu      sync.Mutex
	readers map[*Stream]bool
	idle    *time.Timer    // since the last reader has left
	notes   map[string]int // how many streams watch each
	up      *upstream      // nil while there is no WebSocket
}

func newHub(all *streams, key hubKey, owner uuid.UUID) *hub {
	h := &hub{streams: all, key: key, owner: owner, readers: map[*Stream]bool{}, notes: map[string]int{}}
	h.ctx, h.cancel = context.WithCancel(all.ctx)
	return h
}

// run works until the hub is not needed or not allowed any more.
func (h *hub) run() {
	defer h.cancel()
	group, ctx := errgroup.WithContext(h.ctx)
	group.Go(func() error {
		return h.streams.guard(ctx, h.owner, func(ctx context.Context) error {
			_, err := h.account(ctx)
			return err
		})
	})
	group.Go(func() error { return h.stayConnected(ctx) })
	err := group.Wait()
	if h.ctx.Err() != nil {
		err = ErrStreamsClosed
	}
	h.streams.mu.Lock()
	h.streams.remove(h) // Whoever comes now gets a new one.
	h.streams.mu.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.readers {
		st.events.end(err)
	}
}

// account returns the account if the actor may still use it with the key
// that the hub is for. Unlike useConnection it records nothing.
func (h *hub) account(ctx context.Context) (*activeAccount, error) {
	var c ownedConnection
	err := h.streams.service.read(ctx, h.key.actor, func(op *operation) (err error) {
		c, err = op.connection(ctx, h.key.connection)
		if err != nil {
			return err
		}
		if !op.mayUse(c.OwnerID) {
			return ErrNotFound
		}
		if c.KeyGeneration != h.key.generation {
			return ErrKeyReplaced
		}
		return c.usable()
	})
	if err != nil {
		return nil, err
	}
	return h.streams.service.activeAccount(c.Connection)
}

// use is useConnection for something that belongs to an open stream and is
// recorded with it.
func (h *hub) use(ctx context.Context, use func(context.Context, *activeAccount) error) error {
	account, err := h.account(ctx)
	if err != nil {
		return err
	}
	err = use(ctx, account)
	if errors.Is(err, misskey.ErrKeyRefused) {
		return errors.Join(ErrKeyInvalid, h.streams.service.markRefused(ctx, account.connection))
	}
	return err
}

// stayConnected holds a WebSocket open. It returns an error if there is no
// use in trying again.
func (h *hub) stayConnected(ctx context.Context) error {
	times := h.streams.times
	log := h.streams.log.With("connection", h.key.connection)
	delay, failing := retryDelay{times.Retry, times.RetryMax}, false
	for {
		var opened time.Time
		err := h.use(ctx, func(ctx context.Context, a *activeAccount) error {
			ws, err := a.OpenStream(ctx)
			if err == nil {
				opened = time.Now()
				if failing {
					log.Info("the stream of a server is back")
				}
				failing = false
				err = h.serve(ctx, a, ws)
			}
			if misskey.StreamRefused(err) {
				// Only an answer of Misskey itself tells why.
				_, reason := a.Me(ctx)
				err = errors.Join(reason, err)
			}
			return err
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		for _, final := range []error{
			misskey.ErrPermissionMissing, misskey.ErrAccountSuspended, misskey.ErrAccountDeleted,
		} {
			if errors.Is(err, final) {
				return err
			}
		}
		if endsAccessFor(err) {
			return err
		}
		if !opened.IsZero() && time.Since(opened) >= times.Stable {
			delay.next = times.Retry
		}
		if !failing {
			log.Warn("the stream of a server has ended, it will be tried again", "error", err)
		}
		failing = true
		if err := sleep(ctx, delay.take()); err != nil {
			return err
		}
	}
}

func (h *hub) recount() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.up == nil {
		return
	}
	select {
	case h.up.recount <- struct{}{}:
	default:
	}
}

func (h *hub) isIdle() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.readers) == 0
}

func (h *hub) join(st *Stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.idle != nil {
		h.idle.Stop()
	}
	h.readers[st] = true
	if h.up != nil {
		h.up.greet(st)
	}
}

func (h *hub) leave(st *Stream) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.drop(st)
	st.timelines = nil
	for id := range st.watched {
		h.forget(st, id)
	}
	h.wake()
	if len(h.readers) == 0 {
		h.idle = time.AfterFunc(h.streams.times.Linger, func() { h.streams.removeIdle(h) })
	}
}

// drop stops telling a stream anything.
func (h *hub) drop(st *Stream) { delete(h.readers, st) }

func (h *hub) follow(st *Stream, names map[TimelineName]bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.readers[st] {
		return
	}
	before := st.timelines
	st.timelines = names
	for name := range names {
		if !before[name] && h.up != nil && h.up.isLive(channels[name]) {
			h.tell(st, StreamEvent{Kind: StreamLive, Timeline: name}, 0)
		}
	}
	h.wake()
}

func (h *hub) watch(st *Stream, ids []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.readers[st] {
		return
	}
	for _, id := range ids {
		if st.watched[id] || len(st.watched) >= watchedPerStream || h.notes[id] == 0 && len(h.notes) >= watchedPerHub {
			continue
		}
		st.watched[id] = true
		h.notes[id]++
		if h.up != nil {
			delete(h.up.told, id) // They may have an older one than the others.
		}
		if h.up != nil {
			delete(h.up.told, id) // They may have an older one than the others.
		}
	}
	h.wake()
}

func (h *hub) unwatch(st *Stream, ids []string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range ids {
		h.forget(st, id)
	}
	h.wake()
}

func (h *hub) forget(st *Stream, id string) {
	if !st.watched[id] {
		return
	}
	delete(st.watched, id)
	if h.notes[id]--; h.notes[id] == 0 {
		delete(h.notes, id)
	}
}

// wake has the WebSocket ask for what the streams want now.
func (h *hub) wake() {
	if h.up == nil {
		return
	}
	select {
	case h.up.wanted <- struct{}{}:
	default:
	}
}

// tell gives a stream an event. If the stream has no room for it, its
// reader is too slow, and it ends. Nobody waits for them.
func (h *hub) tell(st *Stream, e StreamEvent, size int) {
	if !st.events.push(e, size) {
		h.drop(st)
		st.events.end(ErrStreamBehind)
	}
}

// tellAll tells an event to the streams that it concerns.
func (h *hub) tellAll(e StreamEvent, size int, concerns func(*Stream) bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for st := range h.readers {
		if concerns(st) {
			h.tell(st, e, size)
		}
	}
}

func all(*Stream) bool { return true }

func watches(id string) func(*Stream) bool {
	return func(st *Stream) bool { return st.watched[id] }
}

// channels has Misskey's names of the timelines.
var channels = map[TimelineName]string{
	TimelineHome:   misskey.ChannelHomeTimeline,
	TimelineLocal:  misskey.ChannelLocalTimeline,
	TimelineSocial: misskey.ChannelSocialTimeline,
	TimelineGlobal: misskey.ChannelGlobalTimeline,
}

// upstream is one WebSocket of a hub.
type upstream struct {
	hub     *hub
	account *activeAccount
	ws      serverStream
	wanted  chan struct{} // has an element if a stream wants something else
	mainUp  chan struct{} // is closed when the channel main is live
	recount chan struct{} // has an element if the numbers must be asked for
	// received has what the server has sent and nobody has read yet.
	received *queue[misskey.StreamMessage]

	// Under the lock of the hub.
	connected map[string]*channel // by Misskey's names
	made      int                 // counts the ids of channels
	waiting   waiting
	changes   int // counts those of waiting
	looks

	// changed has the notes to read again, and when.
	changedMu sync.Mutex
	changed   map[string]time.Time
	readAt    map[string]time.Time
	news      chan struct{}
}

type channel struct {
	id    string
	asked time.Time
	live  bool // the server has confirmed it
}

var (
	errFlood        = errors.New("the server sends more than can be processed")
	errNotConfirmed = errors.New("the server does not confirm a channel")
)

// serve passes on what comes through a WebSocket, until that ends, and
// returns why.
func (h *hub) serve(ctx context.Context, a *activeAccount, ws serverStream) error {
	defer ws.Close()
	up := &upstream{
		hub: h, account: a, ws: ws,
		wanted: make(chan struct{}, 1), mainUp: make(chan struct{}), recount: make(chan struct{}, 1),
		received:  newQueue[misskey.StreamMessage](serverMessages, serverBytes),
		connected: map[string]*channel{},
		changed:   map[string]time.Time{}, readAt: map[string]time.Time{}, news: make(chan struct{}, 1),
		looks: newLooks(),
	}
	h.mu.Lock()
	h.up = up
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.up = nil
		for st := range h.readers {
			h.tell(st, StreamEvent{Kind: StreamDown}, 0)
		}
	}()

	group, ctx := errgroup.WithContext(ctx)
	group.Go(func() error {
		// Reading also answers pings, so it must not wait for anything.
		for {
			m, err := ws.Read(ctx)
			if err != nil {
				return err
			}
			if !up.received.push(m, m.Size) {
				return errFlood
			}
		}
	})
	group.Go(func() error {
		for {
			m, err := up.received.pop(ctx)
			if err != nil {
				return err
			}
			if err := up.pass(ctx, m); err != nil {
				return err
			}
		}
	})
	group.Go(func() error { return up.ask(ctx) })
	group.Go(func() error { return up.stayAlive(ctx) })
	group.Go(func() error { return up.readChanged(ctx) })
	group.Go(func() error { return up.countUnread(ctx) })
	group.Go(func() error { return up.lookAgain(ctx) })
	return group.Wait()
}

// ask tells the server what the streams want, whenever that changes.
func (up *upstream) ask(ctx context.Context) error {
	watched := map[string]bool{}
	for {
		var send []func() error
		h := up.hub
		h.mu.Lock()
		names := map[string]bool{misskey.ChannelMain: true}
		for st := range h.readers {
			for timeline := range st.timelines {
				names[channels[timeline]] = true
			}
		}
		for name := range names {
			if up.connected[name] != nil {
				continue
			}
			c := &channel{id: name, asked: time.Now()}
			if name != misskey.ChannelMain {
				up.made++
				c.id = fmt.Sprintf("%s%d", name, up.made)
			}
			up.connected[name] = c
			send = append(send, func() error { return up.ws.Connect(ctx, c.id, name) })
		}
		for name, c := range up.connected {
			if !names[name] {
				delete(up.connected, name)
				send = append(send, func() error { return up.ws.Disconnect(ctx, c.id) })
			}
		}
		for id := range watched {
			if h.notes[id] == 0 {
				delete(watched, id)
				send = append(send, func() error { return up.ws.UnwatchNote(ctx, id) })
			}
		}
		for id := range h.notes {
			if !watched[id] {
				watched[id] = true
				send = append(send, func() error { return up.ws.WatchNote(ctx, id) })
			}
		}
		h.mu.Unlock()
		for _, one := range send {
			if err := one(); err != nil {
				return err
			}
		}
		select {
		case <-up.wanted:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// stayAlive notices when the server is gone without a word.
func (up *upstream) stayAlive(ctx context.Context) error {
	times := up.hub.streams.times
	for {
		if err := sleep(ctx, times.Ping); err != nil {
			return err
		}
		limited, cancel := context.WithTimeout(ctx, times.Answer)
		err := up.ws.Ping(limited)
		cancel()
		if err != nil {
			return err
		}
		if up.isUnconfirmed(times.Answer) {
			return errNotConfirmed
		}
	}
}

func (up *upstream) isUnconfirmed(after time.Duration) bool {
	up.hub.mu.Lock()
	defer up.hub.mu.Unlock()
	for _, c := range up.connected {
		if !c.live && time.Since(c.asked) > after {
			return true
		}
	}
	return false
}

func (up *upstream) isLive(name string) bool {
	c := up.connected[name]
	return c != nil && c.live
}

// greet tells a new stream how things are.
func (up *upstream) greet(st *Stream) {
	if up.isLive(misskey.ChannelMain) {
		up.hub.tell(st, StreamEvent{Kind: StreamLive}, 0)
	}
	if up.waiting.Known {
		up.hub.tell(st, up.unread(), 0)
	}
}

func (up *upstream) unread() StreamEvent {
	return StreamEvent{Kind: StreamUnread, Unread: up.waiting.Unread, FollowRequests: up.waiting.FollowRequests}
}

// pass tells the streams what the server has told.
func (up *upstream) pass(ctx context.Context, m misskey.StreamMessage) error {
	h := up.hub
	switch m.Kind {
	case misskey.StreamConnected:
		up.confirm(m.ID)
	case misskey.StreamNote:
		return up.passNote(ctx, m)
	case misskey.StreamNotification:
		if note := m.Notification.Note; note != nil {
			// It is told in any case, as it counts as unread.
			if _, err := up.account.FinishStreamed(ctx, "", note, up.mayAsk); err != nil {
				return err
			}
		}
		page, err := up.account.notificationPage(ctx, []misskey.Notification{*m.Notification})
		if err != nil {
			return err
		}
		h.tellAll(StreamEvent{Kind: StreamNotification, Notification: &page.Groups[0]}, m.Size, all)
		up.setWaiting(func(w *waiting) {
			w.Unread++
			if m.Notification.Type == misskey.NotificationReceiveFollowRequest {
				w.FollowRequests = true
			}
		})
	case misskey.StreamAllRead:
		up.setWaiting(func(w *waiting) { w.Unread = 0 })
	case misskey.StreamAccount:
		up.setWaiting(func(w *waiting) {
			if m.Unread != nil {
				w.Unread = max(*m.Unread, 0)
			}
			if m.FollowRequests != nil {
				w.FollowRequests = *m.FollowRequests
			}
		})
	case misskey.StreamNoteChanged:
		up.noteChanged(m.NoteID)
	case misskey.StreamNoteDeleted:
		up.forgetChange(m.NoteID)
		h.tellAll(StreamEvent{Kind: StreamNoteDeleted, NoteID: m.NoteID}, m.Size, watches(m.NoteID))
	}
	return nil
}

// confirm notes that a channel is live.
func (up *upstream) confirm(id string) {
	h := up.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	for name, c := range up.connected {
		if c.id != id || c.live {
			continue
		}
		c.live = true
		if name == misskey.ChannelMain {
			close(up.mainUp)
		}
		for st := range h.readers {
			if name == misskey.ChannelMain {
				h.tell(st, StreamEvent{Kind: StreamLive}, 0)
			}
			for timeline := range st.timelines {
				if channels[timeline] == name {
					h.tell(st, StreamEvent{Kind: StreamLive, Timeline: timeline}, 0)
				}
			}
		}
	}
}

// timelineOf returns the timeline whose channel has the id, or nothing if
// it is not wanted any more.
func (up *upstream) timelineOf(id string) TimelineName {
	up.hub.mu.Lock()
	defer up.hub.mu.Unlock()
	for timeline, name := range channels {
		if c := up.connected[name]; c != nil && c.id == id && c.live {
			return timeline
		}
	}
	return ""
}

// replyWait limits how long the notes after one wait for it to be read
// again.
const replyWait = 5 * time.Second

func (up *upstream) passNote(ctx context.Context, m misskey.StreamMessage) error {
	timeline := up.timelineOf(m.ID)
	if timeline == "" {
		return nil
	}
	note := *m.Note
	switch {
	case !note.IsUnchecked():
	case up.received.isHalfFull():
		// There is no time to ask. It would end with the WebSocket closed.
		note = note.WithoutUnchecked()
	default:
		// The server may not have looked whether the account may see that.
		limited, cancel := context.WithTimeout(ctx, replyWait)
		read, err := up.account.Note(limited, note.ID)
		cancel()
		switch {
		case err == nil:
			note = read
		case errors.Is(err, misskey.ErrKeyRefused):
			return err
		case errors.Is(err, misskey.ErrNotFound):
			return nil // It is deleted already.
		default:
			note = note.WithoutUnchecked()
		}
	}
	if shows, err := up.account.FinishStreamed(ctx, timeline, &note, up.mayAsk); err != nil || !shows {
		return err
	}
	notes := []misskey.Note{note}
	if err := up.account.complete(ctx, notes); err != nil {
		return err
	}
	up.hub.tellAll(StreamEvent{Kind: StreamNote, Timeline: timeline, Note: &notes[0]}, m.Size, func(st *Stream) bool {
		return st.timelines[timeline]
	})
	return nil
}

// setWaiting changes what waits for the user, if that is known.
func (up *upstream) setWaiting(change func(*waiting)) {
	h := up.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	up.changes++
	if !up.waiting.Known {
		return
	}
	before := up.waiting
	change(&up.waiting)
	if up.waiting == before {
		return
	}
	for st := range h.readers {
		h.tell(st, up.unread(), 0)
	}
}

// countUnread asks how much is unread. The server tells of most changes
// afterwards, but not of all: not that a follow request was rejected, nor of
// notifications that it counts and does not show. So it is asked again from
// time to time, and when recount says so.
func (up *upstream) countUnread(ctx context.Context) error {
	select {
	case <-up.mainUp:
	case <-ctx.Done():
		return ctx.Err()
	}
	h := up.hub
	for {
		h.mu.Lock()
		before := up.changes
		h.mu.Unlock()
		found, err := up.account.waitingNow(ctx, countTime)
		if errors.Is(err, misskey.ErrKeyRefused) {
			return err
		}
		// If it fails for the first time, browsers ask for the numbers as
		// they do without a stream.
		wait := h.streams.times.Recount
		if !up.account.can().TellsAll {
			wait = h.streams.times.Look
		}
		if err == nil && found.Known && !up.count(found, before) {
			// It is not clear whether what came meanwhile was counted.
			wait = h.streams.times.Settle
		}
		select {
		case <-time.After(wait):
		case <-up.recount:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// count tells the number, unless it has changed since.
func (up *upstream) count(found waiting, before int) bool {
	h := up.hub
	h.mu.Lock()
	defer h.mu.Unlock()
	if up.changes != before {
		return false
	}
	if up.waiting == found {
		return true
	}
	up.waiting = found
	for st := range h.readers {
		h.tell(st, up.unread(), 0)
	}
	return true
}

// noteChanged has a note read again soon. The server only tells that there
// is another reaction or vote. To count along would go wrong: whether what
// the reader sees has it already is not known, least of all for their own.
func (up *upstream) noteChanged(id string) {
	h := up.hub
	h.mu.Lock()
	watched := h.notes[id] > 0
	h.mu.Unlock()
	if !watched {
		return
	}
	times := h.streams.times
	up.changedMu.Lock()
	defer up.changedMu.Unlock()
	if _, known := up.changed[id]; known {
		return
	}
	due := time.Now().Add(times.Settle)
	if again := up.readAt[id].Add(times.Again); again.After(due) {
		due = again
	}
	up.changed[id] = due
	select {
	case up.news <- struct{}{}:
	default:
	}
}

func (up *upstream) forgetChange(id string) {
	up.changedMu.Lock()
	defer up.changedMu.Unlock()
	delete(up.changed, id)
}

// takeChanged returns the note that is due first, or how long to wait. The
// time is negative if there is none.
func (up *upstream) takeChanged() (id string, wait time.Duration) {
	up.changedMu.Lock()
	defer up.changedMu.Unlock()
	now := time.Now()
	for other, at := range up.readAt {
		if now.Sub(at) > up.hub.streams.times.Again {
			delete(up.readAt, other)
		}
	}
	var first time.Time
	for other, due := range up.changed {
		if id == "" || due.Before(first) {
			id, first = other, due
		}
	}
	if id == "" {
		return "", -1
	}
	if wait := first.Sub(now); wait > 0 {
		return "", wait
	}
	delete(up.changed, id)
	up.readAt[id] = now
	return id, 0
}

// readChanged reads notes that have changed, one after the other.
func (up *upstream) readChanged(ctx context.Context) error {
	for {
		id, wait := up.takeChanged()
		if id != "" {
			if err := up.passChanged(ctx, id); err != nil {
				return err
			}
			wait = up.hub.streams.times.Pace
			if err := sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		var due <-chan time.Time
		if wait > 0 {
			due = time.After(wait)
		}
		select {
		case <-due:
		case <-up.news:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (up *upstream) passChanged(ctx context.Context, id string) error {
	limited, cancel := context.WithTimeout(ctx, countTime)
	defer cancel()
	note, err := up.account.Note(limited, id)
	switch {
	case errors.Is(err, misskey.ErrKeyRefused):
		return err
	case errors.Is(err, misskey.ErrNotFound):
		up.hub.tellAll(StreamEvent{Kind: StreamNoteDeleted, NoteID: id}, 0, watches(id))
		return nil
	case err != nil || note.ID != id:
		return nil // It stays as it was until it changes again.
	}
	notes := []misskey.Note{note}
	if err := up.account.complete(ctx, notes); err != nil {
		return err
	}
	up.hub.tellAll(StreamEvent{Kind: StreamNoteChanged, NoteID: id, Note: &notes[0]}, changedSize, watches(id))
	return nil
}

// changedSize is what a note that was read counts for in the queue of a
// reader. Its real size is not known here.
const changedSize = 8 << 10
