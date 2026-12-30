package service

import (
	"context"
	"errors"
	"net/http"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
)

// Codes for what Mastodon refuses in words only. Misskey has none for them.
const (
	codeServerBlocked = "SERVER_BLOCKED"
	codeUserMoved     = "USER_MOVED"
	codeFollowLimit   = "FOLLOW_LIMIT"
)

// Follow makes one call to the server, and up to two more to find out why it
// has refused.
func (m mastodonServer) Follow(ctx context.Context, id string) error {
	err := m.client.Follow(ctx, id)
	var refused *mastodon.Error
	if !errors.As(err, &refused) || !errors.Is(err, mastodon.ErrForbidden) && refused.Status != http.StatusUnprocessableEntity {
		return fromMastodon(err)
	}
	code, asking := m.whyNotFollowed(ctx, id, refused.Status)
	if errors.Is(asking, mastodon.ErrTokenRefused) {
		return fromMastodon(asking)
	}
	return withCode(fromMastodon(err), code)
}

// whyNotFollowed returns a code that explainUserError knows, or nothing if
// there is no reason to be seen.
func (m mastodonServer) whyNotFollowed(ctx context.Context, id string, status int) (code string, err error) {
	found, err := m.client.Relationships(ctx, []string{id})
	if err != nil {
		return "", err
	}
	relation := relationTo(id, found)
	switch {
	case relation == nil:
	case relation.Following || relation.Requested:
		return "ALREADY_FOLLOWING", nil
	case relation.Blocking:
		return "BLOCKING", nil
	case relation.BlockedBy:
		return "BLOCKED", nil
	case relation.DomainBlocking:
		return codeServerBlocked, nil
	}
	if status == http.StatusUnprocessableEntity {
		// The only thing that Mastodon checks of a follow without options.
		return codeFollowLimit, nil
	}
	user, err := m.client.Account(ctx, id)
	if err == nil && user.Moved != nil {
		return codeUserMoved, nil
	}
	return "", err
}

// Unfollow also takes back a request, if there is only that.
func (m mastodonServer) Unfollow(ctx context.Context, id string) error {
	return fromMastodon(m.client.Unfollow(ctx, id))
}

// CancelFollowRequest looks first, which takes another call: Mastodon has one
// operation for both, and would also end that the account follows a user who
// has accepted the request meanwhile. That can still happen to one who does so
// between the two calls.
func (m mastodonServer) CancelFollowRequest(ctx context.Context, id string) error {
	found, err := m.client.Relationships(ctx, []string{id})
	if err != nil {
		return fromMastodon(err)
	}
	if relation := relationTo(id, found); relation == nil || !relation.Requested {
		return &misskey.Error{Endpoint: "GET /api/v1/accounts/relationships", Kind: misskey.ErrRefused, Code: "FOLLOW_REQUEST_NOT_FOUND", Detail: "nothing was changed"}
	}
	return m.Unfollow(ctx, id)
}

// FollowRequests makes one call to the server.
func (m mastodonServer) FollowRequests(ctx context.Context, p misskey.Paging) (misskey.Page[misskey.FollowRequest], error) {
	found, err := m.client.FollowRequests(ctx, p.UntilID, min(p.Limit, mastodonUsers))
	if err != nil {
		return misskey.Page[misskey.FollowRequest]{}, fromMastodon(err)
	}
	// As for followers, the cursors are no ids.
	page := misskey.Page[misskey.FollowRequest]{Last: found.Older, More: found.Older != "", Dropped: found.Dropped}
	for _, a := range found.Items {
		user, ok := m.reader("account").user(a)
		if !ok {
			page.Dropped++
			continue
		}
		page.Items = append(page.Items, misskey.FollowRequest{ID: a.ID, Follower: user})
	}
	return page, nil
}

// NoteReactions has the favourites of a post: there are no other reactions.
func (m mastodonServer) NoteReactions(ctx context.Context, id, reaction string, p misskey.Paging) (misskey.Page[misskey.NoteReaction], error) {
	if reaction != "" && reaction != heart {
		return misskey.Page[misskey.NoteReaction]{}, nil
	}
	found, err := m.client.FavouritedBy(ctx, id, p.UntilID, min(p.Limit, mastodonUsers))
	if err != nil {
		return misskey.Page[misskey.NoteReaction]{}, fromMastodon(err)
	}
	page := misskey.Page[misskey.NoteReaction]{Last: found.Older, More: found.Older != "", Dropped: found.Dropped}
	for _, a := range found.Items {
		user, ok := m.reader("account").user(a)
		if !ok {
			page.Dropped++
			continue
		}
		page.Items = append(page.Items, misskey.NoteReaction{ID: a.ID, User: user, Type: heart})
	}
	return page, nil
}

// AcceptFollowRequest makes one call to the server.
func (m mastodonServer) AcceptFollowRequest(ctx context.Context, id string) error {
	return asAnswered(m.client.AuthorizeFollowRequest(ctx, id))
}

// RejectFollowRequest makes one call to the server.
func (m mastodonServer) RejectFollowRequest(ctx context.Context, id string) error {
	return asAnswered(m.client.RejectFollowRequest(ctx, id))
}

// asAnswered says of an answer to a request that there was none, which for
// Mastodon is the same as that there is no such user.
func asAnswered(err error) error {
	if errors.Is(err, mastodon.ErrNotFound) {
		return withCode(fromMastodon(err), "NO_FOLLOW_REQUEST")
	}
	return fromMastodon(err)
}
