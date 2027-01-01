package service

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

const (
	// mastodonNotes and mastodonUsers are how many Mastodon gives at once.
	mastodonNotes = 40
	mastodonUsers = 80
	// repliedWait limits how long a page waits for the posts that others reply
	// to.
	repliedWait = 5 * time.Second
)

// mastodonServer is a remoteServer that runs Mastodon. What changes notes is in
// mastodon_writes.go.
type mastodonServer struct {
	mastodonKey
	origin netguard.Origin
	self   string // the id of the account
	// instance describes the server, mostly from the cache; see
	// misskeyServer.details.
	instance func(context.Context) (mastodon.Instance, error)
	// confirm is StreamTimes.Confirm.
	confirm time.Duration
}

func (m mastodonServer) reader(where string) mastodonReader {
	return mastodonReader{origin: m.origin, self: m.self, context: where}
}

// SendsEmojis is true: each post and user has the URLs of all its emoji.
func (mastodonServer) SendsEmojis() bool { return true }

func (m mastodonServer) HomeTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return m.notes(ctx, "home", p, m.client.HomeTimeline)
}

func (m mastodonServer) LocalTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return m.publicTimeline(ctx, true, p)
}

func (m mastodonServer) GlobalTimeline(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return m.publicTimeline(ctx, false, p)
}

// SocialTimeline does not exist there.
func (mastodonServer) SocialTimeline(context.Context, misskey.Paging) (misskey.Page[misskey.Note], error) {
	return misskey.Page[misskey.Note]{}, ErrNoTimeline
}

func (m mastodonServer) publicTimeline(ctx context.Context, local bool, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	page, err := m.notes(ctx, "public", p, func(ctx context.Context, p mastodon.Paging) (mastodon.Page[mastodon.Status], error) {
		return m.client.PublicTimeline(ctx, local, p)
	})
	if err != nil || !isEmptyList(page, p) {
		return page, err
	}
	feeds := m.feeds(ctx).LiveFeeds
	if feeds.Local == mastodon.FeedDisabled && (local || feeds.Remote == mastodon.FeedDisabled) {
		return page, feedOff("GET /api/v1/timelines/public")
	}
	return page, nil
}

// HashtagNotes has the filters of the public timelines, as in Mastodon.
func (m mastodonServer) HashtagNotes(ctx context.Context, tag string, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	page, err := m.notes(ctx, "public", p, func(ctx context.Context, p mastodon.Paging) (mastodon.Page[mastodon.Status], error) {
		return m.client.TagTimeline(ctx, tag, p)
	})
	if err != nil || !isEmptyList(page, p) {
		return page, err
	}
	feeds := m.feeds(ctx).HashtagFeeds
	if feeds.Local == mastodon.FeedDisabled && feeds.Remote == mastodon.FeedDisabled {
		return page, feedOff("GET /api/v1/timelines/tag/:tag")
	}
	return page, nil
}

// isEmptyList reports whether an answer says that a whole list is empty.
func isEmptyList(page misskey.Page[misskey.Note], p misskey.Paging) bool {
	return page.Last == "" && page.Dropped == 0 && p.UntilID == "" && p.SinceID == ""
}

// feeds says which timelines are turned off, if the server tells. Nothing else
// tells one of them from an empty one. Some roles can read it all the same.
func (m mastodonServer) feeds(ctx context.Context) (access struct{ LiveFeeds, HashtagFeeds mastodon.Feeds }) {
	limited, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	if about, err := m.instance(limited); err == nil {
		access.LiveFeeds = about.Configuration.TimelinesAccess.LiveFeeds
		access.HashtagFeeds = about.Configuration.TimelinesAccess.HashtagFeeds
	}
	return access
}

func feedOff(endpoint string) error {
	return &misskey.Error{Endpoint: endpoint, Kind: misskey.ErrRefused, Code: timelineOff[0]}
}

func (m mastodonServer) UserNotes(ctx context.Context, id string, withReplies bool, p misskey.Paging) (misskey.Page[misskey.Note], error) {
	return m.notes(ctx, "account", p, func(ctx context.Context, p mastodon.Paging) (mastodon.Page[mastodon.Status], error) {
		return m.client.AccountStatuses(ctx, id, withReplies, p)
	})
}

