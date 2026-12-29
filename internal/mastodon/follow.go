package mastodon

import (
	"context"
	"net/http"
)

// Follow has the account follow a user, or ask to. It is no error if it does
// so already. ErrForbidden can mean that one of the two blocks the other, that
// the account blocks the user's server, or that the user has moved; Mastodon
// says none of it. ErrRefused means that the account may not follow more
// users.
//
// It does not return what the server answers: that calls everybody on another
// server who does not approve followers followed at once, though theirs has not
// confirmed it. Relationships tells.
func (c *Client) Follow(ctx context.Context, id string) error {
	return c.changeRelation(ctx, "/api/v1/accounts/:id/follow", id)
}

// Unfollow ends that the account follows a user. If it only asks to, that is
// taken back. It is no error if there is neither.
func (c *Client) Unfollow(ctx context.Context, id string) error {
	return c.changeRelation(ctx, "/api/v1/accounts/:id/unfollow", id)
}

// AuthorizeFollowRequest lets a user follow the account. If the user does not
// ask to, that is ErrNotFound.
func (c *Client) AuthorizeFollowRequest(ctx context.Context, id string) error {
	return c.changeRelation(ctx, "/api/v1/follow_requests/:id/authorize", id)
}

// RejectFollowRequest is the other answer; see AuthorizeFollowRequest.
func (c *Client) RejectFollowRequest(ctx context.Context, id string) error {
	return c.changeRelation(ctx, "/api/v1/follow_requests/:id/reject", id)
}

func (c *Client) changeRelation(ctx context.Context, path, id string) error {
	r, err := about(path, id)
	if err != nil {
		return err
	}
	r.method, r.change = http.MethodPost, true
	_, err = readOne[Relationship](ctx, c, r)
	return err
}

// FollowRequests returns who asks to follow the account, the latest first. It
// pages like Followers.
func (c *Client) FollowRequests(ctx context.Context, before string, limit int) (Page[Account], error) {
	return readPage[Account](ctx, c, request{path: "/api/v1/follow_requests", query: Paging{Before: before, Limit: limit}.query()})
}
