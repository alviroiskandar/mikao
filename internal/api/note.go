package api

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/richtext"
	"mikao/internal/service"
)

// Note is a note as an account sees it. All text in it is written by
// strangers, and so is every URL.
type Note struct {
	ID        string      `json:"id"`
	CreatedAt time.Time   `json:"createdAt"`
	Author    MisskeyUser `json:"author"`
	// Hidden means that the account may not read the note. CW, Text, Files
	// and Poll are empty then.
	Hidden     bool               `json:"hidden"`
	Visibility misskey.Visibility `json:"visibility"`
	LocalOnly  bool               `json:"localOnly"`
	// Channel is the name of the channel it was posted in, or empty.
	Channel string `json:"channel"`
	// URL is the note's page on the server it comes from, or empty.
	URL string `json:"url"`
	// URI is the ActivityPub ID of the note. It is left out if the server does
	// not tell, as Misskey for its own notes.
	URI string `json:"uri,omitzero"`

	// CW is the content warning, nil without one. An empty one hides the
	// content too.
	CW   *string `json:"cw"`
	Text string  `json:"text"` // in MFM, Misskey's markup
	// Emojis has the URLs of the custom emoji in CW, Text and Poll, by
	// name.
	Emojis map[string]string `json:"emojis"`
	Files  []NoteFile        `json:"files"`
	// HasPoll can be true without a Poll: Misskey leaves out the poll of
	// a note that another one replies to.
	HasPoll bool  `json:"hasPoll"`
	Poll    *Poll `json:"poll"`

	Reply  *NoteRef `json:"reply"`  // the note it replies to
	Renote *NoteRef `json:"renote"` // the note it renotes or quotes

	RepliesCount int `json:"repliesCount"`
	RenotesCount int `json:"renotesCount"`
	// Reactions are in the order to show them in.
	Reactions []Reaction `json:"reactions"`
	// Accepts says which reactions the account can add.
	Accepts Accepts `json:"accepts"`

	// What follows is left out where it does not apply, as for all notes of
	// Misskey servers.

	// Content is Text as a tree, if the server sends its texts as HTML. Text
	// has no markup then, and neither has CW. It is left out for others, and
	// for a mere renote.
	Content []richtext.ContentNode `json:"content,omitzero"`
	// EditedAt is when the note was changed last.
	EditedAt *time.Time `json:"editedAt,omitzero"`
	// QuoteState says why a note that this one quotes is not in Renote. It is
	// left out if it is, or if this one quotes none.
	QuoteState misskey.QuoteState `json:"quoteState,omitzero"`
	// Renoted means that the account has renoted it, as far as its server
	// tells: false can also mean that it does not.
	Renoted bool `json:"renoted,omitzero"`
	// Quotable says whether the account may quote it, if its server has rules
	// for that.
	Quotable misskey.Quotable `json:"quotable,omitzero"`
	// Filtered is left out unless the note matches filters of the account.
	Filtered *Filtered `json:"filtered,omitzero"`
}

// Filtered says what the account's own filters, which it has set on its server,
// do with a note.
type Filtered struct {
	// By has the names of the filters.
	By []string `json:"by"`
	// Hidden means that they hide it for good. Nothing but ID and CreatedAt
	// means anything then. Lists leave such notes out. Otherwise it is to be covered
	// until the reader asks for it.
	Hidden bool `json:"hidden"`
}

// Accepts limits the reactions to a note.
type Accepts string

// The limits, as far as they concern users of the server that has the note.
const (
	AcceptsAll          Accepts = "all"
	AcceptsLikes        Accepts = "likes" // only a heart
	AcceptsNonSensitive Accepts = "nonSensitive"
)

// Values returns the limits as text, for the TypeScript of the pages.
func (Accepts) Values() []string {
	return []string{string(AcceptsAll), string(AcceptsLikes), string(AcceptsNonSensitive)}
}

func newAccepts(reactionAcceptance string) Accepts {
	switch reactionAcceptance {
	case "likeOnly":
		return AcceptsLikes
	case "nonSensitiveOnly", "nonSensitiveOnlyForLocalLikeOnlyForRemote":
		return AcceptsNonSensitive
	}
	return AcceptsAll // "likeOnlyForRemote" is about users of other servers.
}

// NoteRef is a note that another one refers to.
type NoteRef struct {
	ID string `json:"id"`
	// Deleted means that the note is gone. Without a Note and not
	// Deleted, it was not loaded, as Misskey sends only the ID from the
	// second level on.
	Deleted bool  `json:"deleted"`
	Note    *Note `json:"note"`
}