// notes reads a part of a list of posts, and with another call the posts that
// they reply to. Those that a filter hides are left out.
func (m mastodonServer) notes(ctx context.Context, where string, p misskey.Paging, ask func(context.Context, mastodon.Paging) (mastodon.Page[mastodon.Status], error)) (misskey.Page[misskey.Note], error) {
	found, err := ask(ctx, mastodon.Paging{Before: p.UntilID, After: p.SinceID, Limit: min(p.Limit, mastodonNotes)})
	if err != nil {
		return misskey.Page[misskey.Note]{}, fromMastodon(err)
	}
	page := misskey.Page[misskey.Note]{Dropped: found.Dropped, Preparing: found.Preparing}
	// The list goes on after what is left out below.
	if n := len(found.Items); n > 0 && p.SinceID != "" {
		page.Last = cmp.Or(found.Newer, found.Items[0].ID)
	} else if n > 0 {
		page.Last = cmp.Or(found.Older, found.Items[n-1].ID)
	} else if p.SinceID == "" {
		page.Last = found.Older
	} else {
		page.Last = found.Newer
	}
	reader := m.reader(where)
	for _, s := range found.Items {
		n, ok := reader.note(s)
		switch {
		case !ok:
			page.Dropped++
		case isFilteredOut(n) || n.Renote != nil && s.Reblog != nil && isFilteredOut(*n.Renote):
		default:
			page.Items = append(page.Items, n)
		}
	}
	shown := make([]*misskey.Note, len(page.Items))
	for i := range page.Items {
		shown[i] = &page.Items[i]
	}
	if err := m.addReplied(ctx, reader, shown); err != nil {
		return misskey.Page[misskey.Note]{}, err
	}
	if p.SinceID != "" {
		slices.Reverse(page.Items) // Misskey begins with the oldest here.
	}
	return page, nil
}

// addReplied adds the posts to which others reply, of which Mastodon tells
// only the ids. It asks for as many as one call gives. The others, and those
// that the account may not see, stay links. Its only error is that the token
// was refused.
func (m mastodonServer) addReplied(ctx context.Context, reader mastodonReader, notes []*misskey.Note) error {
	waiting := map[string][]*misskey.Note{}
	var ids []string
	for _, n := range notes {
		if n.IsPureRenote() && n.Renote != nil {
			n = n.Renote
		}
		if n.ReplyID == "" || isFilteredOut(*n) {
			continue
		}
		if waiting[n.ReplyID] == nil {
			ids = append(ids, n.ReplyID)
		}
		waiting[n.ReplyID] = append(waiting[n.ReplyID], n)
	}
	ctx, cancel := context.WithTimeout(ctx, repliedWait)
	defer cancel()
	found, err := m.client.Statuses(ctx, ids[:min(len(ids), mastodon.MaxStatuses)])
	if errors.Is(err, mastodon.ErrTokenRefused) {
		return fromMastodon(err)
	}
	for _, s := range found {
		if replied, ok := reader.note(s); ok && s.Reblog == nil {
			for _, n := range waiting[s.ID] {
				n.Reply = &replied
			}
		}
	}
	return nil
}

// Note returns a post that somebody has asked for by its id. A filter does not
// hide it, but covers it.
func (m mastodonServer) Note(ctx context.Context, id string) (misskey.Note, error) {
	s, err := m.client.Status(ctx, id)
	if err != nil {
		return misskey.Note{}, fromMastodon(err)
	}
	n, ok := m.asked(s)
	if !ok {
		return misskey.Note{}, errStrangeUser
	}
	return n, nil
}

// asked returns a post that was asked for by its id, or false if its author has
// no proper name.
func (m mastodonServer) asked(s mastodon.Status) (misskey.Note, bool) {
	for i := range s.Filtered {
		if f := &s.Filtered[i].Filter; f.Action == "hide" {
			f.Action = "warn"
		}
	}
	return m.reader("thread").note(s)
}

