package misskey

import (
	"context"
	"encoding/json"
)

func readOne[T element](ctx context.Context, c *Client, endpoint string, params any) (T, error) {
	var v T
	err := c.do(ctx, request{endpoint: endpoint, params: params, decode: func(data []byte) (err error) {
		v, err = decodeOne[T](data)
		return err
	}})
	return v, err
}

func readPage[T element](ctx context.Context, c *Client, endpoint string, params any) (Page[T], error) {
	var p Page[T]
	err := c.do(ctx, request{endpoint: endpoint, params: params, list: true, decode: func(data []byte) (err error) {
		p, err = decodePage[T](data)
		for i := range p.Items {
			if v, ok := any(&p.Items[i]).(interface{ forgetVotes() }); ok {
				v.forgetVotes()
			}
		}
		return err
	}})
	return p, err
}

// Meta describes the server. It needs no key.
func (c *Client) Meta(ctx context.Context) (Meta, error) {
	return readOne[Meta](ctx, c, "meta", map[string]bool{"detail": false})
}

// Emojis calls use with each of the server's custom emoji, and returns how
// many it could not understand. If there is an error, those that use has
// got mean nothing. It needs no key. Big servers have thousands.
func (c *Client) Emojis(ctx context.Context, use func(Emoji)) (dropped int, err error) {
	err = c.do(ctx, request{endpoint: "emojis", list: true, decode: func(data []byte) error {
		var answer struct {
			Emojis json.RawMessage `json:"emojis"`
		}
		err := json.Unmarshal(data, &answer)
		if err != nil {
			return decodeError(err)
		}
		_, dropped, err = eachElement(answer.Emojis, use)
		return err
	}})
	return dropped, err
}

// Me returns the account the key belongs to.
func (c *Client) Me(ctx context.Context) (Me, error) {
	return readOne[Me](ctx, c, "i", nil)
}

// HomeTimeline has the notes of the users the account follows.
func (c *Client) HomeTimeline(ctx context.Context, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/timeline", p)
}

// LocalTimeline has the public notes of the server's users. If the server
// or the account's roles turn it off, the code is LTL_DISABLED.
func (c *Client) LocalTimeline(ctx context.Context, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/local-timeline", p)
}

// SocialTimeline joins the home and local timelines. The code is
// STL_DISABLED if it is turned off.
func (c *Client) SocialTimeline(ctx context.Context, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/hybrid-timeline", p)
}

// GlobalTimeline has all public notes the server knows. The code is
// GTL_DISABLED if it is turned off.
func (c *Client) GlobalTimeline(ctx context.Context, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/global-timeline", p)
}

type noteID struct {
	NoteID string `json:"noteId"`
}

type userID struct {
	UserID string `json:"userId"`
}

// Note returns a note. One that the account may not read is no error: it
// has IsHidden set.
func (c *Client) Note(ctx context.Context, id string) (Note, error) {
	return readOne[Note](ctx, c, "notes/show", noteID{id})
}

// NoteChildren returns the replies to a note and its quotes.
func (c *Client) NoteChildren(ctx context.Context, id string, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/children", struct {
		noteID
		Paging
	}{noteID{id}, p})
}

// NoteConversation returns the notes that a note replies to, the nearest
// one first, after leaving out offset of them.
func (c *Client) NoteConversation(ctx context.Context, id string, limit, offset int) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/conversation", struct {
		noteID
		Limit  int `json:"limit,omitempty"`
		Offset int `json:"offset"`
	}{noteID{id}, limit, offset})
}

// NoteReactions returns who reacted to a note, the latest first, with a certain
// reaction or, if that is empty, with any. Users are missing whom the server
// does not know, and on some servers those whom the account mutes or blocks.
// Older servers do not look whether the account may see the note.
func (c *Client) NoteReactions(ctx context.Context, id, reaction string, p Paging) (Page[NoteReaction], error) {
	return readPage[NoteReaction](ctx, c, "notes/reactions", struct {
		noteID
		Type string `json:"type,omitempty"`
		Paging
	}{noteID{id}, reaction, p})
}

