package mastodon

import (
	"strings"
	"time"
)

// Mastodon sends null for some absent values and leaves out others. Both
// give the zero value here. Pointers mark the fields where being absent
// means something else than being empty.

// Instance describes the server.
type Instance struct {
	// AccountDomain is what follows the names of the server's users. It can
	// be another one than that of its web pages, which mikao calls.
	AccountDomain string `json:"domain"`
	Title         string `json:"title"`
	Version       string `json:"version"`
	APIVersions   struct {
		// Mastodon goes up with every release that changes the API. Other
		// software leaves it out.
		Mastodon int `json:"mastodon"`
	} `json:"api_versions"`
	Configuration struct {
		URLs struct {
			Streaming string `json:"streaming"` // see OpenStream
		} `json:"urls"`
		Statuses struct {
			MaxCharacters       int `json:"max_characters"` // with the content warning
			MaxMediaAttachments int `json:"max_media_attachments"`
			// CharactersPerURL is what a link counts, however long it is.
			CharactersPerURL int `json:"characters_reserved_per_url"`
		} `json:"statuses"`
		MediaAttachments struct {
			SupportedTypes   []string `json:"supported_mime_types"`
			DescriptionLimit int      `json:"description_limit"`
			ImageSizeLimit   int64    `json:"image_size_limit"`
			VideoSizeLimit   int64    `json:"video_size_limit"`
		} `json:"media_attachments"`
		Polls struct {
			MaxOptions             int `json:"max_options"`
			MaxCharactersPerOption int `json:"max_characters_per_option"`
			MinExpiration          int `json:"min_expiration"` // in seconds
			MaxExpiration          int `json:"max_expiration"`
		} `json:"polls"`
		// TimelinesAccess says who may read the public timelines. One that
		// is disabled answers with an empty list and no error.
		TimelinesAccess struct {
			LiveFeeds    Feeds `json:"live_feeds"`
			HashtagFeeds Feeds `json:"hashtag_feeds"`
		} `json:"timelines_access"`
	} `json:"configuration"`
}

func (i Instance) valid() bool { return i.AccountDomain != "" && i.Version != "" }

// Feeds says who may read the posts of a server's own users in a public
// timeline, and those of others.
type Feeds struct {
	Local  FeedAccess `json:"local"`
	Remote FeedAccess `json:"remote"`
}

// FeedAccess says who may read a public timeline.
type FeedAccess string

// The values.
const (
	FeedPublic        FeedAccess = "public"
	FeedAuthenticated FeedAccess = "authenticated"
	FeedDisabled      FeedAccess = "disabled"
)

// Emoji is a custom emoji.
type Emoji struct {
	Shortcode       string `json:"shortcode"`
	URL             string `json:"url"`
	StaticURL       string `json:"static_url"`
	Category        string `json:"category"`
	VisibleInPicker bool   `json:"visible_in_picker"`
}

func (e Emoji) valid() bool { return e.Shortcode != "" && e.URL != "" }

// Account is a user as Mastodon describes them everywhere.
type Account struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	// Acct is the username, with "@" and the domain for users of other
	// servers.
	Acct        string    `json:"acct"`
	DisplayName string    `json:"display_name"` // may be empty
	URL         string    `json:"url"`
	URI         string    `json:"uri"`    // the ActivityPub ID
	Avatar      string    `json:"avatar"` // a URL
	Header      string    `json:"header"` // a URL
	CreatedAt   time.Time `json:"created_at"`
	NoteHTML    string    `json:"note"`
	Fields      []Field   `json:"fields"`
	Emojis      []Emoji   `json:"emojis"` // in the name, note and fields
	Bot         bool      `json:"bot"`
	Locked      bool      `json:"locked"` // follow requests need approval
	Suspended   bool      `json:"suspended"`
	// HideCollections means that the user hides followers and followed
	// users. The lists are then empty and no error.
	HideCollections bool     `json:"hide_collections"`
	Moved           *Account `json:"moved"` // the user's new account
	FollowersCount  int      `json:"followers_count"`
	FollowingCount  int      `json:"following_count"`
	StatusesCount   int      `json:"statuses_count"`
}

func (a Account) valid() bool {
	return isID(a.ID) && a.Username != "" && a.Acct != "" && (a.Moved == nil || a.Moved.valid())
}

// Domain returns the domain of a user of another server, or nothing.
func (a Account) Domain() string {
	_, domain, _ := strings.Cut(a.Acct, "@")
	return domain
}

// Field is a row of the table in a profile.
type Field struct {
	Name      string `json:"name"`
	ValueHTML string `json:"value"`
	// VerifiedAt is set if the page behind the link names the user, too.
	VerifiedAt *time.Time `json:"verified_at"`
}

// Me is the account the token belongs to.
type Me struct {
	Account
	Source struct {
		Privacy             Visibility `json:"privacy"` // of new posts
		Sensitive           bool       `json:"sensitive"`
		Language            string     `json:"language"`
		FollowRequestsCount int        `json:"follow_requests_count"`
	} `json:"source"`
}

// Visibility says who can read a post.
type Visibility string

// The visibilities.
const (
	VisibilityPublic   Visibility = "public"
	VisibilityUnlisted Visibility = "unlisted"
	VisibilityPrivate  Visibility = "private" // followers, and whom it mentions
	VisibilityDirect   Visibility = "direct"  // whom it mentions
)
