package service

import (
	"context"
	"errors"
	"slices"
	"strings"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/richtext"
)

// mastodonNotifications is how many Mastodon gives at once.
const mastodonNotifications = 80

// Notifications makes one call to the server, and another one if there are
// replies to posts.
func (m mastodonServer) Notifications(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Notification], error) {
	limit := min(p.Limit, mastodonNotifications)
	found, err := m.client.Notifications(ctx, mastodon.Paging{Before: p.UntilID, After: p.SinceID, Limit: limit})
	if err != nil {
		return misskey.Page[misskey.Notification]{}, fromMastodon(err)
	}
	page := misskey.Page[misskey.Notification]{Dropped: found.Dropped, Items: make([]misskey.Notification, 0, len(found.Items))}
	if p.SinceID == "" && len(found.Items)+found.Dropped >= limit {
		// The last page names another one after it, too.
		page.Last = found.Older
	}
	reader := m.reader("notifications")
	var notes []*misskey.Note
	for _, n := range found.Items {
		item := reader.notification(n)
		page.Items = append(page.Items, item)
		if item.Note != nil {
			notes = append(notes, item.Note)
		}
	}
	if err := m.addReplied(ctx, reader, notes); err != nil {
		return misskey.Page[misskey.Notification]{}, err
	}
	if p.SinceID != "" {
		slices.Reverse(page.Items) // Misskey begins with the oldest here.
	}
	return page, nil
}

// markTries is how often mikao looks where the marker is and moves it, if
// another program moves it at the same moment.
const markTries = 3

// MarkNotificationsRead moves the marker that the programs of the account
// share. It looks where that is before, since one that goes back would make
// unread again what was read elsewhere. If another program moves it between
// these two calls, that can still happen; nothing becomes read that nobody has
// seen.
//
// The marker need not be the id of a notification that exists. One that is
// ahead of all would make those read that are still to come, so it never goes
// beyond the newest.
func (m mastodonServer) MarkNotificationsRead(ctx context.Context, seen *string) (exact bool, err error) {
	if seen != nil && *seen == "" {
		return true, nil
	}
	newest, err := m.client.Notifications(ctx, mastodon.Paging{Limit: 1})
	if err != nil {
		return true, fromMastodon(err)
	}
	if len(newest.Items) == 0 {
		return true, nil // They are gone.
	}
	target := newest.Items[0].ID
	if seen != nil && compareIDs(*seen, target) < 0 {
		target = *seen
	}
	for try := 1; ; try++ {
		marker, err := m.client.NotificationMarker(ctx)
		if err != nil {
			return true, fromMastodon(err)
		}
		if compareIDs(marker, target) >= 0 {
			return true, nil
		}
		err = m.client.SetNotificationMarker(ctx, target)
		var refused *mastodon.Error
		if errors.As(err, &refused) && refused.Status == 409 && try < markTries {
			continue // The other program was first, and this one has changed nothing.
		}
		return true, fromMastodon(err)
	}
}

// Waiting makes two calls to the server. Neither counts for the limit on
// paging, which is the first to be reached.
func (m mastodonServer) Waiting(ctx context.Context) (waiting, error) {
	unread, err := m.client.UnreadNotifications(ctx)
	if err != nil {
		return waiting{}, fromMastodon(err)
	}
	me, err := m.client.Me(ctx)
	if err != nil {
		return waiting{}, fromMastodon(err)
	}
	return waiting{true, max(unread, 0), me.Source.FollowRequestsCount > 0}, nil
}

// HeldBack makes one call to the server.
func (m mastodonServer) HeldBack(ctx context.Context) (*HeldBack, error) {
	held := &HeldBack{URL: m.origin.String() + "/notifications/requests"}
	found, err := m.client.HeldBack(ctx)
	if err != nil {
		return held, fromMastodon(err)
	}
	held.Users, held.Notifications = new(max(found.Users, 0)), new(max(found.Notifications, 0))
	held.Others = found.Others
	return held, nil
}

