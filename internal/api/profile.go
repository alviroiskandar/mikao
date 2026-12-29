package api

import (
	"cmp"
	"time"

	"mikao/internal/misskey"
	"mikao/internal/richtext"
	"mikao/internal/service"
)

// Profile is a user of Misskey as an account sees them. All text in it is
// written by strangers, and so is every URL but SettingsURL.
type Profile struct {
	// User has the emoji of all texts of the profile.
	User MisskeyUser `json:"user"`
	// Acct is the name to give to mikao: "bob", or "bob@host" for a user of
	// another server.
	Acct string `json:"acct"`
	// Self means that it is the account itself. Relation is null then.
	Self     bool      `json:"self"`
	Relation *Relation `json:"relation"`

	Description string         `json:"description"` // in MFM, Misskey's markup
	Fields      []ProfileField `json:"fields"`
	Location    string         `json:"location"`
	Birthday    string         `json:"birthday"` // YYYY-MM-DD, or empty
	BannerURL   string         `json:"bannerUrl"`
	// URL is the profile's page on the server it comes from, or empty.
	URL string `json:"url"`
	// CreatedAt is when the user registered. For a user of another server
	// it is when the account's server first heard of them.
	CreatedAt *time.Time `json:"createdAt"`

	// Locked means that the user approves who follows them.
	Locked    bool `json:"locked"`
	Suspended bool `json:"suspended"`
	// Moved means that the user goes on with another account, which is
	// MovedTo unless the server does not describe it.
	Moved   bool         `json:"moved"`
	MovedTo *MisskeyUser `json:"movedTo"`

	NotesCount int `json:"notesCount"`
	// The counts are null if the user hides them, and the lists, from the
	// account.
	FollowersCount *int `json:"followersCount"`
	FollowingCount *int `json:"followingCount"`

	// FollowRequests means that somebody waits for the account to answer.
	// It is false for others.
	FollowRequests bool `json:"followRequests"`
	// SettingsURL is where the account edits its profile, or empty for
	// others.
	SettingsURL string `json:"settingsUrl"`

	// Content is Description as a tree, like that of Note.
	Content []richtext.ContentNode `json:"content,omitzero"`
	// Address is the name by which other servers know a user of the account's
	// server, if that has another host than its pages. Only the server says
	// so.
	Address string `json:"address,omitzero"`
}

// ProfileField is a row of the table in a profile.
type ProfileField struct {
	Name  string `json:"name"`
	Value string `json:"value"` // in MFM
	// Content is Value as a tree, like that of Note.
	Content *[]richtext.ContentNode `json:"content,omitzero"`
	// VerifiedAt is when the server saw that the page behind the link names
	// the user, too.
	VerifiedAt *time.Time `json:"verifiedAt,omitzero"`
}

// Relation is how an account and a user stand.
type Relation struct {
	Following bool `json:"following"` // the account follows the user
	Requested bool `json:"requested"` // the account asks to follow the user
	Followed  bool `json:"followed"`  // the user follows the account
	Requests  bool `json:"requests"`  // the user asks to follow the account
	Blocking  bool `json:"blocking"`  // the account blocks the user
	Blocked   bool `json:"blocked"`   // the user blocks the account
	Muted     bool `json:"muted"`     // the account mutes the user
	// ServerBlocked means that the account blocks the server of the user. Not
	// every server knows that.
	ServerBlocked bool `json:"serverBlocked,omitzero"`
}