// MisskeyUser is a user of a Misskey server, such as the author of a note.
type MisskeyUser struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Host     string `json:"host"` // empty for users of the account's server
	Name     string `json:"name"` // empty if not set
	// AvatarURL may be empty.
	AvatarURL string `json:"avatarUrl"`
	IsBot     bool   `json:"isBot"`
	// Emojis has the URLs of the custom emoji in Name, like Note.Emojis.
	Emojis map[string]string `json:"emojis"`
}

// NoteFile is a file attached to a note.
type NoteFile struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"` // the MIME type
	Size int64  `json:"size"` // in bytes
	URL  string `json:"url"`
	// ThumbnailURL is a small still image of it, or empty.
	ThumbnailURL string `json:"thumbnailUrl"`
	Description  string `json:"description"` // empty if there is none
	Sensitive    bool   `json:"sensitive"`
	// Width and Height are in pixels, 0 if unknown.
	Width  int `json:"width"`
	Height int `json:"height"`
	// KeptUntil is when the server deletes a file that was uploaded, if no
	// note has it by then. It is left out if the file stays.
	KeptUntil *time.Time `json:"keptUntil,omitzero"`
}

// Poll is the poll of a note.
type Poll struct {
	Multiple  bool         `json:"multiple"`
	ExpiresAt *time.Time   `json:"expiresAt"` // nil if it does not end
	Choices   []PollChoice `json:"choices"`
	// VotesHidden means that the server tells the votes only at the end. They
	// are 0 until then.
	VotesHidden bool `json:"votesHidden,omitzero"`
	// Voters is how many users have voted, if the server tells. With Multiple, that can be fewer than there are votes.
	Voters *int `json:"voters,omitzero"`
	// Closed means that the account cannot vote, or not any more. It is left
	// out where the server does not tell.
	Closed bool `json:"closed,omitzero"`
}

// PollChoice is an answer to choose in a poll.
type PollChoice struct {
	Text  string `json:"text"`
	Votes int    `json:"votes"`
	Mine  bool   `json:"mine"` // the account chose it
}

// Reaction is how often a note got one kind of reaction.
type Reaction struct {
	// Reaction is an emoji, or a custom one as ":name@host:" with the
	// host "." for the account's server.
	Reaction string `json:"reaction"`
	URL      string `json:"url"` // of a custom emoji, or empty
	Count    int    `json:"count"`
	Mine     bool   `json:"mine"` // the account reacted with it
	// Usable means that the account can react with the same emoji, or with
	// the one at OwnURL.
	Usable bool `json:"usable"`
	// OwnURL is of the custom emoji of the account's server that has the same
	// name as this one of another server, if the account can use it.
	OwnURL string `json:"ownUrl,omitzero"`
}

// NewNote presents a note that internal/service returned. This is the
// only place that turns Misskey's notes into what pages and programs get.
// The service has filled in what only the account's server knows, such as
// the URLs of its emoji.
func NewNote(n misskey.Note) Note { return newNote(n, 0) }

// Misskey sends the original of a renote with all details, and also the
// original's own original. Of what other notes inside a note refer to, it
// sends only the ids.
const detailedRenotes = 2

// maxNested limits the notes inside a note. Misskey sends fewer.
const maxNested = 4

