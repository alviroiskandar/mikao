package misskey

import "time"

// Misskey sends null for most absent values and leaves out others. Both
// give the zero value here. Pointers mark the fields where being absent
// means something else than being empty.

// Meta describes the server.
type Meta struct {
	Version           string `json:"version"`
	Name              string `json:"name"` // may be empty
	URI               string `json:"uri"`
	IconURL           string `json:"iconUrl"`
	ThemeColor        string `json:"themeColor"`
	MaxNoteTextLength int    `json:"maxNoteTextLength"`
	MaxFileSize       int64  `json:"maxFileSize"`
}

func (m Meta) valid() bool { return m.Version != "" && m.URI != "" }

// Emoji is a custom emoji of the server.
type Emoji struct {
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases"`
	Category  string   `json:"category"`
	URL       string   `json:"url"`
	Sensitive bool     `json:"isSensitive"`
	// LocalOnly ones cannot be used as reactions to remote notes.
	LocalOnly bool `json:"localOnly"`
	// ReactionRoleIDs are the roles that may react with it; all may if
	// there are none.
	ReactionRoleIDs []string `json:"roleIdsThatCanBeUsedThisEmojiAsReaction"`
}

func (e Emoji) valid() bool { return e.Name != "" && e.URL != "" }

// User is what Misskey tells about a user along with notes and
// notifications.
type User struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Host      string `json:"host"` // empty for users of this server
	Name      string `json:"name"` // empty if not set
	AvatarURL string `json:"avatarUrl"`
	IsBot     bool   `json:"isBot"`
	IsCat     bool   `json:"isCat"`
	// Emojis has the URLs of the custom emoji in the name and profile of
	// a remote user. Those of local users are in the server's list.
	Emojis map[string]string `json:"emojis"`
}

func (u User) valid() bool { return u.ID != "" && u.Username != "" }

// UserDetail is a user's profile.
type UserDetail struct {
	User
	CreatedAt   time.Time      `json:"createdAt"`
	URL         string         `json:"url"` // of the profile, for remote users
	URI         string         `json:"uri"` // the ActivityPub ID of remote users
	Description string         `json:"description"`
	Location    string         `json:"location"`
	Birthday    string         `json:"birthday"` // YYYY-MM-DD
	BannerURL   string         `json:"bannerUrl"`
	Fields      []ProfileField `json:"fields"`
	IsLocked    bool           `json:"isLocked"` // follow requests need approval
	IsSuspended bool           `json:"isSuspended"`
	MovedTo     string         `json:"movedTo"` // ID of the user's new account
	NotesCount  int            `json:"notesCount"`
	// The counts are 0 as well if the user hides them, which the
	// visibilities tell: "public", "followers" or "private".
	FollowersCount      int    `json:"followersCount"`
	FollowingCount      int    `json:"followingCount"`
	FollowersVisibility string `json:"followersVisibility"`
	FollowingVisibility string `json:"followingVisibility"`

	// IsFollowing tells whether the account follows the user. It is nil
	// if there is no relation to tell of: for the account itself and in
	// anonymous calls. The fields below mean nothing then.
	IsFollowing             *bool `json:"isFollowing"`
	IsFollowed              bool  `json:"isFollowed"`
	HasPendingRequestFromMe bool  `json:"hasPendingFollowRequestFromYou"`
	HasPendingRequestToMe   bool  `json:"hasPendingFollowRequestToYou"`
	IsBlocking              bool  `json:"isBlocking"`
	IsBlocked               bool  `json:"isBlocked"`
	IsMuted                 bool  `json:"isMuted"`

	// HasFollowRequests means that somebody waits for an answer. Misskey
	// tells it only of the account itself.
	HasFollowRequests bool `json:"hasPendingReceivedFollowRequest"`
}

// ProfileField is a row of the table in a profile.
type ProfileField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Me is the account the key belongs to.
type Me struct {
	UserDetail
	UnreadNotifications int `json:"unreadNotificationsCount"`
	Policies            struct {
		LocalTimeline  bool `json:"ltlAvailable"` // the social one too
		GlobalTimeline bool `json:"gtlAvailable"`
		PublicNotes    bool `json:"canPublicNote"`
	} `json:"policies"`
}

// Visibility says who can read a note.
type Visibility string

// The visibilities.
const (
	VisibilityPublic    Visibility = "public"
	VisibilityHome      Visibility = "home"
	VisibilityFollowers Visibility = "followers"
	VisibilitySpecified Visibility = "specified" // the users named
)

// Values returns all visibilities.
func (Visibility) Values() []string {
	return []string{
		string(VisibilityPublic), string(VisibilityHome),
		string(VisibilityFollowers), string(VisibilitySpecified),
	}
}