// NewProfile presents a profile that internal/service returned.
func NewProfile(p service.Profile) Profile {
	u := p.User
	result := Profile{
		User:           NewMisskeyUser(u.User),
		Acct:           p.Name.String(),
		Self:           p.Self,
		Relation:       newRelation(u),
		Description:    u.Description,
		Fields:         []ProfileField{},
		Location:       u.Location,
		Birthday:       u.Birthday,
		BannerURL:      u.BannerURL,
		URL:            cmp.Or(u.URL, u.URI),
		Locked:         u.IsLocked,
		Suspended:      u.IsSuspended,
		Moved:          u.MovedTo != "",
		NotesCount:     max(u.NotesCount, 0),
		FollowersCount: visibleCount(u, u.FollowersCount, u.FollowersVisibility, p.Self),
		FollowingCount: visibleCount(u, u.FollowingCount, u.FollowingVisibility, p.Self),
		FollowRequests: p.Self && u.HasFollowRequests,
		SettingsURL:    p.SettingsURL,
	}
	if p.Self {
		result.Relation = nil
	}
	for i, f := range u.Fields {
		field := ProfileField{Name: f.Name, Value: f.Value}
		if u.Extra != nil && i < len(u.Extra.Fields) {
			field.Content = &u.Extra.Fields[i].Value
			field.VerifiedAt = optionalTime(u.Extra.Fields[i].VerifiedAt)
		}
		result.Fields = append(result.Fields, field)
	}
	if u.Extra != nil {
		result.Content, result.Address = u.Extra.Description, u.Extra.Address
	}
	if !u.CreatedAt.IsZero() {
		at := u.CreatedAt.UTC()
		result.CreatedAt = &at
	}
	if p.MovedTo != nil {
		next := NewMisskeyUser(*p.MovedTo)
		result.MovedTo = &next
	}
	return result
}

func newRelation(u misskey.UserDetail) *Relation {
	if u.IsFollowing == nil {
		return nil
	}
	return &Relation{
		Following: *u.IsFollowing, Requested: u.HasPendingRequestFromMe,
		Followed: u.IsFollowed, Requests: u.HasPendingRequestToMe,
		Blocking: u.IsBlocking, Blocked: u.IsBlocked, Muted: u.IsMuted,
		ServerBlocked: u.Extra != nil && u.Extra.ServerBlocked,
	}
}

// visibleCount returns nil for a count that the user hides, for which
// Misskey sends 0. It sends the count to moderators all the same.
func visibleCount(u misskey.UserDetail, count int, visibility string, self bool) *int {
	hidden := visibility == "private" || visibility == "followers" && (u.IsFollowing == nil || !*u.IsFollowing)
	if hidden && !self && count <= 0 {
		return nil
	}
	count = max(count, 0)
	return &count
}

// ListedUser is a user in a list of followers or followed users.
type ListedUser struct {
	User MisskeyUser `json:"user"`
	// Relation is null for the account itself.
	Relation *Relation `json:"relation"`
}

// NewListedUser presents a user of such a list.
func NewListedUser(u misskey.UserDetail) ListedUser {
	return ListedUser{NewMisskeyUser(u.User), newRelation(u)}
}

// FollowRequest is a request to follow an account.
type FollowRequest struct {
	User MisskeyUser `json:"user"`
}

// NewFollowRequest presents the request of a user.
func NewFollowRequest(u misskey.User) FollowRequest { return FollowRequest{NewMisskeyUser(u)} }

// FollowChange is what following or unfollowing somebody led to.
type FollowChange struct {
	// Profile is that of the user after the change. It is null if the
	// change was made but the profile could not be read.
	Profile *Profile `json:"profile"`
}

// NewFollowChange presents what the service returned after a change.
func NewFollowChange(p *service.Profile) FollowChange {
	if p == nil {
		return FollowChange{}
	}
	shown := NewProfile(*p)
	return FollowChange{&shown}
}

// AnsweredRequest is the request of a user that was answered.
type AnsweredRequest struct {
	Acct     string `json:"acct"` // as in Profile
	Accepted bool   `json:"accepted"`
}

// NewAnsweredRequest presents the answer to the request of a user.
func NewAnsweredRequest(user service.UserName, accepted bool) AnsweredRequest {
	return AnsweredRequest{user.String(), accepted}
}

// UserPhotos has the URLs of the photos of users by their ids. Users without a
// photo, and those whom the server does not know, are missing.
type UserPhotos struct {
	Items map[string]string `json:"items"`
}
