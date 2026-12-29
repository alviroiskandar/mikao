package service

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"mikao/internal/misskey"
)

// Followed is what has arrived in a followed list, the oldest first.
type Followed[T any] struct {
	Items []T
	// Missed is true if so many had arrived while the server could not be
	// reached that some between the last ones and these are left out.
	Missed bool
}

const (
	// catchUpPages is how many pages of MaxNotes, or MaxNotifications, are
	// asked for after a gap.
	catchUpPages = 10
	// rememberedNotes is how many ids of notes are remembered, to tell
	// nothing twice.
	rememberedNotes = 5 * MaxNotes
)

// FollowTimeline calls tell with each note that arrives in a timeline, until
// ctx ends, the actor may not use the connection any more, or tell returns
// an error. It begins after the note since, or now if that is empty. When
// the server cannot be reached, it tries again, and tells what it has
// missed.
//
// The command line's use is recorded once.
func (s *Service) FollowTimeline(ctx context.Context, actor Actor, id uuid.UUID, name TimelineName, since string, tell func(Followed[misskey.Note]) error) error {
	ask, err := timelineList(name)
	if err != nil {
		return err
	}
	if since != "" {
		if err := checkNoteID("since", since); err != nil {
			return err
		}
	}
	// Notes of other servers can come later than others that are newer.
	seen := &recentIDs{}
	f := &follower[misskey.Note]{
		service: s, actor: actor, connection: id, action: ActionConnectionReadTimeline,
		timeline: name, newest: since, hasNewest: since != "", tell: tell,
		read: func(ctx context.Context, a *activeAccount, since string) ([]misskey.Note, string, error) {
			page, err := a.notes(ctx, NotesRequest{Since: since, Limit: MaxNotes}, ask(a))
			slices.Reverse(page.Notes)
			return page.Notes, page.Newer, timelineError(err)
		},
		event: func(e StreamEvent) (note misskey.Note, id string, isNew bool) {
			if e.Kind != StreamNote || e.Timeline != name {
				return note, "", false
			}
			return *e.Note, e.Note.ID, true
		},
		isNew: func(n misskey.Note) bool { return seen.add(n.ID) },
	}
	return f.run(ctx)
}

// FollowNotifications is FollowTimeline for the notifications of an
// account. Similar ones are grouped only if they were missed.
func (s *Service) FollowNotifications(ctx context.Context, actor Actor, id uuid.UUID, tell func(Followed[NotificationGroup]) error) error {
	// The server can work on several at once, so one can come after another that
	// has a later id.
	seen := &recentIDs{}
	f := &follower[NotificationGroup]{
		service: s, actor: actor, connection: id, action: ActionConnectionReadNotifications, tell: tell,
		read: func(ctx context.Context, a *activeAccount, since string) ([]NotificationGroup, string, error) {
			page, err := a.notificationsAfter(ctx, since)
			slices.Reverse(page.Groups)
			return page.Groups, page.Newest, err
		},
		event: func(e StreamEvent) (g NotificationGroup, id string, isNew bool) {
			if e.Kind != StreamNotification {
				return g, "", false
			}
			return *e.Notification, e.Notification.Members[0].ID, true
		},
		isNew: func(g NotificationGroup) (isNew bool) {
			for _, n := range g.Members {
				isNew = seen.add(n.ID) || isNew
			}
			return isNew
		},
	}
	return f.run(ctx)
}

// follower follows one list.
type follower[T any] struct {
	service    *Service
	actor      Actor
	connection uuid.UUID
	action     Action
	timeline   TimelineName // empty for notifications

	// newest is the last id that was told or skipped. If the list was
	// empty at the beginning, it is empty.
	newest    string
	hasNewest bool

	// read returns what follows an id, the oldest first, and the last id of
	// that; or the newest part if since is empty.
	read func(ctx context.Context, a *activeAccount, since string) ([]T, string, error)
	// event returns what an event brings, if it is of this list.
	event func(StreamEvent) (T, string, bool)
	// isNew reports whether something was not told yet.
	isNew func(T) bool
	tell  func(Followed[T]) error
}

func (f *follower[T]) run(ctx context.Context) error {
	action := f.action
	for {
		st, err := f.open(ctx, action)
		if err != nil {
			return err
		}
		action = ""
		err = f.follow(ctx, st)
		st.Close()
		// Both are repaired by another stream, which catches up.
		if !errors.Is(err, ErrStreamBehind) && !errors.Is(err, ErrKeyReplaced) {
			return err
		}
	}
}

