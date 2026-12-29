package service

import (
	"cmp"
	"net/url"
	"path"
	"slices"
	"strings"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
	"mikao/internal/richtext"
)

// mastodonReader turns what a Mastodon server says into the types that mikao
// has.
type mastodonReader struct {
	origin netguard.Origin
	// self is the id of the account. Its own posts are not filtered, as in
	// Mastodon's own client.
	self string
	// context is where the posts will show, as the filters of the account
	// name it: "home", "public", "thread", "account" or "notifications".
	context string
}

var mastodonVisibilities = map[mastodon.Visibility]misskey.Visibility{
	mastodon.VisibilityPublic: misskey.VisibilityPublic, mastodon.VisibilityUnlisted: misskey.VisibilityHome,
	mastodon.VisibilityPrivate: misskey.VisibilityFollowers, mastodon.VisibilityDirect: misskey.VisibilitySpecified,
}

// note returns a post, or false if its author has no proper name.
func (r mastodonReader) note(s mastodon.Status) (misskey.Note, bool) {
	author, ok := r.user(s.Account)
	if !ok {
		return misskey.Note{}, false
	}
	visibility, known := mastodonVisibilities[s.Visibility]
	if !known {
		visibility = misskey.VisibilitySpecified // It may not be for everybody.
	}
	n := misskey.Note{
		ID: s.ID, CreatedAt: s.CreatedAt, User: author, Visibility: visibility,
		URL: cmp.Or(s.URL, s.URI, r.origin.String()+"/@"+url.PathEscape(author.Username)+"/"+s.ID), URI: s.URI,
		Emojis: emojiMap(s.Emojis), RepliesCount: s.RepliesCount, RenoteCount: s.ReblogsCount, ReactionAcceptance: "likeOnly",
		Extra: &misskey.NoteExtra{EditedAt: s.EditedAt, LeftOut: true, Renoted: s.Reblogged},
	}
	if s.Reblog != nil {
		original, ok := r.note(*s.Reblog)
		n.RenoteID, n.Renote = original.ID, &original
		return n, ok
	}

	n.ReplyID = s.InReplyToID
	for _, m := range s.Mentions {
		if name, err := ParseUserName(m.Acct, r.origin.Host()); err == nil {
			n.Extra.Mentions = append(n.Extra.Mentions, misskey.User{ID: m.ID, Username: name.Username, Host: name.Host})
		}
	}
	n.Extra.Quotable = quotableOf(s.QuoteApproval)
	filter := r.filter(s)
	if filter.hide {
		return hiddenNote(n, filter.titles), true
	}
	n.Extra.Filters = filter.titles

	quoted := r.quote(&n, s.Quote)
	n.Extra.Content = richtext.Parse(s.ContentHTML, r.options(s, quoted))
	text := richtext.Plain(n.Extra.Content)
	n.Text = &text
	if s.SpoilerText != "" {
		n.CW = &s.SpoilerText
	}
	for _, m := range s.Media {
		n.Files = append(n.Files, fileOf(m, s.Sensitive || filter.blur))
		n.FileIDs = append(n.FileIDs, m.ID)
	}
	if s.Poll != nil {
		r.poll(&n, *s.Poll)
	}
	if s.FavouritesCount > 0 || s.Favourited {
		n.Reactions = map[string]int{heart: max(s.FavouritesCount, 1)}
	}
	if s.Favourited {
		n.MyReaction = heart // a favourite
	}
	return n, true
}

// quotableOf says whether the account may quote a post. A server without quotes
// says nothing of it.
func quotableOf(q *mastodon.QuoteApproval) misskey.Quotable {
	if q == nil {
		return misskey.QuotableNo
	}
	switch q.CurrentUser {
	case "automatic":
		return misskey.QuotableYes
	case "manual", "unknown": // The server lets one try.
		return misskey.QuotableAsks
	}
	return misskey.QuotableNo
}

