package service

import (
	"context"
	"errors"
	"uuid"

	"mikao/internal/misskey"
)

// Follow has an account follow a user. Whether it does afterwards or has
// only asked to is in the profile that Follow returns, read after the
// change: Misskey does not say. The profile is nil if it could not be read,
// though the change was made.
//
// Following a user whom the account follows already is no error, unless the
// profile cannot be read: nothing was changed then. Misskey
// allows 100 calls an hour, and as many to Unfollow.
//
// It makes two calls to the server.
func (s *Service) Follow(ctx context.Context, actor Actor, id uuid.UUID, user UserRef) (*Profile, error) {
	return s.changeFollow(ctx, actor, id, ActionConnectionFollow, user, "ALREADY_FOLLOWING", (*activeAccount).Follow)
}

// Unfollow has an account stop following a user. It is no error if the
// account does not follow them. The rest is as for Follow.
func (s *Service) Unfollow(ctx context.Context, actor Actor, id uuid.UUID, user UserRef) (*Profile, error) {
	return s.changeFollow(ctx, actor, id, ActionConnectionUnfollow, user, "NOT_FOLLOWING", (*activeAccount).Unfollow)
}

// CancelFollowRequest takes back an account's request to follow a user. If
// there is none any more, that is no error, as the user may have answered
// it: the profile tells. The rest is as for Follow.
func (s *Service) CancelFollowRequest(ctx context.Context, actor Actor, id uuid.UUID, user UserRef) (*Profile, error) {
	return s.changeFollow(ctx, actor, id, ActionConnectionCancelFollowRequest, user, "FOLLOW_REQUEST_NOT_FOUND", (*activeAccount).CancelFollowRequest)
}

// changeFollow makes a change and reads the profile again. settled is the
// code of the refusal which means that there was nothing to change.
func (s *Service) changeFollow(ctx context.Context, actor Actor, id uuid.UUID, action Action, user UserRef, settled string, change func(*activeAccount, context.Context, string) error) (*Profile, error) {
	if err := user.check(); err != nil {
		return nil, err
	}
	var after *Profile
	err := s.useConnection(ctx, actor, id, action, func(ctx context.Context, a *activeAccount) error {
		userID, err := a.userID(ctx, user)
		if err != nil {
			return err
		}
		if userID == a.connection.RemoteID {
			return &InputError{"user", "is the account itself"}
		}
		err = change(a, ctx, userID)
		// Also after a refusal, which can mean that the cache is outdated.
		a.changed(ctx)
		changed := err == nil
		if !changed && codeOf(err) != settled {
			return explainUserError(err)
		}
		found, err := a.profile(ctx, userID)
		if err == nil {
			var p Profile
			if p, err = a.present(ctx, found); err == nil {
				after = &p
			}
		}
		if changed {
			// The error must not look like one of the change.
			return nil
		}
		return err
	})
	return after, err
}

// ReadFollowRequests returns a part of the users who ask to follow an
// account, the latest first. It makes one call to the server.
func (s *Service) ReadFollowRequests(ctx context.Context, actor Actor, id uuid.UUID, r PageRequest) (Page[misskey.User], error) {
	paging, err := usersPaging(r)
	if err != nil {
		return Page[misskey.User]{}, err
	}
	page := Page[misskey.User]{Items: []misskey.User{}}
	err = s.useConnection(ctx, actor, id, ActionConnectionReadFollowRequests, func(ctx context.Context, a *activeAccount) error {
		answer, err := a.FollowRequests(ctx, paging)
		if err != nil {
			return err
		}
		if err := a.checkAnswer(answer.Items); err != nil {
			return err
		}
		for _, request := range answer.Items {
			page.Items = append(page.Items, request.Follower)
		}
		page.Next = nextOf(answer, paging)
		var c completion
		for i := range page.Items {
			c.user(&page.Items[i])
		}
		c.finish(ctx, a)
		return nil
	})
	if err != nil {
		return Page[misskey.User]{}, err
	}
	return page, nil
}

// AcceptFollowRequest lets a user follow an account. The error is
// ErrNoFollowRequest if the user does not ask to, or not any more. It makes
// one call to the server.
func (s *Service) AcceptFollowRequest(ctx context.Context, actor Actor, id uuid.UUID, user UserRef) error {
	return s.answerFollowRequest(ctx, actor, id, ActionConnectionAcceptFollowRequest, user, (*activeAccount).AcceptFollowRequest)
}

// RejectFollowRequest turns down a user's request to follow an account.
// The error is ErrNoFollowRequest as for AcceptFollowRequest. It makes two
// calls to the server, as Misskey does not tell that there was no request.
func (s *Service) RejectFollowRequest(ctx context.Context, actor Actor, id uuid.UUID, user UserRef) error {
	return s.answerFollowRequest(ctx, actor, id, ActionConnectionRejectFollowRequest, user, func(a *activeAccount, ctx context.Context, userID string) error {
		found, err := a.UserByID(ctx, userID)
		switch {
		case errors.Is(err, misskey.ErrNotFound):
			// A suspended user has no profile, but the request is there.
		case err != nil:
			return err
		case !found.HasPendingRequestToMe:
			return ErrNoFollowRequest
		}
		return a.RejectFollowRequest(ctx, userID)
	})
}

func (s *Service) answerFollowRequest(ctx context.Context, actor Actor, id uuid.UUID, action Action, user UserRef, answer func(*activeAccount, context.Context, string) error) error {
	if err := user.check(); err != nil {
		return err
	}
	return s.useConnection(ctx, actor, id, action, func(ctx context.Context, a *activeAccount) error {
		userID, err := a.userID(ctx, user)
		if err != nil {
			return err
		}
		err = answer(a, ctx, userID)
		a.changed(ctx)
		// Misskey does not tell of a rejection.
		s.streams.recount(id)
		return explainUserError(err)
	})
}
