package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"uuid"

	"mikao/internal/cache"
	"mikao/internal/misskey"
)

// How many notifications a page has by default, and at most, which is
// Misskey's own limit. Mastodon gives fewer. Similar ones are grouped
// afterwards.
const (
	DefaultNotifications = 20
	MaxNotifications     = 100
)

// NotificationsRequest asks for a part of the notifications of an account,
// the newest part by default.
type NotificationsRequest struct {
	// Until asks for those before the one with this id.
	Until string
	// Since asks for those that directly follow the one with this id, up to
	// MaxNotifications, whatever Limit is.
	Since string
	// Limit is how many to read at most; 0 means DefaultNotifications.
	Limit int
}

// NotificationGroup is a notification, or several similar ones that
// directly follow each other: reactions to one note, or renotes of one.
type NotificationGroup struct {
	// Members has the newest first, and is never empty. Only the first one
	// has its Note.
	Members []misskey.Notification
	// ReactionURLs has the URLs of the custom emoji of the account's server
	// in the reactions of Members, by the reaction as it is there.
	ReactionURLs map[string]string
}

// NotificationPage is a part of the notifications of an account.
type NotificationPage struct {
	// Groups has the newest first.
	Groups []NotificationGroup
	// Older is what Until must be for those before these, or empty if there
	// are none.
	Older string
	// Newest is the id of the newest one here, or empty without any.
	Newest string
	// Unread is how many the account has not read, or nil if this is not
	// the newest part or if the server did not say. It can count some that
	// the server does not show.
	Unread *int
	// FollowRequests is whether somebody waits for an answer to a request
	// to follow the account. It is nil whenever Unread is.
	FollowRequests *bool
	// HeldBack is nil if this is not the newest part, or if servers of this
	// kind do nothing like that.
	HeldBack *HeldBack
}

// HeldBack are notifications that a server keeps apart, as the settings of
// the account say, until its user decides about those who caused them. A list
// of notifications does not have them, nor does the number of unread ones.
type HeldBack struct {
	// Users is how many caused them, and Notifications how many there are. Both
	// are nil if the server did not say.
	Users, Notifications *int
	// Others means that there can be more, of which the server never says how
	// many.
	Others bool
	// URL is the page of the server that shows them.
	URL string
}

// ReadNotifications returns a part of the notifications of an account. They
// stay unread.
//
// It makes one call for them, or two if a Misskey server shows none of those
// it counted. With the newest part, it asks what waits for the user and what is
// held back.
func (s *Service) ReadNotifications(ctx context.Context, actor Actor, id uuid.UUID, r NotificationsRequest) (NotificationPage, error) {
	paging := misskey.Paging{UntilID: r.Until, Limit: r.Limit}
	if r.Limit == 0 {
		paging.Limit = DefaultNotifications
	}
	if paging.Limit < 0 || paging.Limit > MaxNotifications {
		return NotificationPage{}, &InputError{"limit", fmt.Sprintf("must be between 1 and %d", MaxNotifications)}
	}
	if r.Until != "" && r.Since != "" {
		return NotificationPage{}, &InputError{"since", "cannot be combined with older notifications"}
	}
	for field, id := range map[string]string{"until": r.Until, "since": r.Since} {
		if id != "" {
			if err := checkNotificationID(field, id); err != nil {
				return NotificationPage{}, err
			}
		}
	}
	var page NotificationPage
	err := s.useConnection(ctx, actor, id, ActionConnectionReadNotifications, func(ctx context.Context, a *activeAccount) (err error) {
		if r.Since != "" {
			page, err = a.notificationsAfter(ctx, r.Since)
			return err
		}
		var (
			reading            sync.WaitGroup
			waiting            waiting
			held               *HeldBack
			unreadErr, heldErr error
		)
		if r.Until == "" {
			reading.Go(func() { waiting, unreadErr = a.waitingNow(ctx, countWait) })
			reading.Go(func() {
				limited, cancel := context.WithTimeout(ctx, countWait)
				defer cancel()
				held, heldErr = a.HeldBack(limited)
			})
		}
		answer, err := a.Notifications(ctx, paging)
		reading.Wait()
		for _, other := range []error{unreadErr, heldErr} {
			if errors.Is(other, misskey.ErrKeyRefused) {
				err = other
			}
		}
		if err != nil {
			return err
		}
		page, err = a.notificationPage(ctx, answer.Items)
		page.Older = answer.Last
		page.Unread, page.FollowRequests = waiting.present()
		page.HeldBack = held
		return err
	})
	if err != nil {
		return NotificationPage{}, err
	}
	return page, nil
}