// hiddenNote has nothing of a note but its place in a thread.
func hiddenNote(n misskey.Note, filters []string) misskey.Note {
	return misskey.Note{
		ID: n.ID, CreatedAt: n.CreatedAt, ReplyID: n.ReplyID,
		Extra: &misskey.NoteExtra{Content: []richtext.ContentNode{}, LeftOut: true, Filters: filters, FilteredOut: true},
	}
}

func isFilteredOut(n misskey.Note) bool { return n.Extra != nil && n.Extra.FilteredOut }

type mastodonFilter struct {
	titles     []string
	hide, blur bool
}

// filter says what the filters of the account do with a post where it will
// show. The server names all that match, wherever they are for.
func (r mastodonReader) filter(s mastodon.Status) (found mastodonFilter) {
	if s.Account.ID == r.self {
		return found
	}
	for _, result := range s.Filtered {
		f := result.Filter
		if !slices.Contains(f.Context, r.context) {
			continue
		}
		if f.Action == "blur" {
			found.blur = true
			continue
		}
		// What mikao does not know at least gets a warning.
		found.hide = found.hide || f.Action == "hide"
		found.titles = append(found.titles, storable(f.Title))
	}
	return found
}

// quote adds what a post quotes, and reports whether that shows. Only if its
// author has agreed does anything of it leave this function.
func (r mastodonReader) quote(n *misskey.Note, q *mastodon.Quote) bool {
	if q == nil {
		return false
	}
	switch q.State {
	case "accepted":
		if q.Status != nil {
			if quoted, ok := r.note(*q.Status); ok {
				n.RenoteID, n.Renote = quoted.ID, &quoted
				return true
			}
		} else if remoteIDPattern.MatchString(q.StatusID) {
			// In a post that is quoted itself.
			n.RenoteID = q.StatusID
			return true
		}
		n.Extra.QuoteState = misskey.QuoteUnavailable
	case "pending":
		n.Extra.QuoteState = misskey.QuotePending
	case "rejected", "revoked":
		n.Extra.QuoteState = misskey.QuoteRefused
	case "deleted":
		n.Extra.QuoteState = misskey.QuoteDeleted
	case "muted_account", "blocked_account", "blocked_domain":
		n.Extra.QuoteState = misskey.QuoteMuted
	default:
		n.Extra.QuoteState = misskey.QuoteUnavailable
	}
	return false
}

func (r mastodonReader) options(s mastodon.Status, quoted bool) richtext.Options {
	o := richtext.Options{Mentions: map[string]richtext.User{}, Quotes: quoted}
	for _, m := range s.Mentions {
		if name, err := ParseUserName(m.Acct, r.origin.Host()); err == nil {
			o.Mentions[m.URL] = richtext.User{ID: m.ID, Username: name.Username, Host: name.Host}
		}
	}
	for _, tag := range s.Tags {
		o.Tags = append(o.Tags, tag.Name)
	}
	return o
}

func (r mastodonReader) poll(n *misskey.Note, p mastodon.Poll) {
	n.HasPoll = true
	n.Poll = &misskey.Poll{Multiple: p.Multiple, ExpiresAt: p.ExpiresAt}
	// One has always voted in one's own, says the server.
	n.Extra.Voters, n.Extra.VoteClosed = p.VotersCount, p.Voted || p.Expired
	for i, option := range p.Options {
		choice := misskey.PollChoice{Text: option.Title, IsVoted: slices.Contains(p.OwnVotes, i)}
		if option.VotesCount == nil {
			n.Extra.VotesHidden = true
		} else {
			choice.Votes = *option.VotesCount
		}
		n.Poll.Choices = append(n.Poll.Choices, choice)
	}
}

