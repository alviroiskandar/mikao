// Package pagedata defines what Go tells the React application about a
// page. It is the only definition: "make web-types" writes the matching
// TypeScript to web/src/pagedata.gen.ts, and a test fails while that
// file is out of date.
//
// To add a page, define its data here and list it in Pages.
// docs/design/06-web.md describes the remaining steps.
//
// The data reaches the browser: it holds what the reader may see and
// nothing else. A slice or map must not be nil, since it would arrive as
// null.
package pagedata

import (
	"time"

	"mikao/internal/api"
	"mikao/internal/authz"
	"mikao/internal/misskey"
	"mikao/internal/service"
)

// Pages lists every page's data.
var Pages = []Data{
	Front{},
	Start{},
	Columns{},
	Login{},
	AccountSettings{},
	SystemSettings{},
	AdminUsers{},
	AdminNewUser{},
	AdminUser{},
	AdminAudit{},
	ConnectionSettings{},
	MiAuthReturn{},
	AdminConnections{},
	Timeline{},
	HashtagNotes{},
	NoteThread{},
	UserProfile{},
	UserList{},
	NoteReactions{},
	FollowRequests{},
	Notifications{},
	Compose{},
	Scheduled{},
	EditScheduled{},
	AccountUnusable{},
	ServerProblem{},
	NotFound{},
	ServerError{},
}

// Parts lists types that components use but no page's data contains.
var Parts = []any{
	api.FollowChange{},
	api.UserPhotos{},
	api.ReadMark{},
	api.UnreadCounts{},
	service.Post{},
	api.Posted{},
	api.CrossPostResults{},
	api.AccountSets{},
	api.NoteCopies{},
	api.Deletions{},
	api.ChangedNote{},
	api.EmojiList{},
	api.RecentEmojis{},
	api.Suggestions{},
	api.Hashtags{},
	api.StreamMessage{},
	api.StreamRequest{},
}

// Data is what one kind of page shows.
type Data interface {
	// PageName is the name React finds the page's component by.
	PageName() string
}

// Front is the public front page.
type Front struct{}

// Start is the front page for a user who is logged in. Their accounts are
// part of every view.
type Start struct {
	// Open is whether further accounts may be connected.
	Open bool `json:"open"`
}

// Columns is advanced mode: pages of several accounts side by side. What the
// columns show is no part of it. The browser asks for each by itself, so that
// no server holds up the others.
type Columns struct {
	Layout service.ColumnLayout `json:"layout"`
}

// Login is the login page.
type Login struct {
	// Next is the path to go to afterwards, always one within mikao.
	Next string `json:"next"`
}

// AccountSettings is the page on one's own mikao user.
type AccountSettings struct {
	Name string `json:"name"`
	TOTP TOTP   `json:"totp"`
	// Sessions has the last used first.
	Sessions []Session `json:"sessions"`
}

// TOTP is the state of the reader's second login step. The secret and the
// recovery codes are never in the data of a page.
type TOTP struct {
	On bool `json:"on"`
	// SecretLost is whether codes from the app cannot be checked any more.
	SecretLost bool `json:"secretLost"`
	// RecoveryCodes is how many are left.
	RecoveryCodes int64 `json:"recoveryCodes"`
}

// Session is one of the reader's sessions.
type Session struct {
	ID string `json:"id"`
	// Current is whether this page was asked for with it.
	Current    bool      `json:"current"`
	Address    string    `json:"address"`
	UserAgent  string    `json:"userAgent"`
	CreatedAt  time.Time `json:"createdAt"`
	LastUsedAt time.Time `json:"lastUsedAt"`
}

// SystemSettings is the page on the settings of the installation.
type SystemSettings struct {
	Settings []Setting `json:"settings"`
}

