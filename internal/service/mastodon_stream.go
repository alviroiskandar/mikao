package service

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
)

// mastodonStream is a serverStream of a Mastodon server.
//
// The server confirms nothing. So a channel counts as confirmed once the server
// has answered a ping after it was asked, and settle has passed without an
// error. Whoever hears that asks for what came before, which covers what is
// still missed if the server was slower.
//
// ChannelMain and the home timeline come through the same stream of the server,
// which also tells that any post in it was changed or deleted.
type mastodonStream struct {
	ws     *mastodon.Stream
	server mastodonServer
	settle time.Duration

	ctx       context.Context // ends with Close
	cancel    context.CancelFunc
	heard     chan mastodon.StreamMessage
	confirmed chan string // ids of channels
	ended     chan struct{}
	err       error // why it has ended

	// Only Read uses these. notifies means that ChannelMain was confirmed, and
	// held has notifications that wait for others until due.
	notifies bool
	held     []misskey.StreamMessage
	due      <-chan time.Time

	mu sync.Mutex
	// ids are those of the connected channels, by Misskey's names.
	ids map[string]string
	// asked is when the server was asked for each of its streams, and left when
	// it was last told to end one.
	asked, left map[string]time.Time
}

// mastodonStreams has the server's name of each channel.
var mastodonStreams = map[string]string{
	misskey.ChannelMain:           mastodon.StreamUser,
	misskey.ChannelHomeTimeline:   mastodon.StreamUser,
	misskey.ChannelLocalTimeline:  mastodon.StreamPublicLocal,
	misskey.ChannelGlobalTimeline: mastodon.StreamPublic,
}

// OpenStream goes to where the server says that its streams are.
func (m mastodonServer) OpenStream(ctx context.Context) (serverStream, error) {
	about, err := m.instance(ctx)
	if err != nil {
		return nil, err
	}
	ws, err := m.client.OpenStream(ctx, about.Configuration.URLs.Streaming)
	if err != nil {
		return nil, fromMastodon(err)
	}
	s := &mastodonStream{
		ws: ws, server: m, settle: m.confirm,
		heard: make(chan mastodon.StreamMessage), confirmed: make(chan string), ended: make(chan struct{}),
		ids: map[string]string{}, asked: map[string]time.Time{}, left: map[string]time.Time{},
	}
	s.ctx, s.cancel = context.WithCancel(context.WithoutCancel(ctx))
	go s.hear()
	return s, nil
}

// hear reads until the stream ends. It is on its own since a WebSocket whose
// reader gives up is closed.
func (s *mastodonStream) hear() {
	defer close(s.ended)
	for {
		m, err := s.ws.Read(s.ctx)
		if err != nil {
			s.err = fromMastodon(err)
			return
		}
		select {
		case s.heard <- m:
		case <-s.ctx.Done():
			s.err = s.ctx.Err()
			return
		}
	}
}

func (s *mastodonStream) Close() {
	s.cancel()
	s.ws.Close()
}

func (s *mastodonStream) Ping(ctx context.Context) error { return fromMastodon(s.ws.Ping(ctx)) }

// WatchNote has nothing to ask for: the server tells of changes without that,
// or not at all.
func (*mastodonStream) WatchNote(context.Context, string) error { return nil }

// UnwatchNote reverses WatchNote.
func (*mastodonStream) UnwatchNote(context.Context, string) error { return nil }

// Connect has the server asked, and does not wait for it.
func (s *mastodonStream) Connect(_ context.Context, id, channel string) error {
	name := mastodonStreams[channel]
	if name == "" {
		return ErrNoTimeline
	}
	s.mu.Lock()
	s.ids[channel] = id
	s.mu.Unlock()
	go func() {
		if s.subscribe(id, channel, name) == nil {
			select {
			case s.confirmed <- id:
			case <-s.ctx.Done():
			}
		}
	}()
	return nil
}