// mastodonNotificationTypes has the types that mikao knows by Mastodon's names.
var mastodonNotificationTypes = map[string]misskey.NotificationType{
	"mention": misskey.NotificationMention, "status": misskey.NotificationNote, "reblog": misskey.NotificationRenote,
	"follow": misskey.NotificationFollow, "follow_request": misskey.NotificationReceiveFollowRequest,
	"favourite": misskey.NotificationReaction, "poll": misskey.NotificationPollEnded, "quote": misskey.NotificationQuote,
	"update": misskey.NotificationEdited, "quoted_update": misskey.NotificationQuotedEdited,
	"severed_relationships": misskey.NotificationFollowsLost, "moderation_warning": misskey.NotificationModerationWarning,
	"annual_report": misskey.NotificationYearInReview, "admin.sign_up": misskey.NotificationUserSignedUp,
	"admin.report": misskey.NotificationUserReported, "added_to_collection": misskey.NotificationCollected,
	"collection_update": misskey.NotificationCollectionEdited,
}

// causedByNobody are the types for which Mastodon names the account itself, or
// whoever has made a poll, although nobody has done anything.
var causedByNobody = []misskey.NotificationType{
	misskey.NotificationPollEnded, misskey.NotificationFollowsLost, misskey.NotificationModerationWarning, misskey.NotificationYearInReview,
}

// notification returns a notification. What cannot be understood of it is
// missing, but never the whole: it counts as unread, and would never be read.
func (r mastodonReader) notification(n mastodon.Notification) misskey.Notification {
	// Of one that mikao does not know it is empty. The name could be that of
	// another type of Misskey's.
	kind := mastodonNotificationTypes[n.Type]
	extra := &misskey.NotificationExtra{Name: storable(n.Type)}
	result := misskey.Notification{ID: n.ID, CreatedAt: n.CreatedAt, Type: kind, Extra: extra}
	if n.Account != nil && !slices.Contains(causedByNobody, kind) {
		if user, ok := r.user(*n.Account); ok {
			result.User = &user
		}
	}
	if n.Status != nil {
		if note, ok := r.note(*n.Status); ok {
			result.Note = &note
		}
		if kind == misskey.NotificationMention && n.Status.InReplyToAccountID == r.self {
			result.Type = misskey.NotificationReply
		}
	}
	switch kind {
	case misskey.NotificationReaction:
		result.Reaction = heart
	case misskey.NotificationRenote:
		if result.Note != nil {
			// Misskey has the renote here, and Mastodon the original.
			result.Note = &misskey.Note{
				ID: n.ID, CreatedAt: n.CreatedAt, RenoteID: result.Note.ID, Renote: result.Note, Extra: &misskey.NoteExtra{LeftOut: true},
			}
		}
	}
	r.explain(extra, n)
	return result
}

// explain adds what only some types have.
func (r mastodonReader) explain(extra *misskey.NotificationExtra, n mastodon.Notification) {
	switch {
	case n.Event != nil:
		extra.Subject = storable(n.Event.TargetName)
		extra.URL = r.origin.String() + "/severed_relationships"
	case n.Warning != nil:
		extra.Subject, extra.Text = storable(n.Warning.Action), n.Warning.Text
		if remoteIDPattern.MatchString(n.Warning.ID) {
			extra.URL = r.origin.String() + "/disputes/strikes/" + n.Warning.ID
		}
	case n.Report != nil:
		extra.Text = n.Report.Comment
		if n.Report.TargetAccount != nil {
			if user, ok := r.user(*n.Report.TargetAccount); ok {
				extra.Subject = "@" + UserName{user.Username, user.Host}.String()
			}
		}
		if remoteIDPattern.MatchString(n.Report.ID) {
			extra.URL = r.origin.String() + "/admin/reports/" + n.Report.ID
		}
	case n.Collection != nil:
		extra.Subject, extra.URL = storable(n.Collection.Name), mediaURL(n.Collection.URL)
	case n.Fallback != nil:
		// The server says in its own words what mikao does not know.
		extra.Text = strings.TrimSpace(richtext.Plain(richtext.Parse(n.Fallback.TitleHTML, richtext.Options{})))
	}
}