// Setting is one of them, as internal/service defines it.
type Setting struct {
	Name        string      `json:"name"`
	Kind        SettingKind `json:"kind"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	Value       string      `json:"value"`
}

// SettingKind says which input a setting needs.
type SettingKind string

// Values implements enum.
func (SettingKind) Values() []string {
	return []string{string(service.SettingSwitch), string(service.SettingServers), string(service.SettingNumber)}
}

// AdminUsers is a part of the list of users.
type AdminUsers struct {
	Users api.Page[api.User] `json:"users"`
	// First is whether the list begins with this part.
	First bool `json:"first"`
}

// AdminNewUser is the page for creating a user.
type AdminNewUser struct {
	// Roles are those the reader may give, the least powerful first.
	Roles []authz.Role `json:"roles"`
}

// AdminUser is the page about one user, with what the reader may do to
// them.
type AdminUser struct {
	User api.User `json:"user"`
	// Self is whether that is the reader.
	Self          bool `json:"self"`
	Manage        bool `json:"manage"`
	ResetPassword bool `json:"resetPassword"`
	DisableTOTP   bool `json:"disableTotp"`
	// Roles are the others the reader may give the user.
	Roles []authz.Role `json:"roles"`
}

// AdminAudit is a part of the audit log, the newest entries first.
type AdminAudit struct {
	Entries api.Page[api.AuditEntry] `json:"entries"`
	// First is whether the log begins with this part.
	First bool `json:"first"`
}

// ConnectionSettings is the page on one's own connections.
type ConnectionSettings struct {
	// Connections are in the order in which they were made.
	Connections []api.Connection `json:"connections"`
	// Next asks for the part of the list after this one, or is nil.
	Next *string `json:"next"`
	// Open is whether further accounts may be connected at all.
	Open bool `json:"open"`
	// LimitReached is how many accounts the reader may connect, or nil if
	// they have fewer.
	LimitReached *int `json:"limitReached"`
}

// MiAuthReturn is the page to which a Misskey server sends the browser
// after its user has approved mikao there. The MiAuth session in its URL
// is no part of the data, as it is a secret.
type MiAuthReturn struct {
	// User is who gets the connection, or empty if nobody is logged in.
	User string `json:"user"`
}

// AdminConnections lists the connections that the reader may manage.
type AdminConnections struct {
	// Owner is the user whose connections these are, or nil if they are
	// those of all.
	Owner       *api.Owner          `json:"owner"`
	Connections []ManagedConnection `json:"connections"`
	// Next asks for the part of the list after this one, or is nil.
	Next *string `json:"next"`
}

// ManagedConnection is what administrators need to know of a connection:
// that it exists and in which state.
type ManagedConnection struct {
	ID string `json:"id"`
	// Own is whether it is the reader's, who then is no administrator of
	// it.
	Own        bool                    `json:"own"`
	Owner      string                  `json:"owner"`
	Account    string                  `json:"account"`
	State      service.ConnectionState `json:"state"`
	DisabledBy *service.Party          `json:"disabledBy"`
	CreatedAt  time.Time               `json:"createdAt"`
	CheckedAt  time.Time               `json:"checkedAt"`
}

// Timeline is a part of a timeline of an account.
type Timeline struct {
	Name  service.TimelineName `json:"name"`
	Notes api.NotePage         `json:"notes"`
	// First is whether the timeline begins with this part.
	First bool `json:"first"`
}

// HashtagNotes is a part of the notes with a hashtag.
type HashtagNotes struct {
	// Hashtag is its name, without "#".
	Hashtag string       `json:"hashtag"`
	Notes   api.NotePage `json:"notes"`
	// First is whether the list begins with this part.
	First bool `json:"first"`
}

// NoteThread is the page of a note, with what surrounds it.
type NoteThread struct {
	Thread api.Thread `json:"thread"`
	// First is whether the replies begin with these.
	First bool `json:"first"`
}

// UserProfile is the page of a user of Misskey, with a part of their notes.
type UserProfile struct {
	Profile api.Profile  `json:"profile"`
	Notes   api.NotePage `json:"notes"`
	// WithReplies is whether the notes include replies to others.
	WithReplies bool `json:"withReplies"`
	// First is whether the notes begin with this part.
	First bool `json:"first"`
}

// NoteReactions is a note with those who reacted to it.
type NoteReactions struct {
	Note api.Note `json:"note"`
	// Reaction is the one with which they did, as the note names it, or empty
	// for all.
	Reaction string                     `json:"reaction"`
	Users    api.Page[api.UserReaction] `json:"users"`
	// First is whether the list begins with this part.
	First bool `json:"first"`
}

// UserList is a part of the followers of a user, or of those the user
// follows.
type UserList struct {
	Profile api.Profile              `json:"profile"`
	List    service.FollowList       `json:"list"`
	Users   api.Page[api.ListedUser] `json:"users"`
	// Hidden means that the user does not let the account see the list.
	Hidden bool `json:"hidden"`
	// First is whether the list begins with this part.
	First bool `json:"first"`
}

// FollowRequests is a part of the requests to follow the account.
type FollowRequests struct {
	Requests api.Page[api.FollowRequest] `json:"requests"`
	// First is whether the list begins with this part.
	First bool `json:"first"`
}

// Notifications is a part of the notifications of an account. Loading it
// marks none as read.
type Notifications struct {
	Notifications api.NotificationPage `json:"notifications"`
	// First is whether they begin with this part.
	First bool `json:"first"`
}

// Compose is the page for writing a note with an account.
type Compose struct {
	Composer api.Composer `json:"composer"`
}

// Scheduled is the page of an account's scheduled posts. It is there in
// every state of the connection.
type Scheduled struct {
	Posts api.ScheduledPosts `json:"posts"`
}

// EditScheduled is the page for changing a scheduled post.
type EditScheduled struct {
	Post api.ScheduledPost `json:"post"`
	// Composer is nil if the post is in a state that does not allow it.
	Composer *api.Composer `json:"composer"`
	// Gone means that the note that it replies to or quotes cannot be read
	// any more, and the composer has none.
	Gone bool `json:"gone"`
	// All means that all that were scheduled together are changed.
	All bool `json:"all"`
}

// AccountUnusable is shown in place of every page of an account whose
// connection is disabled or has no valid key.
type AccountUnusable struct {
	Account Account `json:"account"`
	// DisabledBy is nil if the key is what is wrong.
	DisabledBy *service.Party `json:"disabledBy"`
}

// ServerProblem is shown in place of a page of an account if its Misskey
// server failed or refused what the page needs.
type ServerProblem struct {
	// Code and Message are those of the JSON API for the same problem.
	Code    string `json:"code"`
	Message string `json:"message"`
	// RetryAt is when the server allows it again, or nil if it did not
	// say or if that is not the problem.
	RetryAt *time.Time `json:"retryAt"`
}

// NotFound is shown for a URL that leads to nothing the reader may see.
type NotFound struct{}

// ServerError is shown if loading the page's data failed.
type ServerError struct{}

// PageName implements Data.
func (Front) PageName() string { return "front" }

// PageName implements Data.
func (Start) PageName() string { return "start" }

// PageName implements Data.
func (Columns) PageName() string { return "columns" }

// PageName implements Data.
func (Login) PageName() string { return "login" }

// PageName implements Data.
func (AccountSettings) PageName() string { return "account-settings" }

// PageName implements Data.
func (SystemSettings) PageName() string { return "system-settings" }

// PageName implements Data.
func (AdminUsers) PageName() string { return "admin-users" }

// PageName implements Data.
func (AdminNewUser) PageName() string { return "admin-new-user" }

// PageName implements Data.
func (AdminUser) PageName() string { return "admin-user" }

// PageName implements Data.
func (AdminAudit) PageName() string { return "admin-audit" }

// PageName implements Data.
func (ConnectionSettings) PageName() string { return "connection-settings" }

// PageName implements Data.
func (MiAuthReturn) PageName() string { return "miauth-return" }

// PageName implements Data.
func (AdminConnections) PageName() string { return "admin-connections" }

// PageName implements Data.
func (Timeline) PageName() string { return "timeline" }

// PageName implements Data.
func (HashtagNotes) PageName() string { return "hashtag" }

// PageName implements Data.
func (NoteThread) PageName() string { return "note" }

// PageName implements Data.
func (UserProfile) PageName() string { return "user-profile" }

// PageName implements Data.
func (NoteReactions) PageName() string { return "note-reactions" }

// PageName implements Data.
func (UserList) PageName() string { return "user-list" }

// PageName implements Data.
func (FollowRequests) PageName() string { return "follow-requests" }

// PageName implements Data.
func (Notifications) PageName() string { return "notifications" }

// PageName implements Data.
func (Compose) PageName() string { return "compose" }

// PageName implements Data.
func (Scheduled) PageName() string { return "scheduled" }

// PageName implements Data.
func (EditScheduled) PageName() string { return "edit-scheduled" }

// PageName implements Data.
func (AccountUnusable) PageName() string { return "account-unusable" }

// PageName implements Data.
func (ServerProblem) PageName() string { return "server-problem" }

// PageName implements Data.
func (NotFound) PageName() string { return "not-found" }

// PageName implements Data.
func (ServerError) PageName() string { return "server-error" }

// View is everything React needs to show a page. The document embeds it,
// the renderer receives it, and later navigation fetches it.
type View struct {
	Theme Theme `json:"theme"`
	// User is who is logged in, or nil. The header shows it.
	User *Reader `json:"user"`
	Page Page    `json:"page"`
	// Account is the one whose page it is, or nil.
	Account *Account `json:"account"`
	// Accounts are those of the user, the oldest first.
	Accounts []Account `json:"accounts"`
	// Advanced is whether the reader has turned advanced mode on in this
	// browser.
	Advanced bool `json:"advanced,omitempty"`
}

// Account is an account on some server that the reader has connected.
type Account struct {
	// ID is that of the connection. What the browser keeps for an account
	// is stored under it.
	ID string `json:"id"`
	// Address is <user>@<host>.
	Address string `json:"address"`
	// UserID is the id of the account on its server.
	UserID      string `json:"userId"`
	DisplayName string `json:"displayName"` // may be empty
	AvatarURL   string `json:"avatarUrl"`   // may be empty
	// ScheduledProblems is how many scheduled posts have failed or are
	// unknown, and wait for the reader's decision.
	ScheduledProblems int `json:"scheduledProblems"`
	// Can says what mikao can do with the account. Pages go by it, and do not
	// know what the server runs.
	Can service.Abilities `json:"can"`
	// Lacks has the permissions for which the server has to be asked for
	// another approval first. If mikao cannot know that, it is empty.
	Lacks []misskey.Permission    `json:"lacks"`
	State service.ConnectionState `json:"state"`
}

// Reader is what every page knows about the user who looks at it.
type Reader struct {
	Name string `json:"name"`
	// Administration has the parts of it the reader may use, if any.
	Administration []AdminSection `json:"administration"`
}

// AdminSection is a part of the administration.
type AdminSection struct {
	Path  string `json:"path"`
	Label string `json:"label"`
}

// Page is a page's data under its name.
type Page struct {
	Name string `json:"name"`
	Data Data   `json:"data"`
}

// NewView returns the view showing data, without accounts.
func NewView(theme Theme, user *Reader, data Data) View {
	return View{Theme: theme, User: user, Page: Page{Name: data.PageName(), Data: data}, Accounts: []Account{}}
}

// Theme is the reader's choice of colours.
type Theme string

// The themes. ThemeSystem follows the browser's setting.
const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

// Values implements enum.
func (Theme) Values() []string {
	return []string{string(ThemeSystem), string(ThemeLight), string(ThemeDark)}
}
