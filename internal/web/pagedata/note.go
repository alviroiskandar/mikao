package pagedata

import "time"

// Note is a note as an account sees it. All text in it is written by
// strangers, and so is every URL.
type Note struct {
	ID        string      `json:"id"`
	CreatedAt time.Time   `json:"createdAt"`
	Author    MisskeyUser `json:"author"`
	// Hidden means that the account may not read the note. CW, Text, Files
	// and Poll are empty then.
	Hidden     bool       `json:"hidden"`
	Visibility Visibility `json:"visibility"`
	LocalOnly  bool       `json:"localOnly"`
	// Channel is the name of the channel it was posted in, or empty.
	Channel string `json:"channel"`
	// URL is the note's page on the server it comes from, or empty.
	URL string `json:"url"`

	// CW is the content warning, nil without one. An empty one hides the
	// content too.
	CW   *string `json:"cw"`
	Text string  `json:"text"` // in MFM, Misskey's markup
	// Emojis has the URLs of the custom emoji in CW, Text and Poll, by
	// name. Misskey sends them for remote notes only; those of the
	// account's server come from its list of emoji.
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

// Visibility says who can read a note.
type Visibility string

// The visibilities, as Misskey calls them.
const (
	VisibilityPublic    Visibility = "public"
	VisibilityHome      Visibility = "home"
	VisibilityFollowers Visibility = "followers"
	VisibilitySpecified Visibility = "specified"
)

// Values implements enum.
func (Visibility) Values() []string {
	return []string{
		string(VisibilityPublic), string(VisibilityHome),
		string(VisibilityFollowers), string(VisibilitySpecified),
	}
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
}

// Poll is the poll of a note.
type Poll struct {
	Multiple  bool         `json:"multiple"`
	ExpiresAt *time.Time   `json:"expiresAt"` // nil if it does not end
	Choices   []PollChoice `json:"choices"`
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
}
