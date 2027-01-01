package mastodon

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"mikao/internal/netguard"
)

// about returns the request for something with an id, whose place in the
// path is ":id".
func about(path, id string) (request, error) {
	r := request{path: strings.Replace(path, ":id", id, 1), name: path}
	if !isID(id) {
		return r, &Error{Call: r.call(), Kind: ErrNotFound, Detail: "this is no id; nothing was sent"}
	}
	return r, nil
}

// Emojis calls use with each of the server's custom emoji, and returns how
// many it could not understand. If there is an error, those that use has
// got mean nothing. Some servers answer only with a token.
func (c *Client) Emojis(ctx context.Context, use func(Emoji)) (dropped int, err error) {
	err = c.do(ctx, request{path: "/api/v1/custom_emojis", list: true, decode: func(a answer) (err error) {
		dropped, err = eachElement(a.body, use)
		return err
	}})
	return dropped, err
}

// HomeTimeline has the posts of the users the account follows. Mastodon
// keeps 800 of them; there is nothing before.
func (c *Client) HomeTimeline(ctx context.Context, p Paging) (Page[Status], error) {
	return readPage[Status](ctx, c, request{path: "/api/v1/timelines/home", query: p.query()})
}

// PublicTimeline has the public posts that the server knows, or only those
// of its own users if local is true. It has no replies and no boosts. It is
// empty if the server has turned it off; Instance tells.
func (c *Client) PublicTimeline(ctx context.Context, local bool, p Paging) (Page[Status], error) {
	q := p.query()
	if local {
		q.Set("local", "true")
	}
	return readPage[Status](ctx, c, request{path: "/api/v1/timelines/public", query: q})
}

// TagTimeline has the posts with a hashtag that the server knows and the account
// may read, without boosts. It is empty for one that nobody has used, and if the
// server has turned these timelines off; Instance tells.
func (c *Client) TagTimeline(ctx context.Context, tag string, p Paging) (Page[Status], error) {
	const path = "/api/v1/timelines/tag/"
	return readPage[Status](ctx, c, request{path: path + url.PathEscape(tag), name: path + ":tag", query: p.query()})
}

// PopularTags returns the hashtags that the server recommends, the most popular
// first. There are none if it has turned that off, or if its administrators have
// not approved any.
func (c *Client) PopularTags(ctx context.Context, limit int) ([]PopularTag, error) {
	p, err := readPage[PopularTag](ctx, c, request{path: "/api/v1/trends/tags", query: url.Values{"limit": {strconv.Itoa(limit)}}})
	return p.Items, err
}

// Status returns a post. One that the account may not read is ErrNotFound.
func (c *Client) Status(ctx context.Context, id string) (Status, error) {
	r, err := about("/api/v1/statuses/:id", id)
	if err != nil {
		return Status{}, err
	}
	return readOne[Status](ctx, c, r)
}

// MaxStatuses is how many posts Statuses can ask for.
const MaxStatuses = 20

// Statuses returns those of the posts that the account may read, in no
// certain order.
func (c *Client) Statuses(ctx context.Context, ids []string) ([]Status, error) {
	r := request{path: "/api/v1/statuses", query: url.Values{"id[]": ids}}
	if len(ids) > MaxStatuses {
		return nil, &Error{Call: r.call(), Kind: ErrRefused, Detail: "too many posts; nothing was sent"}
	}
	if len(ids) == 0 {
		return []Status{}, nil
	}
	p, err := readPage[Status](ctx, c, r)
	return p.Items, err
}

// Context returns the thread around a post, all at once: Mastodon has no
// limit below 4096 posts in each direction. A very long one is too large,
// which is an ErrUnavailable with netguard.ErrTooLarge.
func (c *Client) Context(ctx context.Context, id string) (Context, error) {
	r, err := about("/api/v1/statuses/:id/context", id)
	if err != nil {
		return Context{}, err
	}
	found := Context{Ancestors: []Status{}, Descendants: []Status{}}
	r.list = true
	r.decode = func(a answer) error {
		var parts struct {
			Ancestors   json.RawMessage `json:"ancestors"`
			Descendants json.RawMessage `json:"descendants"`
		}
		if err := json.Unmarshal(a.body, &parts); err != nil {
			return decodeError(err)
		}
		if parts.Ancestors == nil || parts.Descendants == nil {
			return errors.New("the answer lacks essential fields")
		}
		for _, part := range []struct {
			data json.RawMessage
			into *[]Status
		}{{parts.Ancestors, &found.Ancestors}, {parts.Descendants, &found.Descendants}} {
			dropped, err := eachElement(part.data, func(s Status) { *part.into = append(*part.into, s) })
			if err != nil {
				return err
			}
			found.Dropped += dropped
		}
		return nil
	}
	if err := c.do(ctx, r); err != nil {
		return Context{}, err
	}
	return found, nil
}