// newNote presents a note that is so many renotes away from the one that
// was asked for, or detailedRenotes+1 if Misskey sends it without details.
func newNote(n misskey.Note, depth int) Note {
	extra := misskey.NoteExtra{}
	if n.Extra != nil {
		extra = *n.Extra
	}
	if extra.FilteredOut {
		return Note{
			ID: n.ID, CreatedAt: n.CreatedAt.UTC(), Author: NewMisskeyUser(misskey.User{}), Visibility: misskey.VisibilitySpecified,
			Emojis: map[string]string{}, Files: []NoteFile{}, Reactions: []Reaction{}, Accepts: AcceptsLikes,
			Content: []richtext.ContentNode{}, Filtered: &Filtered{By: notNull(extra.Filters), Hidden: true},
		}
	}
	detailed := depth <= detailedRenotes && !extra.LeftOut
	result := Note{
		ID:           n.ID,
		CreatedAt:    n.CreatedAt.UTC(),
		Author:       NewMisskeyUser(n.User),
		Hidden:       n.IsHidden,
		Visibility:   n.Visibility,
		LocalOnly:    n.LocalOnly,
		URL:          cmp.Or(n.URL, n.URI),
		URI:          n.URI,
		Emojis:       notNullMap(n.Emojis),
		Files:        []NoteFile{},
		Reply:        newNoteRef(n.ReplyID, n.Reply, detailed, max(depth, detailedRenotes)+1),
		Renote:       newNoteRef(n.RenoteID, n.Renote, detailed, depth+1),
		RepliesCount: max(n.RepliesCount, 0),
		RenotesCount: max(n.RenoteCount, 0),
		Reactions:    newReactions(n),
		Accepts:      newAccepts(n.ReactionAcceptance),
		Content:      extra.Content,
		EditedAt:     optionalTime(extra.EditedAt),
		QuoteState:   extra.QuoteState,
		Renoted:      extra.Renoted,
		Quotable:     extra.Quotable,
	}
	if len(extra.Filters) > 0 {
		result.Filtered = &Filtered{By: extra.Filters}
	}
	if !slices.Contains(misskey.VisibilityPublic.Values(), string(n.Visibility)) {
		// Whatever it is, it may not be for everybody.
		result.Visibility = misskey.VisibilitySpecified
	}
	if n.Channel != nil {
		result.Channel = n.Channel.Name
	}
	if n.IsHidden {
		return result
	}
	result.CW = n.Warning()
	if n.Text != nil {
		result.Text = *n.Text
	}
	for _, f := range n.Files {
		result.Files = append(result.Files, NewNoteFile(f))
	}
	result.HasPoll = n.HasPoll || n.Poll != nil
	if n.Poll != nil {
		result.Poll = &Poll{
			Multiple: n.Poll.Multiple, ExpiresAt: optionalTime(n.Poll.ExpiresAt), Choices: []PollChoice{},
			VotesHidden: extra.VotesHidden, Closed: extra.VoteClosed,
		}
		if extra.Voters != nil {
			voters := max(*extra.Voters, 0)
			result.Poll.Voters = &voters
		}
		for _, c := range n.Poll.Choices {
			result.Poll.Choices = append(result.Poll.Choices, PollChoice{c.Text, max(c.Votes, 0), c.IsVoted})
		}
	}
	return result
}

// NewNoteFile presents a file, attached to a note or uploaded for one.
func NewNoteFile(f misskey.DriveFile) NoteFile {
	return NoteFile{
		ID: f.ID, Name: f.Name, Type: f.Type, Size: max(f.Size, 0), URL: f.URL,
		ThumbnailURL: f.ThumbnailURL, Description: f.Comment, Sensitive: f.Sensitive,
		Width: pixels(f.Properties.Width), Height: pixels(f.Properties.Height), KeptUntil: optionalTime(f.KeptUntil),
	}
}

// newNoteRef presents the note that another one refers to by id. Only if
// Misskey sent the other one with details does a missing note mean that
// it is gone.
func newNoteRef(id string, n *misskey.Note, detailed bool, depth int) *NoteRef {
	switch {
	case id == "" && n == nil:
		return nil
	case n == nil:
		return &NoteRef{ID: id, Deleted: detailed}
	case depth > maxNested:
		return &NoteRef{ID: n.ID}
	}
	note := newNote(*n, depth)
	return &NoteRef{ID: n.ID, Note: &note}
}

// heart is how Misskey writes a like.
const heart = "\u2764"

// newReactions puts the most frequent reactions first. Those that are
// equally frequent have a fixed order, so that they do not change places.
func newReactions(n misskey.Note) []Reaction {
	result := make([]Reaction, 0, len(n.Reactions))
	onlyLikes := newAccepts(n.ReactionAcceptance) == AcceptsLikes
	for text, count := range n.Reactions {
		if count <= 0 {
			continue
		}
		reaction := Reaction{
			Reaction: text,
			URL:      n.ReactionEmojis[strings.Trim(text, ":")],
			Count:    count,
			Mine:     text == n.MyReaction,
		}
		name, host, isCustom := strings.Cut(strings.Trim(text, ":"), "@")
		switch {
		case onlyLikes:
			reaction.Usable = text == heart
		case !isCustom:
			reaction.Usable = service.IsEmoji(text)
		default:
			var url string
			url, reaction.Usable = n.UsableEmojis[name]
			if host != "." {
				reaction.OwnURL = url
			}
		}
		result = append(result, reaction)
	}
	slices.SortFunc(result, func(a, b Reaction) int {
		return cmp.Or(cmp.Compare(b.Count, a.Count), cmp.Compare(a.Reaction, b.Reaction))
	})
	return result
}