// PopularHashtags returns those that most users have used within the last hours,
// the most popular first. Misskey names 10.
func (c *Client) PopularHashtags(ctx context.Context) ([]Hashtag, error) {
	p, err := readPage[Hashtag](ctx, c, "hashtags/trend", struct{}{})
	return p.Items, err
}

// MaxHashtag is how long the name of a hashtag can be, in UTF-16 code units.
const MaxHashtag = 128

// HashtagNotes returns the notes with a hashtag that the account may see.
func (c *Client) HashtagNotes(ctx context.Context, tag string, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "notes/search-by-tag", struct {
		Tag string `json:"tag"`
		Paging
	}{tag, p})
}

// UserByID returns a user's profile.
func (c *Client) UserByID(ctx context.Context, id string) (UserDetail, error) {
	return readOne[UserDetail](ctx, c, "users/show", userID{id})
}

// UserByName returns a user's profile. The host is empty for a user of
// this server. The server looks up remote users it does not know yet; the
// code is FAILED_TO_RESOLVE_REMOTE_USER if it cannot.
func (c *Client) UserByName(ctx context.Context, username, host string) (UserDetail, error) {
	params := map[string]string{"username": username}
	if host != "" {
		params["host"] = host
	}
	return readOne[UserDetail](ctx, c, "users/show", params)
}

// SearchUsers finds users whose names begin with username, those whom the
// account follows first. The host is the beginning of one, "." for this server,
// or empty for all. It asks no other server.
func (c *Client) SearchUsers(ctx context.Context, username, host string, limit int) ([]User, error) {
	page, err := readPage[User](ctx, c, "users/search-by-username-and-host", struct {
		Username string `json:"username"`
		Host     string `json:"host,omitempty"`
		Limit    int    `json:"limit"`
		Detail   bool   `json:"detail"`
	}{username, host, limit, false})
	return page.Items, err
}

// UserNotes returns the notes of a user, renotes included. Without
// withReplies, Misskey leaves out most replies to others, but not all: it
// does not filter what it has to read from its database.
func (c *Client) UserNotes(ctx context.Context, id string, withReplies bool, p Paging) (Page[Note], error) {
	return readPage[Note](ctx, c, "users/notes", struct {
		userID
		WithReplies bool `json:"withReplies"`
		Paging
	}{userID{id}, withReplies, p})
}

// Followers returns who follows a user. The code is FORBIDDEN if the user
// hides them from the account. The IDs for paging are those of the
// entries, not of the users.
func (c *Client) Followers(ctx context.Context, id string, p Paging) (Page[Following], error) {
	return c.followings(ctx, "users/followers", id, p)
}

// Following returns whom a user follows; see Followers.
func (c *Client) Following(ctx context.Context, id string, p Paging) (Page[Following], error) {
	return c.followings(ctx, "users/following", id, p)
}

func (c *Client) followings(ctx context.Context, endpoint, id string, p Paging) (Page[Following], error) {
	return readPage[Following](ctx, c, endpoint, struct {
		userID
		Paging
	}{userID{id}, p})
}

// FollowRequests returns the requests to follow the account.
func (c *Client) FollowRequests(ctx context.Context, p Paging) (Page[FollowRequest], error) {
	return readPage[FollowRequest](ctx, c, "following/requests/list", p)
}

// Notifications returns the account's notifications. They stay unread; see
// MarkNotificationsRead. An answer can be empty although there are more:
// Misskey leaves out some after it has counted them, such as follow requests
// that were answered. It allows 30 calls in 30 seconds.
//
// i/notifications-grouped joins similar ones, but gives a group the id of
// its oldest member, so one could not tell what is newer than an answer.
func (c *Client) Notifications(ctx context.Context, p Paging) (Page[Notification], error) {
	return readPage[Notification](ctx, c, "i/notifications", struct {
		Paging
		MarkAsRead bool `json:"markAsRead"` // Misskey's default is true
	}{Paging: p})
}
