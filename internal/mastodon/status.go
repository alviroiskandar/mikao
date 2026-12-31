package mastodon

import (
	"strconv"
	"time"
)

// Status is a post, or a boost of one.
type Status struct {
	ID        string     `json:"id"`
	CreatedAt time.Time  `json:"created_at"`
	EditedAt  *time.Time `json:"edited_at"`
	Account   Account    `json:"account"`
	URL       string     `json:"url"`
	URI       string     `json:"uri"` // the ActivityPub ID

	// InReplyToID is the post that this one replies to, which Mastodon does
	// not send along. The account may not be allowed to read it.
	InReplyToID        string `json:"in_reply_to_id"`
	InReplyToAccountID string `json:"in_reply_to_account_id"`

	Visibility  Visibility `json:"visibility"`
	ContentHTML string     `json:"content"`
	// SpoilerText is the content warning, or empty without one.
	SpoilerText string `json:"spoiler_text"`
	// Sensitive is about the files.
	Sensitive bool      `json:"sensitive"`
	Language  string    `json:"language"`
	Media     []Media   `json:"media_attachments"`
	Mentions  []Mention `json:"mentions"`
	Tags      []Tag     `json:"tags"`
	Emojis    []Emoji   `json:"emojis"` // in the content, warning and poll
	Poll      *Poll     `json:"poll"`

	// Reblog is the post that a boost passes on. A boost has nothing else of
	// its own but its id, author, time and visibility.
	Reblog        *Status        `json:"reblog"`
	Quote         *Quote         `json:"quote"`
	QuoteApproval *QuoteApproval `json:"quote_approval"`

	RepliesCount    int  `json:"replies_count"`
	ReblogsCount    int  `json:"reblogs_count"`
	FavouritesCount int  `json:"favourites_count"`
	Favourited      bool `json:"favourited"`
	Reblogged       bool `json:"reblogged"`

	// Filtered has the filters of the account that the post matches,
	// whatever their contexts are. Mastodon leaves it to its clients to hide
	// the post.
	Filtered []FilterResult `json:"filtered"`
}

func (s Status) valid() bool {
	return isID(s.ID) && s.Account.valid() && (s.InReplyToID == "" || isID(s.InReplyToID)) &&
		(s.Reblog == nil || s.Reblog.valid()) &&
		(s.Quote == nil || s.Quote.Status == nil || s.Quote.Status.valid())
}

// Media is an attached file.
type Media struct {
	ID   string    `json:"id"`
	Type MediaType `json:"type"`
	// URL is empty as long as the server processes the file, and if it has
	// no copy of a remote one, which is at RemoteURL.
	URL         string `json:"url"`
	PreviewURL  string `json:"preview_url"`
	RemoteURL   string `json:"remote_url"`
	Description string `json:"description"`
	Meta        struct {
		Original struct {
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
		} `json:"original"`
	} `json:"meta"`
	Blurhash string `json:"blurhash"`
}

// MediaType is a sort of files.
type MediaType string

// The types.
const (
	MediaImage   MediaType = "image"
	MediaGIF     MediaType = "gifv" // a video without sound that repeats
	MediaVideo   MediaType = "video"
	MediaAudio   MediaType = "audio"
	MediaUnknown MediaType = "unknown"
)

// Mention is a user whom a post names.
type Mention struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Acct     string `json:"acct"` // as in Account
	URL      string `json:"url"`  // as in the links of the content
}

// Tag is a hashtag.
type Tag struct {
	Name string `json:"name"` // without "#"
	URL  string `json:"url"`
}

// PopularTag is a hashtag that many use at the time.
type PopularTag struct {
	Tag
	// History has the days, today first.
	History []struct {
		Accounts string `json:"accounts"` // a number
	} `json:"history"`
}

func (t PopularTag) valid() bool { return t.Name != "" }

// Users is how many have used it today and yesterday. Whoever did on both days
// counts twice.
func (t PopularTag) Users() int {
	sum := 0
	for _, day := range t.History[:min(len(t.History), 2)] {
		n, err := strconv.ParseInt(day.Accounts, 10, 32)
		if err == nil && n > 0 {
			sum += int(n)
		}
	}
	return sum
}

// Poll is the poll of a post.
type Poll struct {
	ID          string       `json:"id"`
	ExpiresAt   *time.Time   `json:"expires_at"`
	Expired     bool         `json:"expired"`
	Multiple    bool         `json:"multiple"`
	VotesCount  int          `json:"votes_count"`
	VotersCount *int         `json:"voters_count"` // nil if unknown
	Options     []PollOption `json:"options"`
	// Voted is also true for one's own polls.
	Voted    bool  `json:"voted"`
	OwnVotes []int `json:"own_votes"` // indexes of Options
}

// PollOption is an answer to choose in a poll.
type PollOption struct {
	Title      string `json:"title"`
	VotesCount *int   `json:"votes_count"` // nil as long as they are hidden
}

// Quote is what a post quotes.
type Quote struct {
	// State is "accepted" if the author of the other post agrees. Otherwise
	// it says why the post does not show, such as "pending" or "deleted".
	State string `json:"state"`
	// Status can be there although the state is another one, as for an author
	// whom the account mutes. A quote inside a quote has only StatusID.
	Status   *Status `json:"quoted_status"`
	StatusID string  `json:"quoted_status_id"`
}

// QuoteApproval says who may quote a post.
type QuoteApproval struct {
	// CurrentUser is what happens if the account does: "automatic",
	// "manual", "denied" or "unknown".
	CurrentUser string `json:"current_user"`
	// Automatic and Manual name those who may without being asked, or whose
	// quotes the author looks at: "public", "followers" and "following".
	Automatic []string `json:"automatic"`
	Manual    []string `json:"manual"`
}

// FilterResult is a filter that a post matches.
type FilterResult struct {
	Filter struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		// Context names the lists that it is for: "home", "notifications",
		// "public", "thread" and "account".
		Context []string `json:"context"`
		// Action is "warn", "hide" or, for files, "blur".
		Action string `json:"filter_action"`
	} `json:"filter"`
}

// Context is what surrounds a post in its thread, as far as the account may
// read it.
type Context struct {
	// Ancestors begins with the farthest.
	Ancestors []Status
	// Descendants has the replies, each followed by those to it.
	Descendants []Status
	// Dropped counts posts that could not be understood.
	Dropped int
}

// Relationship is how the account and a user stand.
type Relationship struct {
	ID             string `json:"id"` // of the user
	Following      bool   `json:"following"`
	ShowingReblogs bool   `json:"showing_reblogs"`
	Requested      bool   `json:"requested"`    // the account asks to follow the user
	RequestedBy    bool   `json:"requested_by"` // and the other way round
	FollowedBy     bool   `json:"followed_by"`
	Blocking       bool   `json:"blocking"`
	BlockedBy      bool   `json:"blocked_by"`
	Muting         bool   `json:"muting"`
	DomainBlocking bool   `json:"domain_blocking"`
}

func (r Relationship) valid() bool { return isID(r.ID) }