// Note is a note. The note a reply or renote refers to is less detailed;
// see Reply.
type Note struct {
	ID        string    `json:"id"`
	CreatedAt time.Time `json:"createdAt"`
	User      User      `json:"user"`
	Text      *string   `json:"text"`
	CW        *string   `json:"cw"`
	// IsHidden means that the account may not read the note. Text, files
	// and poll are missing then.
	IsHidden       bool       `json:"isHidden"`
	Visibility     Visibility `json:"visibility"`
	VisibleUserIDs []string   `json:"visibleUserIds"`
	LocalOnly      bool       `json:"localOnly"`
	Mentions       []string   `json:"mentions"` // user IDs
	URL            string     `json:"url"`      // of a remote note
	URI            string     `json:"uri"`      // the ActivityPub ID of a remote note
	Channel        *Channel   `json:"channel"`

	// Reply is the note this one replies to. If only the ID is there, it
	// was deleted, or this note is itself the Reply or Renote of another.
	// Misskey leaves out Poll and MyReaction of a Reply, though HasPoll
	// tells of a poll.
	ReplyID  string `json:"replyId"`
	Reply    *Note  `json:"reply"`
	RenoteID string `json:"renoteId"`
	Renote   *Note  `json:"renote"`

	FileIDs []string    `json:"fileIds"`
	Files   []DriveFile `json:"files"`
	HasPoll bool        `json:"hasPoll"`
	Poll    *Poll       `json:"poll"`

	RenoteCount  int `json:"renoteCount"`
	RepliesCount int `json:"repliesCount"`
	// Reactions counts them by reaction: an emoji, or a custom one as
	// ":name@host:" with the host "." for this server.
	Reactions map[string]int `json:"reactions"`
	// ReactionEmojis has the URLs of remote custom emoji in Reactions, by
	// "name@host".
	ReactionEmojis map[string]string `json:"reactionEmojis"`
	// ReactionAcceptance limits the reactions, for example "likeOnly".
	ReactionAcceptance string `json:"reactionAcceptance"`
	// MyReaction is empty without one, and in the first two seconds of a
	// note.
	MyReaction string `json:"myReaction"`
	// Emojis has the URLs of the custom emoji in the text of a remote
	// note.
	Emojis map[string]string `json:"emojis"`
}

func (n Note) valid() bool {
	return n.ID != "" && n.User.valid() &&
		(n.Reply == nil || n.Reply.valid()) && (n.Renote == nil || n.Renote.valid())
}

// IsPureRenote reports whether the note only passes on another, without
// adding anything of its own.
func (n Note) IsPureRenote() bool {
	return n.RenoteID != "" && n.ReplyID == "" && n.Text == nil && n.CW == nil &&
		len(n.FileIDs) == 0 && !n.HasPoll && !n.IsHidden
}

// Channel is the channel a note was posted in.
type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Poll is the poll of a note. A vote names a choice by its index.
type Poll struct {
	Multiple  bool         `json:"multiple"`
	ExpiresAt *time.Time   `json:"expiresAt"`
	Choices   []PollChoice `json:"choices"`
}

// PollChoice is an answer to choose in a poll.
type PollChoice struct {
	Text    string `json:"text"`
	Votes   int    `json:"votes"`
	IsVoted bool   `json:"isVoted"`
}

// DriveFile is an uploaded file.
type DriveFile struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Type         string `json:"type"` // the MIME type
	Size         int64  `json:"size"`
	URL          string `json:"url"`
	ThumbnailURL string `json:"thumbnailUrl"`
	Comment      string `json:"comment"` // describes the file
	Sensitive    bool   `json:"isSensitive"`
	Blurhash     string `json:"blurhash"`
	Properties   struct {
		// Zero if unknown. Those of an SVG can have fractions.
		Width  float64 `json:"width"`
		Height float64 `json:"height"`
	} `json:"properties"`
}

// Following is an entry in a list of followers or followed users.
// Only the user the list is about is missing.
type Following struct {
	ID       string      `json:"id"`
	Follower *UserDetail `json:"follower"`
	Followee *UserDetail `json:"followee"`
}

func (f Following) valid() bool {
	return f.ID != "" && (f.Follower != nil || f.Followee != nil) &&
		(f.Follower == nil || f.Follower.valid()) && (f.Followee == nil || f.Followee.valid())
}

// FollowRequest is a request to follow the account.
type FollowRequest struct {
	ID       string `json:"id"`
	Follower User   `json:"follower"`
}

func (r FollowRequest) valid() bool { return r.ID != "" && r.Follower.valid() }

// NotificationType says what a notification is about. Misskey adds types
// over time, so there can be others than those below.
type NotificationType string

// The types with fields of their own or a meaning for mikao.
const (
	NotificationNote                  NotificationType = "note"
	NotificationFollow                NotificationType = "follow"
	NotificationMention               NotificationType = "mention"
	NotificationReply                 NotificationType = "reply"
	NotificationRenote                NotificationType = "renote"
	NotificationRenoteGrouped         NotificationType = "renote:grouped" // Users
	NotificationQuote                 NotificationType = "quote"
	NotificationReaction              NotificationType = "reaction"         // Reaction
	NotificationReactionGrouped       NotificationType = "reaction:grouped" // Reactions
	NotificationPollEnded             NotificationType = "pollEnded"
	NotificationReceiveFollowRequest  NotificationType = "receiveFollowRequest"
	NotificationFollowRequestAccepted NotificationType = "followRequestAccepted" // Message
	NotificationApp                   NotificationType = "app"                   // Header, Body
)

// Notification is a notification or a group of similar ones. Which fields
// are set depends on the type.
type Notification struct {
	ID        string           `json:"id"` // in a group, that of its last one in the list's order
	CreatedAt time.Time        `json:"createdAt"`
	Type      NotificationType `json:"type"`
	User      *User            `json:"user"`
	Note      *Note            `json:"note"` // for a renote, the renote itself
	Reaction  string           `json:"reaction"`
	Reactions []UserReaction   `json:"reactions"`
	Users     []User           `json:"users"`
	Message   string           `json:"message"`
	Header    string           `json:"header"`
	Body      string           `json:"body"`
}

func (n Notification) valid() bool {
	return n.ID != "" && n.Type != "" &&
		(n.User == nil || n.User.valid()) && (n.Note == nil || n.Note.valid())
}

// UserReaction is a reaction and who made it.
type UserReaction struct {
	User     User   `json:"user"`
	Reaction string `json:"reaction"`
}