// open opens a stream, and records that if there is an action.
func (f *follower[T]) open(ctx context.Context, action Action) (*Stream, error) {
	if action != "" {
		return f.service.OpenStream(ctx, f.actor, f.connection, action, nil)
	}
	var c ownedConnection
	err := f.service.read(ctx, f.actor, func(op *operation) (err error) {
		c, err = op.connection(ctx, f.connection)
		if err != nil {
			return err
		}
		if !op.mayUse(c.OwnerID) {
			return ErrNotFound
		}
		return c.usable()
	})
	if err != nil {
		return nil, err
	}
	return f.service.streams.add(f.actor, c.Connection, nil)
}

func (f *follower[T]) follow(ctx context.Context, st *Stream) error {
	if f.timeline != "" { // Notifications come without asking.
		if err := st.Follow(f.timeline); err != nil {
			return err
		}
	}
	if !f.hasNewest {
		// Only what arrives from now on is told. An error says right away
		// what is wrong, such as a timeline that is turned off.
		err := st.hub.use(ctx, func(ctx context.Context, a *activeAccount) error {
			items, last, err := f.read(ctx, a, "")
			for _, item := range items {
				f.isNew(item)
			}
			f.newest = last
			return err
		})
		if err != nil {
			return err
		}
		f.hasNewest = true
	}
	isLive := false
	for {
		e, err := f.next(ctx, st, isLive)
		if err != nil {
			return err
		}
		if e.Kind == StreamDown {
			isLive = false
		}
		if e.Kind == StreamLive && e.Timeline == f.timeline {
			isLive = true
			if err := f.catchUp(ctx, st, true); err != nil {
				return err
			}
			continue
		}
		item, id, isNew := f.event(e)
		if !isNew || !f.isNew(item) {
			continue
		}
		f.newest = laterID(f.newest, id)
		if err := f.tell(Followed[T]{Items: []T{item}}); err != nil {
			return err
		}
	}
}

// next waits for the next event. As long as the stream is not live, it asks from
// time to time what is new: a server can work without its streams.
func (f *follower[T]) next(ctx context.Context, st *Stream, isLive bool) (StreamEvent, error) {
	for {
		if isLive {
			return st.Next(ctx)
		}
		limited, cancel := context.WithTimeout(ctx, f.service.streams.times.Look)
		e, err := st.Next(limited)
		isLate := limited.Err() != nil && ctx.Err() == nil
		cancel()
		if err == nil || !isLate || !errors.Is(err, context.DeadlineExceeded) {
			return e, err
		}
		if err := f.catchUp(ctx, st, false); err != nil {
			return StreamEvent{}, err
		}
	}
}

// catchUp tells what has arrived before the stream was live. If the server
// fails, it tries again if insists is true. The stream keeps what arrives meanwhile, or ends
// if that is too much, and then everything begins anew.
func (f *follower[T]) catchUp(ctx context.Context, st *Stream, insists bool) error {
	times := f.service.streams.times
	delay := retryDelay{times.Retry, times.RetryMax}
	// Misskey may still be putting the last notes into its lists.
	wait := times.Settle
	for pages := 0; ; {
		if err := sleep(ctx, wait); err != nil {
			return err
		}
		since, missed := f.newest, pages == catchUpPages
		if missed {
			since = "" // It goes on with the newest part.
		}
		var (
			items []T
			last  string
		)
		err := st.hub.use(ctx, func(ctx context.Context, a *activeAccount) (err error) {
			items, last, err = f.read(ctx, a, since)
			return err
		})
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil && !isOfServer(err):
			return err
		case err != nil && !insists:
			return nil
		case err != nil:
			wait = delay.take()
			continue
		}
		wait = 0
		items = slices.DeleteFunc(items, func(item T) bool { return !f.isNew(item) })
		if len(items) > 0 || missed {
			if err := f.tell(Followed[T]{Items: items, Missed: missed}); err != nil {
				return err
			}
		}
		// An empty list had no part to go on from.
		if last == "" || last == since || missed || since == "" {
			f.newest = laterID(f.newest, last)
			return nil
		}
		f.newest = last
		pages++
	}
}

// isOfServer reports whether a server is to blame for an error, so that
// trying again can help.
func isOfServer(err error) bool {
	var remote *misskey.Error
	return errors.As(err, &remote) && !endsAccessFor(err) &&
		!errors.Is(err, misskey.ErrPermissionMissing) && !errors.Is(err, misskey.ErrAccountSuspended) &&
		!errors.Is(err, misskey.ErrAccountDeleted) && !errors.Is(err, misskey.ErrRefused)
}

// recentIDs remembers the last ids that were added.
type recentIDs struct {
	known map[string]bool
	order []string
}

// add returns false if it remembers the id.
func (r *recentIDs) add(id string) bool {
	if r.known[id] {
		return false
	}
	if r.known == nil {
		r.known = map[string]bool{}
	}
	r.known[id] = true
	r.order = append(r.order, id)
	if len(r.order) > rememberedNotes {
		delete(r.known, r.order[0])
		r.order = r.order[1:]
	}
	return true
}
