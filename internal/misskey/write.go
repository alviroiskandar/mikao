package misskey

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"time"
)

func (c *Client) write(ctx context.Context, endpoint string, params any) error {
	return c.do(ctx, request{endpoint: endpoint, params: params, write: true})
}

// NewNote is a note to post: with a text, files or a poll, a quote if it
// has a RenoteID as well, or a renote if it has nothing else.
type NewNote struct {
	Text string `json:"text,omitempty"`
	CW   string `json:"cw,omitempty"`
	// Visibility is required.
	Visibility     Visibility `json:"visibility"`
	VisibleUserIDs []string   `json:"visibleUserIds,omitempty"`
	LocalOnly      bool       `json:"localOnly"`
	// SearchableBy is for servers that have it. Their default is public.
	SearchableBy Searchability `json:"searchableBy,omitempty"`
	ReplyID      string        `json:"replyId,omitempty"`
	RenoteID     string        `json:"renoteId,omitempty"`
	FileIDs      []string      `json:"fileIds,omitempty"`
	Poll         *NewPoll      `json:"poll,omitempty"`

	// What follows is for servers of other kinds. Misskey is not told.

	// Key is the same for the same note, and never for another one.
	Key string `json:"-"`
	// Sensitive is about all files, where a file has no mark of its own.
	Sensitive bool   `json:"-"`
	Language  string `json:"-"`
}

// NewPoll is a poll to post.
type NewPoll struct {
	Choices  []string
	Multiple bool
	// ExpiresAt is zero for a poll without an end.
	ExpiresAt time.Time
	// OpenFor is the same as a duration, which Misskey does not take.
	OpenFor time.Duration
}

// MarshalJSON gives the form Misskey expects, with the time as a number.
func (p NewPoll) MarshalJSON() ([]byte, error) {
	var expiresAt *int64
	if !p.ExpiresAt.IsZero() {
		ms := p.ExpiresAt.UnixMilli()
		expiresAt = &ms
	}
	return json.Marshal(struct {
		Choices   []string `json:"choices"`
		Multiple  bool     `json:"multiple"`
		ExpiresAt *int64   `json:"expiresAt"`
	}{p.Choices, p.Multiple, expiresAt})
}

// CreateNote posts a note, a quote or a renote. If Misskey made the note
// but described it in a way mikao does not understand, possibly only the
// ID is set.
func (c *Client) CreateNote(ctx context.Context, n NewNote) (Note, error) {
	if n.Visibility == "" {
		// Misskey would make it public.
		return Note{}, errors.New("notes/create: no visibility given")
	}
	var answer struct {
		CreatedNote Note `json:"createdNote"`
	}
	err := c.do(ctx, request{endpoint: "notes/create", params: n, write: true, decode: func(data []byte) error {
		return created(data, &answer, &answer.CreatedNote.ID)
	}})
	return answer.CreatedNote, err
}

// created decodes the answer to a write into v. An ID proves that the
// write succeeded, so nothing else in the answer may make it look like a
// failure.
func created(data []byte, v any, id *string) error {
	err := json.Unmarshal(data, v)
	switch {
	case *id != "":
		return nil
	case err != nil:
		return decodeError(err)
	default:
		return errors.New("the answer lacks essential fields")
	}
}

// DeleteNote deletes a note of the account. It is also how to take back a
// renote, by the ID of the renote itself: notes/unrenote, which takes that
// of the original, would delete the account's quotes of it too. Misskey
// allows one call a second.
func (c *Client) DeleteNote(ctx context.Context, id string) error {
	return c.write(ctx, "notes/delete", noteID{id})
}

// React adds a reaction to a note: an emoji, or ":name:" for a custom one
// of the server. Misskey replaces one it cannot use with a heart. The code
// is ALREADY_REACTED if the account has the same reaction there already;
// another one is replaced.
func (c *Client) React(ctx context.Context, id, reaction string) error {
	return c.write(ctx, "notes/reactions/create", struct {
		noteID
		Reaction string `json:"reaction"`
	}{noteID{id}, reaction})
}

// Unreact removes the account's reaction to a note. Misskey allows one
// call in three seconds.
func (c *Client) Unreact(ctx context.Context, id string) error {
	return c.write(ctx, "notes/reactions/delete", noteID{id})
}

// Vote votes for the choice with this index in the poll of a note. If the
// poll allows several choices, each is a vote of its own.
func (c *Client) Vote(ctx context.Context, id string, choice int) error {
	return c.write(ctx, "notes/polls/vote", struct {
		noteID
		Choice int `json:"choice"`
	}{noteID{id}, choice})
}

// Follow follows a user, or asks to if the user approves followers.
// Misskey does not say which it was; UserByID does.
func (c *Client) Follow(ctx context.Context, id string) error {
	return c.write(ctx, "following/create", userID{id})
}

// Unfollow stops following a user.
func (c *Client) Unfollow(ctx context.Context, id string) error {
	return c.write(ctx, "following/delete", userID{id})
}

// AcceptFollowRequest lets a user follow the account.
func (c *Client) AcceptFollowRequest(ctx context.Context, id string) error {
	return c.write(ctx, "following/requests/accept", userID{id})
}

// RejectFollowRequest turns down a user's request to follow the account.
func (c *Client) RejectFollowRequest(ctx context.Context, id string) error {
	return c.write(ctx, "following/requests/reject", userID{id})
}

// CancelFollowRequest takes back the account's request to follow a user.
func (c *Client) CancelFollowRequest(ctx context.Context, id string) error {
	return c.write(ctx, "following/requests/cancel", userID{id})
}

// MarkNotificationsRead marks all notifications as read, also those that
// nobody has seen yet: Misskey cannot do it for a part of them. It answers
// a moment before it has done so.
func (c *Client) MarkNotificationsRead(ctx context.Context) error {
	return c.write(ctx, "notifications/mark-all-as-read", nil)
}

// RevokeKey makes the client's key invalid. ErrKeyRefused means that it
// was already.
func (c *Client) RevokeKey(ctx context.Context) error {
	return c.do(ctx, request{
		endpoint: "i/revoke-token", params: map[string]string{"token": c.key.Reveal()}, write: true, urgent: true,
	})
}

// Approval is the answer to a MiAuth request.
type Approval struct {
	// OK is false if the request was not approved, or if its key was
	// collected before. The rest is empty then.
	OK   bool
	Key  Key
	User UserDetail
}

// CheckMiAuth collects the key of a MiAuth session, which the server gives
// out only once. So this counts as a write: after ErrOutcomeUnknown the
// key may be lost, and the user has to begin again. It sends no key.
func (c *Client) CheckMiAuth(ctx context.Context, session string) (Approval, error) {
	var a Approval
	err := c.do(ctx, request{
		// The session is as good as the key, so it stays out of errors.
		endpoint: "miauth/check",
		path:     "miauth/" + url.PathEscape(session) + "/check",
		write:    true, anonymous: true,
		decode: func(data []byte) error {
			var answer struct {
				OK    *bool      `json:"ok"`
				Token string     `json:"token"`
				User  UserDetail `json:"user"`
			}
			if err := json.Unmarshal(data, &answer); err != nil && answer.Token == "" {
				return decodeError(err)
			}
			if answer.OK == nil || *answer.OK != (answer.Token != "") {
				return errors.New("the answer lacks essential fields")
			}
			a = Approval{OK: *answer.OK, Key: NewKey(answer.Token), User: answer.User}
			return nil
		},
	})
	return a, err
}