// errStrangeUser is an ErrNotMisskey, which does not speak of Misskey.
var errStrangeUser error = strangeUserError{}

type strangeUserError struct{}

func (strangeUserError) Error() string { return "the server describes a user in an unknown way" }
func (strangeUserError) Unwrap() error { return misskey.ErrNotMisskey }

// Thread makes two calls to the server. If the thread is too long to be read
// at once, which is the only way there is, there is only the post.
func (m mastodonServer) Thread(ctx context.Context, noteID, after string) (Thread, error) {
	var t Thread
	var around mastodon.Context
	var noteErr, aroundErr error
	var reading sync.WaitGroup
	reading.Go(func() { t.Note, noteErr = m.Note(ctx, noteID) })
	reading.Go(func() { around, aroundErr = m.client.Context(ctx, noteID) })
	reading.Wait()
	switch {
	case noteErr != nil:
		return Thread{}, noteErr
	case errors.Is(aroundErr, netguard.ErrTooLarge):
		t.Replies.Items, t.TooLong = []Reply{}, true
		return t, nil
	case aroundErr != nil:
		return Thread{}, fromMastodon(aroundErr)
	}
	reader := m.reader("thread")
	for _, s := range around.Ancestors[max(len(around.Ancestors)-maxAncestors, 0):] {
		if n, ok := reader.note(s); ok {
			t.Ancestors = append(t.Ancestors, n)
		}
	}
	t.Ancestors = distinct(t.Ancestors)
	replies := reader.replies(noteID, around.Descendants)
	t.Note.RepliesCount = max(t.Note.RepliesCount, len(replies[noteID]))
	t.Replies = replies.after(noteID, after, maxReplies)
	replies.nest(t.Replies.Items)
	return t, nil
}

// Replies makes one call to the server.
func (m mastodonServer) Replies(ctx context.Context, noteID, after string) (Replies, error) {
	around, err := m.client.Context(ctx, noteID)
	if err != nil {
		return Replies{}, fromMastodon(err)
	}
	replies := m.reader("thread").replies(noteID, around.Descendants)
	return replies.after(noteID, after, maxReplies), nil
}

// mastodonReplies has the replies to each post of a thread, by its id, the
// oldest first.
type mastodonReplies map[string][]misskey.Note

// replies sorts what is below a post. A reply to a post that the account does
// not see stands below the first post itself, rather than nowhere. One that a
// filter hides stays only if somebody has replied to it.
func (r mastodonReader) replies(top string, below []mastodon.Status) mastodonReplies {
	var notes []misskey.Note
	for _, s := range below {
		if n, ok := r.note(s); ok && s.ID != top {
			notes = append(notes, n)
		}
	}
	notes = distinct(notes)
	slices.SortFunc(notes, func(a, b misskey.Note) int { return compareIDs(a.ID, b.ID) })
	known := map[string]bool{top: true}
	for _, n := range notes {
		known[n.ID] = true
	}
	all := mastodonReplies{}
	for _, n := range notes {
		to := n.ReplyID
		if !known[to] {
			to = top
		}
		all[to] = append(all[to], n)
	}
	all.prune(top)
	return all
}

// prune leaves out hidden posts below the one with an id that have no replies
// left themselves, and corrects the numbers of replies: the server does not
// always count those of other servers.
func (all mastodonReplies) prune(id string) {
	all[id] = slices.DeleteFunc(all[id], func(n misskey.Note) bool {
		all.prune(n.ID)
		return isFilteredOut(n) && len(all[n.ID]) == 0
	})
	for i := range all[id] {
		n := &all[id][i]
		n.RepliesCount = max(n.RepliesCount, len(all[n.ID]))
	}
}

// after returns up to limit replies to a post after the one with an id, or the
// first ones. That one need not exist any more.
func (all mastodonReplies) after(to, id string, limit int) Replies {
	list := all[to]
	if id != "" {
		list = slices.DeleteFunc(slices.Clone(list), func(n misskey.Note) bool { return compareIDs(n.ID, id) <= 0 })
	}
	result := Replies{Items: []Reply{}}
	if len(list) > limit {
		list = list[:limit]
		result.Next = list[limit-1].ID
	}
	for _, n := range list {
		reply := Reply{Note: n}
		if len(all[n.ID]) == 0 {
			reply.Replies = &Replies{Items: []Reply{}}
		}
		result.Items = append(result.Items, reply)
	}
	return result
}