func checkNotificationID(field, id string) error {
	if !remoteIDPattern.MatchString(id) {
		return &InputError{field, "is not the id of a notification"}
	}
	return nil
}

// ReadMark is what became of the wish to mark notifications as read.
type ReadMark struct {
	// Marked is false if there were newer ones than the actor has seen.
	// All stay unread then.
	Marked bool
	// Newer has those that came after the ones the actor has seen, up to
	// MaxNotifications. If Marked is true, they came at the same time, and
	// may be read or not.
	Newer NotificationPage
	// Unchecked is true if they were marked, but the server failed to say
	// what came at the same time.
	Unchecked bool
}

// MarkNotificationsRead marks all notifications of an account as read, if
// seen is the newest of them. It is empty for whoever has seen that there
// are none. If it is nil, they are marked whatever they are.
//
// This looks for newer ones before, and does nothing if there are any. Misskey
// can only mark all at once, so there it looks again afterwards, since one may
// have arrived in between, and returns that too. It makes up to three calls to
// the server, or four if that runs Mastodon.
func (s *Service) MarkNotificationsRead(ctx context.Context, actor Actor, id uuid.UUID, seen *string) (ReadMark, error) {
	if seen != nil && *seen != "" {
		if err := checkNotificationID("seen", *seen); err != nil {
			return ReadMark{}, err
		}
	}
	var mark ReadMark
	err := s.useConnection(ctx, actor, id, ActionConnectionMarkNotificationsRead, func(ctx context.Context, a *activeAccount) (err error) {
		look := func() error {
			if seen == nil {
				return nil
			}
			mark.Newer, err = a.notificationsAfter(ctx, *seen)
			return err
		}
		if err := look(); err != nil || len(mark.Newer.Groups) > 0 {
			return err
		}
		exact, err := a.MarkNotificationsRead(ctx, seen)
		a.changed(ctx) // the number of unread ones
		if err != nil {
			return err
		}
		mark.Marked = true
		if !a.can().TellsAll {
			s.streams.recount(id) // The next one would be added to the old number.
		}
		if exact {
			return nil // What has arrived since stays unread.
		}
		if err := look(); errors.Is(err, misskey.ErrKeyRefused) {
			return err
		} else if err != nil {
			// That they are marked must not look like a failure.
			mark.Unchecked = true
		}
		return nil
	})
	if err != nil {
		return ReadMark{}, err
	}
	return mark, nil
}

// notificationsAfter returns those after the one with an id, or the newest
// if it is empty.
func (a *activeAccount) notificationsAfter(ctx context.Context, id string) (NotificationPage, error) {
	answer, err := a.Notifications(ctx, misskey.Paging{SinceID: id, Limit: MaxNotifications})
	if err != nil {
		return NotificationPage{}, err
	}
	if id != "" {
		// Misskey begins with the oldest here.
		slices.Reverse(answer.Items)
	}
	page, err := a.notificationPage(ctx, answer.Items)
	if id == "" {
		page.Older = answer.Last
	}
	return page, err
}

// notificationPage groups and completes notifications, the newest first.
func (a *activeAccount) notificationPage(ctx context.Context, list []misskey.Notification) (NotificationPage, error) {
	page := NotificationPage{Groups: []NotificationGroup{}}
	if err := a.checkAnswer(list); err != nil {
		return page, err
	}
	if len(list) > 0 {
		page.Newest = list[0].ID
	}
	for _, n := range list {
		if last := len(page.Groups) - 1; last >= 0 && similar(page.Groups[last].Members[0], n) {
			n.Note = nil
			page.Groups[last].Members = append(page.Groups[last].Members, n)
			continue
		}
		page.Groups = append(page.Groups, NotificationGroup{Members: []misskey.Notification{n}})
	}
	var c completion
	for i := range page.Groups {
		c.notifications(a, &page.Groups[i])
	}
	c.finish(ctx, a)
	return page, nil
}

// similar reports whether two notifications belong into one group.
func similar(a, b misskey.Notification) bool {
	if a.Type != b.Type || a.Note == nil || b.Note == nil {
		return false
	}
	switch a.Type {
	case misskey.NotificationReaction:
		return a.Note.ID == b.Note.ID
	case misskey.NotificationRenote:
		return a.Note.RenoteID != "" && a.Note.RenoteID == b.Note.RenoteID
	}
	return false
}

