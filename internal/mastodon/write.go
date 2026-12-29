package mastodon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"slices"
)

// NewStatus is a post to make. What it does not say follows the settings of the
// account, unseen, so CreateStatus says all but one thing: who may quote it.
type NewStatus struct {
	// Key is the same for the same post, and never for another one. The server
	// answers a second request with the same key, for an hour, without making
	// another post: 5.0 with the first one, 4.7 with the status 500. It
	// remembers the key only after it has made the post, so that this proves
	// nothing.
	Key  string
	Text string
	// SpoilerText is the content warning. Mastodon takes it for the text if
	// there is none.
	SpoilerText string
	Visibility  Visibility // required
	Sensitive   bool       // about the files
	// Language is a code such as "en". If it is empty or none that the server
	// knows, the settings of the account decide.
	Language       string
	InReplyToID    string
	QuotedStatusID string
	MediaIDs       []string
	Poll           *NewPoll
	// AllowedMentions are the ids of the users whom the text may name. If it
	// names somebody else, nothing is posted, and Error.Unexpected has them.
	// With nil, it may name anybody. Mastodon does not document this.
	AllowedMentions []string
}

// NewPoll is a poll to post. Every poll ends.
type NewPoll struct {
	Options   []string `json:"options"`
	Multiple  bool     `json:"multiple"`
	ExpiresIn int      `json:"expires_in"` // in seconds
}

// CreateStatus posts, a quote if there is a QuotedStatusID. If the server
// describes the post in a way that cannot be understood, possibly only the ID
// is set.
func (c *Client) CreateStatus(ctx context.Context, n NewStatus) (Status, error) {
	r := request{method: http.MethodPost, path: "/api/v1/statuses", change: true, key: n.Key}
	if n.Visibility == "" {
		return Status{}, &Error{Call: r.call(), Kind: ErrRefused, Detail: "no visibility given; nothing was sent"}
	}
	params := map[string]any{
		"status": n.Text, "spoiler_text": n.SpoilerText, "visibility": n.Visibility, "sensitive": n.Sensitive,
	}
	for name, value := range map[string]string{
		"language": n.Language, "in_reply_to_id": n.InReplyToID, "quoted_status_id": n.QuotedStatusID,
	} {
		if value != "" {
			params[name] = value
		}
	}
	if len(n.MediaIDs) > 0 {
		params["media_ids"] = n.MediaIDs
	}
	if n.Poll != nil {
		params["poll"] = n.Poll
	}
	if n.AllowedMentions != nil {
		params["allowed_mentions"] = n.AllowedMentions
	}
	r.params = params
	return c.makeStatus(ctx, r)
}

// Reblog boosts a post. If the account has done so already, it returns that
// boost, whatever its visibility is.
func (c *Client) Reblog(ctx context.Context, id string, v Visibility) (Status, error) {
	r, err := about("/api/v1/statuses/:id/reblog", id)
	if err != nil {
		return Status{}, err
	}
	r.method, r.change, r.form = http.MethodPost, true, url.Values{"visibility": {string(v)}}
	if v == "" {
		return Status{}, &Error{Call: r.call(), Kind: ErrRefused, Detail: "no visibility given; nothing was sent"}
	}
	return c.makeStatus(ctx, r)
}

func (c *Client) makeStatus(ctx context.Context, r request) (Status, error) {
	var made Status
	r.decode = func(a answer) error { return created(a.body, &made, &made.ID) }
	err := c.do(ctx, r)
	return made, err
}

// created decodes the answer to a change into v. An id proves that the
// change was made, so nothing else in the answer may make it look like a
// failure.
func created(data []byte, v any, id *string) error {
	err := json.Unmarshal(data, v)
	switch {
	case isID(*id):
		return nil
	case err != nil:
		return decodeError(err)
	}
	return errors.New("the answer lacks essential fields")
}

// Unreblog takes back the boost of a post, by the id of the post and not of
// the boost. It is no error if there is none. It returns the post as it is
// then.
func (c *Client) Unreblog(ctx context.Context, id string) (Status, error) {
	return c.changeStatus(ctx, "/api/v1/statuses/:id/unreblog", id)
}

// Favourite marks a post. It is no error if the account has done so already.
// It returns the post as it is then.
func (c *Client) Favourite(ctx context.Context, id string) (Status, error) {
	return c.changeStatus(ctx, "/api/v1/statuses/:id/favourite", id)
}

// Unfavourite is the opposite of Favourite. The server does it a moment after
// it has answered, so only what this returns tells how the post is then.
func (c *Client) Unfavourite(ctx context.Context, id string) (Status, error) {
	return c.changeStatus(ctx, "/api/v1/statuses/:id/unfavourite", id)
}

func (c *Client) changeStatus(ctx context.Context, path, id string) (Status, error) {
	r, err := about(path, id)
	if err != nil {
		return Status{}, err
	}
	r.method, r.change = http.MethodPost, true
	return c.makeStatus(ctx, r)
}

// DeleteStatus deletes a post of the account with its files, or a boost by its
// own id. The server allows 30 in half an hour.
func (c *Client) DeleteStatus(ctx context.Context, id string) error {
	r, err := about("/api/v1/statuses/:id", id)
	if err != nil {
		return err
	}
	// Without this, it keeps the files for a while, for writing the post anew.
	r.method, r.change, r.query = http.MethodDelete, true, url.Values{"delete_media": {"true"}}
	return c.do(ctx, r)
}

// Vote votes in a poll, for all options with these indexes at once, or for
// none if one of them is not possible. If the poll allows several, the account
// can add others later. It cannot vote in its own polls.
func (c *Client) Vote(ctx context.Context, pollID string, choices []int) error {
	r, err := about("/api/v1/polls/:id/votes", pollID)
	if err != nil {
		return err
	}
	r.method, r.change, r.params = http.MethodPost, true, map[string]any{"choices": choices}
	return c.do(ctx, r)
}

// Preferences are the settings of the account for new posts. Mastodon takes
// them for what a post does not say.
type Preferences struct {
	Visibility Visibility `json:"posting:default:visibility"`
	Sensitive  bool       `json:"posting:default:sensitive"`
	// Language is never empty: without a setting, it is that of the pages.
	Language string `json:"posting:default:language"`
}

func (p Preferences) valid() bool { return p.Visibility != "" }

// Preferences returns those of the account.
func (c *Client) Preferences(ctx context.Context) (Preferences, error) {
	return readOne[Preferences](ctx, c, request{path: "/api/v1/preferences"})
}

// accountsAtOnce is how many users the server gives in one answer.
const accountsAtOnce = 40

// Accounts returns those of the users who exist, in no certain order. It makes
// a call for each 40.
func (c *Client) Accounts(ctx context.Context, ids []string) ([]Account, error) {
	found := []Account{}
	for part := range slices.Chunk(ids, accountsAtOnce) {
		p, err := readPage[Account](ctx, c, request{path: "/api/v1/accounts", query: url.Values{"id[]": part}})
		if err != nil {
			return nil, err
		}
		found = append(found, p.Items...)
	}
	return found, nil
}