// nest adds the first replies to the first replies, as many as a page shows of
// other threads. They cost no call, but time to render.
func (all mastodonReplies) nest(items []Reply) {
	left := maxNestedThreads
	for i := range items {
		if items[i].Replies != nil || left == 0 {
			continue
		}
		left--
		nested := all.after(items[i].Note.ID, "", maxNestedReplies)
		items[i].Replies = &nested
	}
}

// laterID returns the later one of two ids of notes or of notifications.
// Those of Misskey are in the order of the alphabet.
func laterID(a, b string) string {
	if isNumber(a) && isNumber(b) && compareIDs(a, b) > 0 {
		return a
	} else if isNumber(a) && isNumber(b) {
		return b
	}
	return max(a, b)
}

func isNumber(id string) bool { return strings.Trim(id, "0123456789") == "" }

// compareIDs compares ids of Mastodon, which are numbers.
func compareIDs(a, b string) int { return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b)) }

// UserByID makes two calls to the server.
func (m mastodonServer) UserByID(ctx context.Context, id string) (misskey.UserDetail, error) {
	a, err := m.client.Account(ctx, id)
	if err != nil {
		return misskey.UserDetail{}, fromMastodon(err)
	}
	return m.profile(ctx, a)
}

// PopularHashtags counts the users of two days, as Mastodon's own page does.
func (m mastodonServer) PopularHashtags(ctx context.Context) ([]misskey.Hashtag, error) {
	tags, err := m.client.PopularTags(ctx, maxHashtags)
	if err != nil {
		return nil, fromMastodon(err)
	}
	list := make([]misskey.Hashtag, 0, len(tags))
	for _, tag := range tags {
		list = append(list, misskey.Hashtag{Name: tag.Name, Users: tag.Users()})
	}
	return list, nil
}

// SearchUsers leaves out those whose host does not fit. The server takes the
// words also for a part of what users call themselves.
func (m mastodonServer) SearchUsers(ctx context.Context, username, host string, limit int) ([]misskey.User, error) {
	text := "@" + username
	if host != "" && host != "." {
		text += "@" + host
	}
	accounts, err := m.client.SearchAccounts(ctx, text, limit)
	if err != nil {
		return nil, fromMastodon(err)
	}
	users := make([]misskey.User, 0, len(accounts))
	for _, account := range accounts {
		user, ok := m.reader("").user(account)
		if !ok {
			continue
		}
		if host == "." && user.Host != "" || host != "." && !strings.HasPrefix(strings.ToLower(user.Host), host) {
			continue
		}
		users = append(users, user)
	}
	return users, nil
}

// Photos leaves out users who do not exist any more.
func (m mastodonServer) Photos(ctx context.Context, ids []string) (map[string]string, error) {
	users, err := m.client.Accounts(ctx, ids)
	if err != nil {
		return nil, fromMastodon(err)
	}
	photos := map[string]string{}
	for _, user := range users {
		if url := mediaURL(user.Avatar); url != "" {
			photos[user.ID] = url
		}
	}
	return photos, nil
}

// UserByName makes two calls to the server, and another one if it does not know
// a user of another server yet.
func (m mastodonServer) UserByName(ctx context.Context, username, host string) (misskey.UserDetail, error) {
	acct := UserName{username, host}.String()
	a, err := m.client.LookupAccount(ctx, acct)
	if host != "" && errors.Is(err, mastodon.ErrNotFound) {
		a, err = m.client.ResolveAccount(ctx, acct)
		if errors.Is(err, mastodon.ErrNotFound) {
			return misskey.UserDetail{}, withCode(fromMastodon(err), "FAILED_TO_RESOLVE_REMOTE_USER")
		}
	}
	if err != nil {
		return misskey.UserDetail{}, fromMastodon(err)
	}
	return m.profile(ctx, a)
}

