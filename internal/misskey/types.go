package misskey

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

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
	// HidesNotes is set if the user does not show all notes to everybody.
	HidesNotes *int64 `json:"makeNotesHiddenBefore"`
	// MandatoryCW is a content warning that moderators have put on all
	// notes of the user, and that of Instance on all of the user's server.
	// Some servers have this. The notes themselves do not tell of it; see
	// Note.Warning. It is JSON as it came: null without a warning, and
	// empty if the server has no such thing.
	MandatoryCW json.RawMessage `json:"mandatoryCW,omitempty"`
	Instance    struct {
		MandatoryCW string `json:"mandatoryCW"`
	} `json:"instance"`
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

	Extra *UserExtra `json:"extra,omitempty"`
}

// ProfileField is a row of the table in a profile.
type ProfileField struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// Me is the account the key belongs to.
type Me struct {
	UserDetail
	// SearchableBy says who finds the account's notes by searching, where a
	// server has such a setting. It is empty without one, or if the owner has
	// not chosen.
	SearchableBy        Searchability `json:"searchableBy"`
	UnreadNotifications int           `json:"unreadNotificationsCount"`
	Policies            struct {
		LocalTimeline  bool `json:"ltlAvailable"` // the social one too
		GlobalTimeline bool `json:"gtlAvailable"`
		PublicNotes    bool `json:"canPublicNote"`
	} `json:"policies"`
}

// Searchability says who finds a note by searching, of those who can read it.
// Only some servers have it.
type Searchability string

// The searchabilities, from the widest on.
const (
	SearchablePublic    Searchability = "public"
	SearchableFollowers Searchability = "followersAndReacted" // and who has reacted
	SearchableReacted   Searchability = "reactedOnly"
	SearchablePrivate   Searchability = "private" // only the author
)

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
	// CW is the content warning of the author. Warning has those of
	// moderators too, of which MandatoryCW is for this note alone.
	CW          *string `json:"cw"`
	MandatoryCW string  `json:"mandatoryCW"`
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
	// HasPoll is false for every note of some servers. A Poll counts too.
	HasPoll bool  `json:"hasPoll"`
	Poll    *Poll `json:"poll"`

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

	Extra *NoteExtra `json:"extra,omitempty"`

	// UsableEmojis does not come from the server: internal/service finds out
	// which custom emoji of the account's server have the name of one in
	// Reactions, wherever that is from, and can be a reaction to this note. It
	// has their URLs by name.
	UsableEmojis map[string]string `json:"-"`
}

func (n Note) valid() bool {
	return n.ID != "" && n.User.valid() &&
		(n.Reply == nil || n.Reply.valid()) && (n.Renote == nil || n.Renote.valid())
}

// IsPureRenote reports whether the note only passes on another, without
// adding anything of its own.
func (n Note) IsPureRenote() bool {
	return n.RenoteID != "" && n.ReplyID == "" && n.Text == nil && n.CW == nil &&
		len(n.FileIDs) == 0 && !n.HasPoll && n.Poll == nil && !n.IsHidden
}

// Warning returns the content warning to show with the note: the author's,
// and after it those that moderators have imposed. It is nil if there is
// none, and for a mere renote, which has no content of its own.
func (n Note) Warning() *string {
	if n.IsPureRenote() {
		return nil
	}
	var ofUser string
	_ = json.Unmarshal(n.User.MandatoryCW, &ofUser) // It stays empty if it is no text.
	warning := n.CW
	for _, imposed := range []string{n.MandatoryCW, ofUser, n.User.Instance.MandatoryCW} {
		switch {
		case strings.TrimSpace(imposed) == "":
		case warning == nil || strings.TrimSpace(*warning) == "":
			warning = &imposed
		case !strings.Contains(", "+*warning+", ", ", "+imposed+", "):
			joined := *warning + ", " + imposed
			warning = &joined
		}
	}
	return warning
}