// Account returns a user.
func (c *Client) Account(ctx context.Context, id string) (Account, error) {
	r, err := about("/api/v1/accounts/:id", id)
	if err != nil {
		return Account{}, err
	}
	return readOne[Account](ctx, c, r)
}

// LookupAccount returns the user with a name as in Account.Acct, if the
// server knows them already.
func (c *Client) LookupAccount(ctx context.Context, acct string) (Account, error) {
	return readOne[Account](ctx, c, request{path: "/api/v1/accounts/lookup", query: url.Values{"acct": {acct}}})
}

// SearchAccounts finds users by the beginning of a name, or a part of what they
// call themselves. It asks no other server.
func (c *Client) SearchAccounts(ctx context.Context, text string, limit int) ([]Account, error) {
	p, err := readPage[Account](ctx, c, request{path: "/api/v1/accounts/search", query: url.Values{
		"q": {text}, "limit": {strconv.Itoa(limit)}, "resolve": {"false"},
	}})
	return p.Items, err
}

// ResolveAccount is LookupAccount for users of other servers that the server
// does not know yet. It asks theirs, which can take long.
func (c *Client) ResolveAccount(ctx context.Context, acct string) (Account, error) {
	var found *Account
	r := request{
		path: "/api/v2/search", list: true,
		query: url.Values{"q": {"@" + acct}, "type": {"accounts"}, "resolve": {"true"}},
	}
	r.decode = func(a answer) error {
		var result struct {
			Accounts json.RawMessage `json:"accounts"`
		}
		if err := json.Unmarshal(a.body, &result); err != nil {
			return decodeError(err)
		}
		// Others with similar names are found, too.
		_, err := eachElement(result.Accounts, func(a Account) {
			if found == nil && sameAcct(a.Acct, acct) {
				found = &a
			}
		})
		return err
	}
	if err := c.do(ctx, r); err != nil {
		return Account{}, err
	}
	if found == nil {
		return Account{}, &Error{Call: r.call(), Kind: ErrNotFound}
	}
	return *found, nil
}

// sameAcct compares names of users. Mastodon writes hosts in Unicode, whatever
// it was asked for.
func sameAcct(a, b string) bool {
	nameA, hostA, _ := strings.Cut(a, "@")
	nameB, hostB, _ := strings.Cut(b, "@")
	if !strings.EqualFold(nameA, nameB) {
		return false
	}
	if hostA == "" || hostB == "" {
		return hostA == hostB
	}
	normalA, errA := netguard.NormalizeHost(hostA)
	normalB, errB := netguard.NormalizeHost(hostB)
	return errA == nil && errB == nil && normalA == normalB
}

// FavouritedBy returns who made a post a favourite, the latest first.
func (c *Client) FavouritedBy(ctx context.Context, id, before string, limit int) (Page[Account], error) {
	return c.follows(ctx, "/api/v1/statuses/:id/favourited_by", id, before, limit)
}

// Relationships says how the account and the users stand.
func (c *Client) Relationships(ctx context.Context, ids []string) ([]Relationship, error) {
	if len(ids) == 0 {
		return []Relationship{}, nil
	}
	p, err := readPage[Relationship](ctx, c, request{path: "/api/v1/accounts/relationships", query: url.Values{"id[]": ids}})
	return p.Items, err
}

// AccountStatuses returns the posts and boosts of a user. Without
// withReplies, replies to others are missing.
func (c *Client) AccountStatuses(ctx context.Context, id string, withReplies bool, p Paging) (Page[Status], error) {
	r, err := about("/api/v1/accounts/:id/statuses", id)
	if err != nil {
		return Page[Status]{}, err
	}
	r.query = p.query()
	if !withReplies {
		r.query.Set("exclude_replies", "true")
	}
	return readPage[Status](ctx, c, r)
}

// Followers returns who follows a user, the latest first: limit of them at
// most, and only those before a cursor, unless it is empty. The cursors are
// no ids of users; Page.Older has the next one. The list is empty if the
// user hides it; see Account.HideCollections.
func (c *Client) Followers(ctx context.Context, id, before string, limit int) (Page[Account], error) {
	return c.follows(ctx, "/api/v1/accounts/:id/followers", id, before, limit)
}

// Following returns whom a user follows; see Followers.
func (c *Client) Following(ctx context.Context, id, before string, limit int) (Page[Account], error) {
	return c.follows(ctx, "/api/v1/accounts/:id/following", id, before, limit)
}

// follows takes no cursor for later ones: Mastodon would answer with the
// latest of all, and not with those that follow the cursor.
func (c *Client) follows(ctx context.Context, path, id, before string, limit int) (Page[Account], error) {
	r, err := about(path, id)
	if err != nil {
		return Page[Account]{}, err
	}
	r.query = Paging{Before: before, Limit: limit}.query()
	return readPage[Account](ctx, c, r)
}