// fileOf returns an attached file. Mastodon tells neither its name nor its
// size, and of its type only the sort.
func fileOf(m mastodon.Media, sensitive bool) misskey.DriveFile {
	f := misskey.DriveFile{
		ID: m.ID, URL: m.URL, ThumbnailURL: m.PreviewURL, Comment: m.Description, Sensitive: sensitive, Blurhash: m.Blurhash,
	}
	f.Properties.Width, f.Properties.Height = m.Meta.Original.Width, m.Meta.Original.Height
	sort := map[mastodon.MediaType]string{
		mastodon.MediaImage: "image", mastodon.MediaGIF: "video", mastodon.MediaVideo: "video", mastodon.MediaAudio: "audio",
	}[m.Type]
	if m.URL == "" || sort == "" {
		// The server has no copy. Whoever wants the file goes to another one,
		// so nothing of it may load by itself.
		f.URL, f.ThumbnailURL, sort = cmp.Or(m.URL, m.RemoteURL), "", ""
	}
	if u, err := url.Parse(f.URL); err == nil && u.Path != "" {
		f.Name = path.Base(u.Path)
	}
	switch byName := fileTypes[strings.ToLower(path.Ext(f.Name))]; {
	case sort == "":
		f.Type = "application/octet-stream"
	case strings.HasPrefix(byName, sort+"/"):
		f.Type = byName
	default:
		f.Type = sort + "/*"
	}
	return f
}

// fileTypes has the types of files that Mastodon keeps, by how it names them.
var fileTypes = map[string]string{
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif", ".webp": "image/webp", ".avif": "image/avif",
	".mp4": "video/mp4", ".webm": "video/webm", ".mp3": "audio/mpeg", ".ogg": "audio/ogg", ".flac": "audio/flac", ".wav": "audio/wav",
}

func emojiMap(emojis []mastodon.Emoji) map[string]string {
	urls := make(map[string]string, len(emojis))
	for _, e := range emojis {
		urls[e.Shortcode] = e.URL
	}
	return urls
}

// user returns a user, or false if the server gives them a name that is none.
// The name is that of Acct alone: Username could be another one.
func (r mastodonReader) user(a mastodon.Account) (misskey.User, bool) {
	name, err := ParseUserName(a.Acct, r.origin.Host())
	if err != nil {
		return misskey.User{}, false
	}
	return misskey.User{
		ID: a.ID, Username: name.Username, Host: name.Host, Name: a.DisplayName, AvatarURL: a.Avatar, IsBot: a.Bot, Emojis: emojiMap(a.Emojis),
	}, true
}

// detail returns a profile. relation is nil if it is not known, or if the
// user is the account itself.
func (r mastodonReader) detail(a mastodon.Account, relation *mastodon.Relationship) (misskey.UserDetail, bool) {
	user, ok := r.user(a)
	if !ok {
		return misskey.UserDetail{}, false
	}
	d := misskey.UserDetail{
		User: user, URL: a.URL, URI: a.URI, BannerURL: a.Header, IsLocked: a.Locked, IsSuspended: a.Suspended,
		NotesCount: a.StatusesCount, FollowersCount: a.FollowersCount, FollowingCount: a.FollowingCount,
		Extra: &misskey.UserExtra{Description: richtext.Parse(a.NoteHTML, richtext.Options{})},
	}
	d.Description = richtext.Plain(d.Extra.Description)
	if user.Host == "" {
		// Of others it is what their server says, and not since when this one
		// knows them.
		d.CreatedAt = a.CreatedAt
	}
	for _, f := range a.Fields {
		value := richtext.Parse(f.ValueHTML, richtext.Options{})
		d.Fields = append(d.Fields, misskey.ProfileField{Name: f.Name, Value: richtext.Plain(value)})
		d.Extra.Fields = append(d.Extra.Fields, misskey.FieldExtra{Value: value, VerifiedAt: f.VerifiedAt})
	}
	if a.HideCollections {
		d.FollowersVisibility, d.FollowingVisibility = "private", "private"
	}
	if a.Moved != nil {
		d.MovedTo = a.Moved.ID
	}
	if relation != nil {
		d.IsFollowing = &relation.Following
		d.HasPendingRequestFromMe, d.HasPendingRequestToMe = relation.Requested, relation.RequestedBy
		d.IsFollowed, d.IsBlocking, d.IsBlocked, d.IsMuted = relation.FollowedBy, relation.Blocking, relation.BlockedBy, relation.Muting
		d.Extra.ServerBlocked = relation.DomainBlocking
	}
	return d, true
}
