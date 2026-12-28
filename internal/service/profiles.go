package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"uuid"

	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// UserName names a user of Misskey as seen from an account.
type UserName struct {
	Username string
	// Host is empty for users of the account's server.
	Host string
}

// String returns the one way in which mikao writes the name: "bob" or
// "bob@misskey.example".
func (n UserName) String() string {
	if n.Host == "" {
		return n.Username
	}
	return n.Username + "@" + n.Host
}

// remoteUsernamePattern is what Misskey accepts from other servers, whose
// names can have more characters than its own.
var remoteUsernamePattern = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_])?$`)

// ParseUserName reads the name of a user, with or without a leading "@".
// ownHost is that of the account, whose users are written without it.
// Upper and lower case of the username stay; only the server knows how its
// user writes it.
func ParseUserName(text, ownHost string) (UserName, error) {
	const maxUsername = 128
	username, host, hasHost := strings.Cut(strings.TrimPrefix(text, "@"), "@")
	if len(username) > maxUsername || !remoteUsernamePattern.MatchString(username) {
		return UserName{}, errUserName
	}
	if !hasHost {
		return UserName{Username: username}, nil
	}
	host, err := netguard.NormalizeHost(host)
	if err != nil {
		return UserName{}, errUserName
	}
	if host == ownHost {
		host = ""
	}
	return UserName{username, host}, nil
}

var errUserName = &InputError{"user", "must be a name, or <name>@<host>"}

// UserRef says whom an operation is about: by the id, or by the name if
// there is no id. Finding the id of a name takes a call to the server,
// unless its answer is cached.
type UserRef struct {
	ID   string
	Name UserName
}

func (r UserRef) check() error {
	switch {
	case r.ID == "" && r.Name.Username == "":
		return errUserName
	case r.ID != "" && !remoteIDPattern.MatchString(r.ID):
		return &InputError{"user", "is not the id of a user"}
	}
	return nil
}

func (a *activeAccount) userID(ctx context.Context, r UserRef) (string, error) {
	if r.ID != "" {
		return r.ID, nil
	}
	user, err := a.profileNamed(ctx, r.Name)
	return user.ID, err
}

// profileNamed asks in lower case, which is the same to Misskey, so that
// every spelling finds the same cached answer.
func (a *activeAccount) profileNamed(ctx context.Context, n UserName) (misskey.UserDetail, error) {
	user, err := a.profileByName(ctx, strings.ToLower(n.Username), n.Host)
	return user, explainUserError(err)
}

// explainUserError adds what a refusal means that Misskey has a code for.
func explainUserError(err error) error {
	reason, ok := map[string]error{
		"FAILED_TO_RESOLVE_REMOTE_USER": ErrUserUnresolved,
		"FORBIDDEN":                     ErrListHidden,
		"BLOCKED":                       ErrBlocked,
		"BLOCKING":                      ErrBlocking,
		"NO_FOLLOW_REQUEST":             ErrNoFollowRequest,
	}[codeOf(err)]
	if !ok {
		return err
	}
	return fmt.Errorf("%w: %w", reason, err)
}

// codeOf returns Misskey's own code for an error, or nothing.
func codeOf(err error) string {
	var refused *misskey.Error
	if errors.As(err, &refused) {
		return refused.Code
	}
	return ""
}

// Profile is a user as an account sees them.
type Profile struct {
	User misskey.UserDetail
	// Name is how mikao writes them, with the case that they use.
	Name UserName
	// Self means that it is the account itself.
	Self bool
	// MovedTo is the account that the user has moved to. It is nil if
	// User.MovedTo is empty or if the server does not describe it.
	MovedTo *misskey.User
	// SettingsURL is the page of the server where one edits one's own
	// profile. It is empty for others.
	SettingsURL string
}

// ReadProfile returns a user's profile. Following somebody by mikao shows
// at once, and what is changed elsewhere within a minute.
//
// It makes one call to the server, and another one for a user who has
// moved, or none if the answers are cached.
func (s *Service) ReadProfile(ctx context.Context, actor Actor, id uuid.UUID, name UserName) (Profile, error) {
	if err := (UserRef{Name: name}).check(); err != nil {
		return Profile{}, err
	}
	var p Profile
	err := s.useConnection(ctx, actor, id, ActionConnectionReadProfile, func(ctx context.Context, a *activeAccount) error {
		user, err := a.profileNamed(ctx, name)
		if err != nil {
			return err
		}
		p, err = a.present(ctx, user)
		return err
	})
	if err != nil {
		return Profile{}, err
	}
	return p, nil
}

// present completes a profile. The user is as profile returned them.
func (a *activeAccount) present(ctx context.Context, user misskey.UserDetail) (Profile, error) {
	name, err := ParseUserName(UserName{user.Username, user.Host}.String(), a.connection.Host)
	if err != nil || !remoteIDPattern.MatchString(user.ID) {
		// They stand in URLs and commands.
		return Profile{}, fmt.Errorf("the server describes a user in an unknown way: %w", misskey.ErrNotMisskey)
	}
	p := Profile{User: user, Name: name, Self: user.ID == a.connection.RemoteID}
	if p.Self {
		p.SettingsURL = a.origin.String() + "/settings/profile"
	}
	if user.MovedTo != "" && user.MovedTo != user.ID {
		next, err := a.profile(ctx, user.MovedTo)
		if errors.Is(err, misskey.ErrKeyRefused) {
			return Profile{}, err
		}
		if err == nil { // The profile is of use without it.
			p.MovedTo = &next.User
		}
	}
	var c completion
	c.profile(a, &p.User)
	if p.MovedTo != nil {
		c.user(p.MovedTo)
	}
	c.finish(ctx, a)
	return p, nil
}

// profile completes a profile, like user. The emoji are those of all its
// texts.
func (c *completion) profile(a *activeAccount, u *misskey.UserDetail) {
	if u.Host != "" {
		return
	}
	if u.URL == "" && u.URI == "" {
		u.URL = a.origin.String() + "/@" + url.PathEscape(u.Username)
	}
	texts := []string{u.Name, u.Description}
	for _, field := range u.Fields {
		texts = append(texts, field.Name, field.Value)
	}
	c.emojis(&u.Emojis, texts...)
}

// ReadUserNotes returns a part of the notes and renotes of a user. Without
// withReplies, it leaves out replies to others.
//
// It makes as many calls as ReadTimeline.
func (s *Service) ReadUserNotes(ctx context.Context, actor Actor, id uuid.UUID, user UserRef, withReplies bool, r NotesRequest) (NotePage, error) {
	if err := user.check(); err != nil {
		return NotePage{}, err
	}
	if _, err := r.paging(); err != nil {
		return NotePage{}, err
	}
	var page NotePage
	err := s.useConnection(ctx, actor, id, ActionConnectionReadProfile, func(ctx context.Context, a *activeAccount) error {
		userID, err := a.userID(ctx, user)
		if err != nil {
			return err
		}
		page, err = a.notes(ctx, r, following(func(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.Note], error) {
			answer, err := a.UserNotes(ctx, userID, withReplies, p)
			if !withReplies {
				answer.Items = withoutReplies(answer.Items)
			}
			return answer, err
		}))
		return err
	})
	if err != nil {
		return NotePage{}, err
	}
	return page, nil
}

// withoutReplies leaves out replies to others than the author. Misskey
// does so only for the newest notes, which it does not read from its
// database.
func withoutReplies(notes []misskey.Note) []misskey.Note {
	kept := []misskey.Note{}
	for _, n := range notes {
		if n.ReplyID == "" || n.Reply != nil && n.Reply.User.ID == n.User.ID {
			kept = append(kept, n)
		}
	}
	return kept
}

// FollowList names one of the two lists of users that a profile has.
type FollowList string

// The lists: who follows the user, and whom the user follows.
const (
	ListFollowers FollowList = "followers"
	ListFollowing FollowList = "following"
)

// FollowLists are both of them.
var FollowLists = []FollowList{ListFollowers, ListFollowing}

// Values returns FollowLists as text, for the TypeScript of the pages.
func (FollowList) Values() []string { return []string{string(ListFollowers), string(ListFollowing)} }

// usersPaging checks a request for a part of a list of users. Its default
// and its maximum are those of lists of notes.
func usersPaging(r PageRequest) (misskey.Paging, error) {
	p, err := NotesRequest{Limit: r.Limit}.paging()
	if err == nil && r.After != "" && !remoteIDPattern.MatchString(r.After) {
		err = errAfter
	}
	p.UntilID = r.After
	return p, err
}

// ReadFollows returns a part of the followers of a user or of those the
// user follows, the latest first. The error is ErrListHidden if the user
// does not let the account see them.
//
// It makes one call to the server.
func (s *Service) ReadFollows(ctx context.Context, actor Actor, id uuid.UUID, user UserRef, list FollowList, r PageRequest) (Page[misskey.UserDetail], error) {
	if err := user.check(); err != nil {
		return Page[misskey.UserDetail]{}, err
	}
	paging, err := usersPaging(r)
	if err != nil {
		return Page[misskey.UserDetail]{}, err
	}
	page := Page[misskey.UserDetail]{Items: []misskey.UserDetail{}}
	err = s.useConnection(ctx, actor, id, ActionConnectionReadProfile, func(ctx context.Context, a *activeAccount) error {
		userID, err := a.userID(ctx, user)
		if err != nil {
			return err
		}
		ask := a.Followers
		if list == ListFollowing {
			ask = a.Following
		}
		answer, err := ask(ctx, userID, paging)
		if err != nil {
			return explainUserError(err)
		}
		if err := a.checkAnswer(answer.Items); err != nil {
			return err
		}
		for _, f := range answer.Items {
			found := f.Follower
			if list == ListFollowing {
				found = f.Followee
			}
			if found != nil {
				page.Items = append(page.Items, *found)
			}
		}
		page.Next = nextOf(answer, paging)
		var c completion
		for i := range page.Items {
			c.user(&page.Items[i].User)
		}
		c.finish(ctx, a)
		return nil
	})
	if err != nil {
		return Page[misskey.UserDetail]{}, err
	}
	return page, nil
}

// nextOf returns what continues a list that Misskey does not shorten after
// it has read it: a page that is not full is the last one.
func nextOf[T any](answer misskey.Page[T], asked misskey.Paging) string {
	if len(answer.Items)+answer.Dropped < asked.Limit {
		return ""
	}
	return answer.Last
}