// subscribe returns once the server most likely tells of a channel. What breaks
// off the stream also ends hear.
func (s *mastodonStream) subscribe(id, channel, name string) error {
	// The server would ignore it as long as it has not ended the one before.
	s.mu.Lock()
	wait := time.Until(s.left[name].Add(s.settle))
	s.mu.Unlock()
	if err := sleep(s.ctx, wait); err != nil {
		return err
	}
	s.mu.Lock()
	if s.ids[channel] != id {
		s.mu.Unlock()
		return context.Canceled // Nobody wants it any more.
	}
	at := s.asked[name]
	if at.IsZero() {
		if err := s.ws.Subscribe(s.ctx, name); err != nil {
			s.mu.Unlock()
			return err
		}
		at = time.Now()
		s.asked[name] = at
	}
	s.mu.Unlock()
	if err := s.ws.Ping(s.ctx); err != nil {
		return err
	}
	return sleep(s.ctx, time.Until(at.Add(s.settle)))
}

// Disconnect reverses Connect. What belongs to the account is told on, which
// takes no further call for whoever comes back.
func (s *mastodonStream) Disconnect(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for channel, connected := range s.ids {
		if connected != id {
			continue
		}
		delete(s.ids, channel)
		name := mastodonStreams[channel]
		if name == mastodon.StreamUser || s.asked[name].IsZero() {
			return nil
		}
		delete(s.asked, name)
		s.left[name] = time.Now()
		return fromMastodon(s.ws.Unsubscribe(s.ctx, name))
	}
	return nil
}

func (s *mastodonStream) idOf(channel string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ids[channel]
}

// notificationsWait is how long a notification waits for others with lower ids.
// The server works on several at once, so they can come in another order than
// that of their ids, by which lists take them for new.
const notificationsWait = 300 * time.Millisecond

func (s *mastodonStream) Read(ctx context.Context) (misskey.StreamMessage, error) {
	for {
		if len(s.held) > 0 && s.due == nil {
			first := s.held[0]
			s.held = s.held[1:]
			return first, nil
		}
		select {
		case <-s.due:
			s.due = nil
			slices.SortFunc(s.held, func(a, b misskey.StreamMessage) int {
				return compareIDs(a.Notification.ID, b.Notification.ID)
			})
		case id := <-s.confirmed:
			s.notifies = s.notifies || id == s.idOf(misskey.ChannelMain)
			return misskey.StreamMessage{Kind: misskey.StreamConnected, ID: id}, nil
		case m := <-s.heard:
			told, ok := s.translate(m)
			if !ok {
				continue
			}
			told.Size = m.Size
			if told.Kind != misskey.StreamNotification {
				return told, nil
			}
			if s.held = append(s.held, told); s.due == nil {
				s.due = time.After(notificationsWait)
			}
		case <-s.ended:
			return misskey.StreamMessage{}, s.err
		case <-ctx.Done():
			s.Close()
			return misskey.StreamMessage{}, ctx.Err()
		}
	}
}

// translate returns false for what does not show.
func (s *mastodonStream) translate(m mastodon.StreamMessage) (misskey.StreamMessage, bool) {
	switch m.Kind {
	case mastodon.StreamEdited:
		return misskey.StreamMessage{Kind: misskey.StreamNoteChanged, NoteID: m.Status.ID}, true
	case mastodon.StreamDeleted:
		return misskey.StreamMessage{Kind: misskey.StreamNoteDeleted, NoteID: m.StatusID}, true
	case mastodon.StreamNotified:
		if !s.notifies {
			// Whoever hears of the confirmation asks for it, and for what came
			// before it, which nobody would look for any more after this.
			return misskey.StreamMessage{}, false
		}
		n := s.server.reader("notifications").notification(*m.Notification)
		return misskey.StreamMessage{Kind: misskey.StreamNotification, ID: misskey.ChannelMain, Notification: &n}, true
	}
	channel, where := misskey.ChannelHomeTimeline, "home"
	switch m.Stream {
	case mastodon.StreamPublicLocal:
		channel, where = misskey.ChannelLocalTimeline, "public"
	case mastodon.StreamPublic:
		channel, where = misskey.ChannelGlobalTimeline, "public"
	}
	id := s.idOf(channel)
	if id == "" {
		return misskey.StreamMessage{}, false
	}
	status := *m.Status
	if where == "public" {
		s.server.forAccount(&status)
	}
	n, ok := s.server.reader(where).note(status)
	if !ok || isHiddenIn(n) {
		return misskey.StreamMessage{}, false
	}
	n.Extra.Unchecked = where == "public" && n.Renote != nil
	return misskey.StreamMessage{Kind: misskey.StreamNote, ID: id, Note: &n}, true
}

