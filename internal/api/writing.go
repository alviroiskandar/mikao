package api

import (
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// Posted is a note that was posted.
type Posted struct {
	// Account is <user>@<host> of the one that posted it.
	Account string `json:"account"`
	ID      string `json:"id"`
	// Note is null if the server did not describe it. It exists all the
	// same.
	Note *Note `json:"note"`
	// Warning says for people what the server has changed about who can see
	// the note, or is empty.
	Warning string `json:"warning"`
}

// NewPosted presents a note that was posted with a connection.
func NewPosted(c service.Connection, p service.Posted) Posted {
	return Posted{Account: c.Address(), ID: p.ID, Note: optionalNote(p.Note), Warning: p.Warning}
}

// ChangedNote is a note after a reaction or a vote.
type ChangedNote struct {
	Account string `json:"account"`
	// Note is null if it could not be read afterwards. What was asked for
	// is done all the same.
	Note *Note `json:"note"`
}

// NewChangedNote presents a note that was changed with a connection.
func NewChangedNote(c service.Connection, n *misskey.Note) ChangedNote {
	return ChangedNote{Account: c.Address(), Note: optionalNote(n)}
}

func optionalNote(n *misskey.Note) *Note {
	if n == nil {
		return nil
	}
	note := NewNote(*n)
	return &note
}

// Composer is what one has to know to write a note.
type Composer struct {
	// TextLimit is how many characters the text may have, or 0 if that is
	// not known.
	TextLimit int `json:"textLimit"`
	// CWLimit is how many characters the content warning may have.
	CWLimit int `json:"cwLimit"`
	// FileLimit is how many bytes a file may have.
	FileLimit int64 `json:"fileLimit"`
	// ImageLimit is how many bytes a picture may have if that is less, or 0.
	ImageLimit int64 `json:"imageLimit"`
	// URLLength is what an address counts in the text, or 0 if that is as much
	// as it is long. If it is not 0, the server counts as Mastodon does: see
	// docs/api/writing.md.
	URLLength int `json:"urlLength"`
	// MaxFiles is how many files a note may have, and DescriptionLimit how
	// many characters the description of each.
	MaxFiles         int `json:"maxFiles"`
	DescriptionLimit int `json:"descriptionLimit"`
	// MaxChoices is how many choices a poll may have, and ChoiceLimit how
	// many characters each.
	MaxChoices  int `json:"maxChoices"`
	ChoiceLimit int `json:"choiceLimit"`
	// PollsEnd means that a poll must have an end. MinOpenFor and MaxOpenFor
	// are how many seconds it is open at least and at most, or 0.
	PollsEnd   bool `json:"pollsEnd"`
	MinOpenFor int  `json:"minOpenFor"`
	MaxOpenFor int  `json:"maxOpenFor"`
	// LocalNotes says whether the server can keep a note to itself.
	LocalNotes service.LocalNotes `json:"localNotes"`
	// Visibility is the one to begin with. It is what the account has set on
	// its server, or narrower if Target asks for that.
	Visibility misskey.Visibility `json:"visibility"`
	// Sensitive and Language are what the account has set for new notes.
	// Language is empty where notes have none.
	Sensitive bool   `json:"sensitive"`
	Language  string `json:"language"`
	// Target is the note to reply to or to quote, or null.
	Target *Target `json:"target"`
}

// Target is a note to reply to or to quote.
type Target struct {
	Note  Note `json:"note"`
	Quote bool `json:"quote"`
	// Visibilities are the possible ones, the widest first.
	Visibilities []misskey.Visibility `json:"visibilities"`
	// LocalOnly means that it does not leave the server in any case. A reply
	// to a note in a channel is in the channel then, and only then.
	LocalOnly bool `json:"localOnly"`
	// Recipients are those who get a reply that is a direct note. On servers
	// where only names tell somebody of a note, they are those to name in any
	// reply, and the author whom a direct quote has to go to.
	Recipients []MisskeyUser `json:"recipients"`
	// Omitted counts further ones who do not get it by themselves.
	Omitted int `json:"omitted"`
}

// NewComposer presents what one has to know to write a note.
func NewComposer(c service.Composer) Composer {
	result := Composer{
		TextLimit: c.TextLimit, CWLimit: c.CWLimit, FileLimit: c.FileLimit, MaxFiles: c.MaxFiles,
		DescriptionLimit: c.DescriptionLimit, MaxChoices: c.MaxChoices, ChoiceLimit: c.ChoiceLimit, LocalNotes: c.LocalNotes,
		ImageLimit: c.ImageLimit, URLLength: c.URLLength, PollsEnd: c.PollsEnd, MinOpenFor: c.MinOpenFor, MaxOpenFor: c.MaxOpenFor,
		Visibility: c.Visibility, Sensitive: c.Defaults.Sensitive, Language: c.Defaults.Language,
	}
	if t := c.Target; t != nil {
		result.Target = &Target{
			Note: NewNote(t.Note), Quote: t.Quote, Visibilities: t.Visibilities, LocalOnly: t.LocalOnly,
			Recipients: []MisskeyUser{}, Omitted: t.Omitted,
		}
		for _, u := range t.Recipients {
			result.Target.Recipients = append(result.Target.Recipients, NewMisskeyUser(u))
		}
	}
	return result
}

// Emoji is a custom emoji of an account's server.
type Emoji struct {
	Name     string   `json:"name"`
	URL      string   `json:"url"`
	Category string   `json:"category,omitempty"`
	Aliases  []string `json:"aliases,omitempty"`
	// Sensitive ones are not accepted as reactions by some notes, and
	// LocalOnly ones only by notes of the same server.
	Sensitive bool `json:"sensitive,omitempty"`
	LocalOnly bool `json:"localOnly,omitempty"`
	// Restricted ones take a role to react with.
	Restricted bool `json:"restricted,omitempty"`
}

// EmojiList has the custom emoji of a server.
type EmojiList struct {
	Items []Emoji `json:"items"`
}

// Suggestions are users whose names begin with what somebody types.
type Suggestions struct {
	Items []MisskeyUser `json:"items"`
}

// NewSuggestions presents users that internal/service suggests.
func NewSuggestions(users []misskey.User) Suggestions {
	result := Suggestions{Items: make([]MisskeyUser, 0, len(users))}
	for _, u := range users {
		result.Items = append(result.Items, NewMisskeyUser(u))
	}
	return result
}

// RecentEmojis has the emoji that were last used with an account, the newest
// first: emoji, and ":name:" for custom ones of its server.
type RecentEmojis struct {
	Items []string `json:"items"`
}

// NewEmojiList presents the custom emoji of a server.
func NewEmojiList(emojis []service.Emoji) EmojiList {
	list := EmojiList{Items: make([]Emoji, 0, len(emojis))}
	for _, e := range emojis {
		list.Items = append(list.Items, Emoji(e))
	}
	return list
}

// DeletedNote is a note that was deleted.
type DeletedNote struct {
	Account string `json:"account"`
	ID      string `json:"id"`
}