// notifications completes a group.
func (c *completion) notifications(a *activeAccount, g *NotificationGroup) {
	g.ReactionURLs = map[string]string{}
	if note := g.Members[0].Note; note != nil {
		c.note(a, note)
	}
	for i := range g.Members {
		n := &g.Members[i]
		if n.User != nil {
			c.user(n.User)
		}
		// Unlike notes, notifications name those of the server without the
		// host ".".
		name, custom := strings.CutPrefix(n.Reaction, ":")
		name = strings.TrimSuffix(strings.TrimSuffix(name, ":"), "@.")
		if !custom || strings.Contains(name, "@") {
			continue
		}
		c.names = append(c.names, name)
		c.fill = append(c.fill, func(known map[string]Emoji) {
			if emoji, ok := known[name]; ok {
				g.ReactionURLs[n.Reaction] = emoji.URL
			}
		})
	}
}

const (
	// countsPerUser is how many accounts of a user are asked at once for
	// their number of unread notifications. It is far below callsPerUser,
	// so that slow servers do not hold up the pages of others.
	countsPerUser = 4
	// countTime limits such a call.
	countTime = 10 * time.Second
	// countWait limits how long CountUnread waits for all of them, and how
	// long the notifications of an account wait for its number.
	countWait = 2 * time.Second
)

// waiting is what waits for the user of an account, unless the server
// failed to tell.
type waiting struct {
	Known          bool
	Unread         int // notifications
	FollowRequests bool
}

func (w waiting) present() (unread *int, followRequests *bool) {
	if !w.Known {
		return nil, nil
	}
	return &w.Unread, &w.FollowRequests
}

// waitings are kept a little shorter than the time after which a
// browser asks again.
var waitings = cache.NewKind[waiting]("waiting", 50*time.Second)

// waiting returns what waits for the user, from the cache if possible. That a server fails is kept too, so that it is not asked all
// the time.
func (a *activeAccount) waiting(ctx context.Context) (waiting, error) {
	return cachedRead(ctx, a, waitings, []string{}, func(ctx context.Context) (waiting, error) {
		leave, err := a.service.counting.Enter(ctx, a.connection.OwnerID)
		if err != nil {
			return waiting{}, err
		}
		defer leave()
		return a.waitingNow(ctx, countTime)
	})
}

// waitingNow asks the server what waits for the user. It is not known if
// the server fails. The only errors are that the key was refused and
// that the server was not asked.
func (a *activeAccount) waitingNow(ctx context.Context, limit time.Duration) (waiting, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	found, err := a.Waiting(ctx)
	switch {
	case errors.Is(err, misskey.ErrKeyRefused) || errors.Is(err, misskey.ErrBusy):
		return waiting{}, err
	case err != nil:
		return waiting{}, nil
	}
	return found, nil
}

// Unread says how many notifications of an account are not read, and
// whether somebody waits for an answer to a follow request.
type Unread struct {
	Connection Connection
	// Count is nil if it is not known now.
	Count *int
	// FollowRequests is nil whenever Count is.
	FollowRequests *bool
}

// CountUnread returns the numbers of unread notifications of a user's own
// accounts that can be used for that. It waits two seconds at most: a server
// that takes longer goes on answering, for the next time.
//
// An account is asked once within the lifetime of waitings, however often this
// is called, as long as there is Redis to keep the answer.
func (s *Service) CountUnread(ctx context.Context, actor Actor) ([]Unread, error) {
	if actor.kind != KindUser {
		return nil, ErrNotAllowed
	}
	own, err := s.ListConnections(ctx, actor, &actor.userID, PageRequest{Limit: MaxLimit})
	if err != nil {
		return nil, err
	}
	counts := []Unread{}
	for _, c := range own.Items {
		if c.State == StateActive && c.Abilities().Notifications && c.approved(ActionConnectionReadNotifications) == nil {
			counts = append(counts, Unread{Connection: c})
		}
	}
	limited, cancel := context.WithTimeout(ctx, countWait)
	defer cancel()
	var asking sync.WaitGroup
	for i := range counts {
		asking.Go(func() {
			// Whatever is wrong with an account, its own pages say it.
			_ = s.useConnection(limited, actor, counts[i].Connection.ID, ActionConnectionReadNotifications, func(ctx context.Context, a *activeAccount) error {
				found, err := a.waiting(ctx)
				counts[i].Count, counts[i].FollowRequests = found.present()
				return err
			})
		})
	}
	asking.Wait()
	return counts, ctx.Err()
}