// isHiddenIn reports whether a list leaves out a post, as a filter hides it or
// what it boosts.
func isHiddenIn(n misskey.Note) bool {
	return isFilteredOut(n) || n.IsPureRenote() && n.Renote != nil && isFilteredOut(*n.Renote)
}

// forAccount completes a public post that the server has rendered for nobody,
// as far as that is possible without asking: who may quote it, and that nobody
// votes in their own polls. Whether the author follows the account, or the other
// way round, is not known here, so such a post cannot be quoted until it is read
// again.
func (m mastodonServer) forAccount(s *mastodon.Status) {
	own := s.Account.ID == m.self
	if q := s.QuoteApproval; q != nil {
		approval := *q
		switch {
		case own || slices.Contains(q.Automatic, "public"):
			approval.CurrentUser = "automatic"
		case slices.Contains(q.Manual, "public"):
			approval.CurrentUser = "manual"
		}
		s.QuoteApproval = &approval
	}
	if own && s.Poll != nil {
		poll := *s.Poll
		poll.Voted = true
		s.Poll = &poll
	}
}

// FinishStreamed adds the post that one replies to, and has the server check a
// quote that it has sent to everybody. Both take the same call.
func (m mastodonServer) FinishStreamed(ctx context.Context, timeline TimelineName, n *misskey.Note, mayAsk func() bool) (shows bool, err error) {
	replies := n
	if n.IsPureRenote() && n.Renote != nil {
		replies = n.Renote
	}
	unchecked := n.Extra != nil && n.Extra.Unchecked
	var ids []string
	if unchecked {
		ids = append(ids, n.ID)
	}
	if replies.ReplyID != "" && replies.Reply == nil && !isFilteredOut(*replies) {
		ids = append(ids, replies.ReplyID)
	}
	if len(ids) == 0 {
		return true, nil
	}
	var found []mastodon.Status
	if mayAsk() {
		limited, cancel := context.WithTimeout(ctx, replyWait)
		found, err = m.client.Statuses(limited, ids)
		cancel()
		if unchecked && err == nil && !slices.ContainsFunc(found, func(s mastodon.Status) bool { return s.ID == n.ID }) {
			return false, nil // It is gone, or the account does not want to see it.
		}
		if err = fromMastodon(err); errors.Is(err, misskey.ErrKeyRefused) {
			return false, err
		}
	}
	reader := m.reader(filterContexts[timeline])
	var replied *misskey.Note
	for _, s := range found {
		read, ok := reader.note(s)
		switch {
		case unchecked && s.ID == n.ID:
			if !ok || isHiddenIn(read) {
				return false, nil
			}
			*n, unchecked = read, false
		case ok && s.Reblog == nil:
			replied = &read
		}
	}
	if unchecked {
		n.RenoteID, n.Renote = "", nil
		n.Extra.QuoteState, n.Extra.Unchecked = misskey.QuoteUnavailable, false
	}
	if replied != nil && replied.ID == replies.ReplyID {
		replies.Reply = replied
	}
	return true, nil
}

// filterContexts has what filters call the timelines. Notifications have no
// name.
var filterContexts = map[TimelineName]string{
	"": "notifications", TimelineHome: "home", TimelineLocal: "public", TimelineGlobal: "public",
}

// NotesNow makes one call to the server.
func (m mastodonServer) NotesNow(ctx context.Context, ids []string) ([]misskey.Note, error) {
	found, err := m.client.Statuses(ctx, ids)
	if err != nil {
		return nil, fromMastodon(err)
	}
	notes := make([]misskey.Note, 0, len(found))
	for _, s := range found {
		if n, ok := m.asked(s); ok {
			notes = append(notes, n)
		}
	}
	return notes, nil
}