// profile adds how the account and a user stand, and by which name others know
// a user of the server.
func (m mastodonServer) profile(ctx context.Context, a mastodon.Account) (misskey.UserDetail, error) {
	var relation *mastodon.Relationship
	if a.ID != m.self {
		found, err := m.client.Relationships(ctx, []string{a.ID})
		if err != nil {
			return misskey.UserDetail{}, fromMastodon(err)
		}
		relation = relationTo(a.ID, found)
	}
	d, ok := m.reader("account").detail(a, relation)
	if !ok {
		return misskey.UserDetail{}, errStrangeUser
	}
	if d.Host == "" {
		d.Extra.Address = m.addressOf(ctx, d.Username)
	}
	return d, nil
}

// addressOf returns the name of a user of the server on other ones, if it has
// another host than the server's pages. That is only what the server says.
func (m mastodonServer) addressOf(ctx context.Context, username string) string {
	ctx, cancel := context.WithTimeout(ctx, detailsWait)
	defer cancel()
	about, err := m.instance(ctx)
	if err != nil {
		return ""
	}
	host, err := netguard.NormalizeHost(about.AccountDomain)
	if err != nil || host == m.origin.Host() {
		return ""
	}
	return username + "@" + host
}

func relationTo(id string, all []mastodon.Relationship) *mastodon.Relationship {
	i := slices.IndexFunc(all, func(r mastodon.Relationship) bool { return r.ID == id })
	if i < 0 {
		return nil
	}
	return &all[i]
}

// Followers makes two calls to the server.
func (m mastodonServer) Followers(ctx context.Context, id string, p misskey.Paging) (misskey.Page[misskey.Following], error) {
	return m.follows(ctx, id, p, m.client.Followers, func(u *misskey.UserDetail) misskey.Following {
		return misskey.Following{ID: u.ID, Follower: u}
	})
}

// Following makes two calls to the server.
func (m mastodonServer) Following(ctx context.Context, id string, p misskey.Paging) (misskey.Page[misskey.Following], error) {
	return m.follows(ctx, id, p, m.client.Following, func(u *misskey.UserDetail) misskey.Following {
		return misskey.Following{ID: u.ID, Followee: u}
	})
}

func (m mastodonServer) follows(
	ctx context.Context, id string, p misskey.Paging,
	ask func(ctx context.Context, id, before string, limit int) (mastodon.Page[mastodon.Account], error),
	entry func(*misskey.UserDetail) misskey.Following,
) (misskey.Page[misskey.Following], error) {
	none := misskey.Page[misskey.Following]{}
	found, err := ask(ctx, id, p.UntilID, min(p.Limit, mastodonUsers))
	if err != nil {
		return none, fromMastodon(err)
	}
	if len(found.Items)+found.Dropped == 0 && p.UntilID == "" && id != m.self {
		// A list that a user hides looks like an empty one.
		of, err := m.client.Account(ctx, id)
		if err != nil {
			return none, fromMastodon(err)
		}
		if of.HideCollections {
			return none, &misskey.Error{Endpoint: "GET /api/v1/accounts/:id", Kind: misskey.ErrRefused, Code: "FORBIDDEN"}
		}
	}
	var ids []string
	for _, a := range found.Items {
		if a.ID != m.self {
			ids = append(ids, a.ID)
		}
	}
	relations, err := m.client.Relationships(ctx, ids)
	if errors.Is(err, mastodon.ErrTokenRefused) {
		return none, fromMastodon(err)
	}
	// The cursors are no ids, and only the server knows whether it goes on.
	page := misskey.Page[misskey.Following]{Last: found.Older, More: found.Older != "", Dropped: found.Dropped}
	for _, a := range found.Items {
		d, ok := m.reader("account").detail(a, relationTo(a.ID, relations))
		if !ok {
			page.Dropped++
			continue
		}
		page.Items = append(page.Items, entry(&d))
	}
	return page, nil
}

// withCode gives an error the code that Misskey has for the same.
func withCode(err error, code string) error {
	var e *misskey.Error
	if errors.As(err, &e) {
		e.Code = code
	}
	return err
}