// NotePage is a part of a list of notes, the newest first.
type NotePage struct {
	Items []Note `json:"items"`
	// Next asks for the older notes after these. It is null if there are
	// none.
	Next *string `json:"next"`
	// Newer asks for the notes before these, which are newer. It is null
	// if there is no note yet that they could follow.
	Newer *string `json:"newer"`
	// Preparing means that the server is still making the list. Asking again
	// in a minute gives more.
	Preparing bool `json:"preparing,omitzero"`
}

// NewNotePage presents a part of a list of notes.
func NewNotePage(page service.NotePage) NotePage {
	return NotePage{Items: newNotes(page.Notes), Next: optional(page.Older), Newer: optional(page.Newer), Preparing: page.Preparing}
}

// Thread is a note and what surrounds it.
type Thread struct {
	Note Note `json:"note"`
	// Ancestors are the notes it replies to, directly or not, the nearest
	// one last. If the first of them replies to a note itself, that one
	// was left out or is gone.
	Ancestors []Note  `json:"ancestors"`
	Replies   Replies `json:"replies"`
	// TooLong means that the thread is too long to be read from this server.
	// Ancestors and Replies are empty then.
	TooLong bool `json:"tooLong,omitzero"`
}

// Replies is a part of the replies to a note and its quotes, the oldest
// first.
type Replies struct {
	Items []Reply `json:"items"`
	// Next asks for those after these. It is null on the last page.
	Next *string `json:"next"`
}

// Reply is a reply to a note, or a quote of it.
type Reply struct {
	Note Note `json:"note"`
	// Replies has those to this one, or is null if they were not loaded.
	Replies *Replies `json:"replies"`
}

// NewThread presents a thread.
func NewThread(t service.Thread) Thread {
	return Thread{Note: NewNote(t.Note), Ancestors: newNotes(t.Ancestors), Replies: NewReplies(t.Replies), TooLong: t.TooLong}
}

// NewReplies presents replies.
func NewReplies(r service.Replies) Replies {
	result := Replies{Items: make([]Reply, 0, len(r.Items)), Next: optional(r.Next)}
	for _, item := range r.Items {
		reply := Reply{Note: NewNote(item.Note)}
		if item.Replies != nil {
			nested := NewReplies(*item.Replies)
			reply.Replies = &nested
		}
		result.Items = append(result.Items, reply)
	}
	return result
}

func newNotes(notes []misskey.Note) []Note {
	result := make([]Note, 0, len(notes))
	for _, n := range notes {
		result = append(result, NewNote(n))
	}
	return result
}

func optionalTime(at *time.Time) *time.Time {
	if at == nil {
		return nil
	}
	utc := at.UTC()
	return &utc
}

func optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// NewMisskeyUser presents a user of a Misskey server.
func NewMisskeyUser(u misskey.User) MisskeyUser {
	return MisskeyUser{
		ID: u.ID, Username: u.Username, Host: u.Host, Name: u.Name,
		AvatarURL: u.AvatarURL, IsBot: u.IsBot, Emojis: notNullMap(u.Emojis),
	}
}

func notNullMap(m map[string]string) map[string]string {
	if m == nil {
		return map[string]string{}
	}
	return m
}

func pixels(n float64) int {
	if n > 0 && n < math.MaxInt32 {
		return int(math.Round(n))
	}
	return 0
}

// Hashtag is one that many use at the time.
type Hashtag struct {
	Name  string `json:"name"` // without "#"
	Users int    `json:"users"`
}

// Hashtags are the popular ones of a server.
type Hashtags struct {
	Items []Hashtag `json:"items"`
}

// NewHashtags presents the popular hashtags of a server.
func NewHashtags(tags []misskey.Hashtag) Hashtags {
	list := Hashtags{Items: make([]Hashtag, 0, len(tags))}
	for _, tag := range tags {
		list.Items = append(list.Items, Hashtag(tag))
	}
	return list
}

// UserReaction is a user who reacted to a note.
type UserReaction struct {
	// ID is that of the reaction. Some servers let a user have several.
	ID   string      `json:"id"`
	User MisskeyUser `json:"user"`
	// Reaction is as in Reaction.
	Reaction string `json:"reaction"`
}

// NewUserReaction presents a user who reacted to a note.
func NewUserReaction(r misskey.NoteReaction) UserReaction {
	return UserReaction{ID: r.ID, User: NewMisskeyUser(r.User), Reaction: r.Type}
}