// forgetVotes makes no choice of a poll the account's own where that cannot
// be relied on. It is for the notes of a list: what a list says of one's own
// votes may not have been put together for this reader. For a note alone,
// notes/show tells.
//
// The notes of a list are believed if they say with "hasPoll" that there is
// a poll, and their users have no MandatoryCW. No vote is better than a wrong
// one: whoever has voted and tries again is told so.
func (n *Note) forgetVotes() {
	if n.Poll != nil && (!n.HasPoll || len(n.User.MandatoryCW) > 0) {
		for i := range n.Poll.Choices {
			n.Poll.Choices[i].IsVoted = false
		}
	}
	for _, inside := range []*Note{n.Reply, n.Renote} {
		if inside != nil {
			inside.forgetVotes()
		}
	}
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
	Text  string `json:"text"`
	Votes int    `json:"votes"`
	// IsVoted means that the account chose it. In a list it can be false
	// for a choice of the account; see Note.forgetVotes.
	IsVoted bool `json:"isVoted"`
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
	// KeptUntil is when a server of another kind deletes the file if no note
	// has it. Misskey keeps files.
	KeptUntil *time.Time `json:"-"`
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

// NoteReaction is the reaction of a user to a note.
type NoteReaction struct {
	ID   string `json:"id"`
	User User   `json:"user"`
	// Type names the reaction like Note.Reactions.
	Type string `json:"type"`
}

func (r NoteReaction) valid() bool { return r.ID != "" && r.User.valid() }

// Hashtag is one that many use at the time.
type Hashtag struct {
	Name string `json:"tag"` // without "#"
	// Users is the most who used it within ten minutes, lately.
	Users int `json:"usersCount"`
}

func (h Hashtag) valid() bool { return h.Name != "" }

// NotificationType says what a notification is about. Misskey adds types
// over time, so there can be others than those below.
type NotificationType string

// The types that mikao knows, with the fields of Notification that they
// have besides ID, CreatedAt and Type.
const (
	NotificationNote                  NotificationType = "note"                       // User, Note
	NotificationFollow                NotificationType = "follow"                     // User
	NotificationMention               NotificationType = "mention"                    // User, Note
	NotificationReply                 NotificationType = "reply"                      // User, Note
	NotificationRenote                NotificationType = "renote"                     // User, Note
	NotificationQuote                 NotificationType = "quote"                      // User, Note
	NotificationReaction              NotificationType = "reaction"                   // User, Note, Reaction
	NotificationPollEnded             NotificationType = "pollEnded"                  // Note
	NotificationScheduledNotePosted   NotificationType = "scheduledNotePosted"        // Note
	NotificationScheduledNoteFailed   NotificationType = "scheduledNotePostFailed"    //
	NotificationReceiveFollowRequest  NotificationType = "receiveFollowRequest"       // User
	NotificationFollowRequestAccepted NotificationType = "followRequestAccepted"      // User, Message
	NotificationRoleAssigned          NotificationType = "roleAssigned"               // Role
	NotificationChatInvitation        NotificationType = "chatRoomInvitationReceived" // User, Invitation
	NotificationAchievementEarned     NotificationType = "achievementEarned"          // Achievement
	NotificationExportCompleted       NotificationType = "exportCompleted"            // ExportedEntity
	NotificationLogin                 NotificationType = "login"                      //
	NotificationCreateToken           NotificationType = "createToken"                //
	NotificationApp                   NotificationType = "app"                        // Header, Body
	NotificationTest                  NotificationType = "test"                       //
)

// NotificationTypes are all that mikao knows.
var NotificationTypes = []NotificationType{
	NotificationNote, NotificationFollow, NotificationMention, NotificationReply, NotificationRenote,
	NotificationQuote, NotificationReaction, NotificationPollEnded, NotificationScheduledNotePosted,
	NotificationScheduledNoteFailed, NotificationReceiveFollowRequest, NotificationFollowRequestAccepted,
	NotificationRoleAssigned, NotificationChatInvitation, NotificationAchievementEarned,
	NotificationExportCompleted, NotificationLogin, NotificationCreateToken, NotificationApp, NotificationTest,
}

// Notification is a notification. Which fields are set depends on the
// type. One of a type that mikao does not know has only the first three.
type Notification struct {
	ID        string           `json:"id"`
	CreatedAt time.Time        `json:"createdAt"`
	Type      NotificationType `json:"type"`
	User      *User            `json:"user"`
	Note      *Note            `json:"note"` // for a renote, the renote itself
	// Reaction is an emoji, or a custom one as ":name:" for one of this
	// server and ":name@host:" for others.
	Reaction string `json:"reaction"`
	Message  string `json:"message"`
	Role     struct {
		Name string `json:"name"`
	} `json:"role"`
	Invitation struct {
		Room struct {
			Name string `json:"name"`
		} `json:"room"`
	} `json:"invitation"`
	Achievement    string `json:"achievement"`    // such as "notes100"
	ExportedEntity string `json:"exportedEntity"` // such as "note"
	Header         string `json:"header"`
	Body           string `json:"body"`

	// Extra is nil for those of Misskey.
	Extra *NotificationExtra `json:"extra,omitempty"`
}

// UnmarshalJSON reads nothing but what all have from a type that mikao does
// not know: its fields may have other forms, and it should not be lost.
func (n *Notification) UnmarshalJSON(data []byte) error {
	var common struct {
		ID        string           `json:"id"`
		CreatedAt time.Time        `json:"createdAt"`
		Type      NotificationType `json:"type"`
	}
	if err := json.Unmarshal(data, &common); err != nil {
		return err
	}
	if !slices.Contains(NotificationTypes, common.Type) {
		*n = Notification{ID: common.ID, CreatedAt: common.CreatedAt, Type: common.Type}
		return nil
	}
	type fields Notification // without this method
	return json.Unmarshal(data, (*fields)(n))
}

func (n *Notification) forgetVotes() {
	if n.Note != nil {
		n.Note.forgetVotes()
	}
}

func (n Notification) valid() bool {
	return n.ID != "" && n.Type != "" &&
		(n.User == nil || n.User.valid()) && (n.Note == nil || n.Note.valid())
}
