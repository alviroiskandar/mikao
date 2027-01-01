package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"mikao/internal/db"
	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// Software is what a server runs.
type Software string

// The kinds of software.
const (
	SoftwareMisskey  Software = "misskey" // and its forks
	SoftwareMastodon Software = "mastodon"
)

// Values returns the kinds as text, for the TypeScript of the pages.
func (Software) Values() []string {
	return []string{string(SoftwareMisskey), string(SoftwareMastodon)}
}

var (
	// errAppLost says why a token cannot be revoked.
	errAppLost = errors.New("the secret of the application that got the token is lost")
)

// mastodonPermissions has the permissions that mikao asks for on a Mastodon
// server, by Misskey's names, with the scopes that each takes.
var mastodonPermissions = []struct {
	permission misskey.Permission
	scopes     []string
}{
	{"read:account", mastodon.ReadScopes},
	{"read:notifications", []string{"read:notifications"}},
	// Mastodon has the marker of what is read among the posts.
	{"write:notifications", []string{"write:statuses"}},
	// Who asks to follow the account is among what mastodon.ReadScopes allow.
	{"write:following", []string{"write:follows"}},
	{"write:notes", []string{"write:statuses"}},
	{"write:drive", []string{"write:media"}},
	{"write:reactions", []string{"write:favourites"}},
	{"write:votes", []string{"write:statuses"}},
}

// mastodonScopes are all scopes that mikao asks for. They are enough for the
// stream of the server too, which takes read:statuses and read:notifications.
var mastodonScopes = func() (all []string) {
	for _, p := range mastodonPermissions {
		for _, scope := range p.scopes {
			if !slices.Contains(all, scope) {
				all = append(all, scope)
			}
		}
	}
	return all
}()

// knownPermissions says what the token of a connection to a Mastodon server
// allows, by what is stored of it: the server has told that once, for good. An
// older mikao may have asked for less than this one does.
func knownPermissions(granted []string) (found misskey.KeyPermissions) {
	for _, p := range mastodonPermissions {
		if slices.Contains(granted, string(p.permission)) {
			found.Granted = append(found.Granted, p.permission)
		} else {
			found.Missing = append(found.Missing, p.permission)
		}
	}
	return found
}

// permissionsOf says what a token with these scopes allows.
func permissionsOf(scopes []string) (found misskey.KeyPermissions) {
	for _, p := range mastodonPermissions {
		lacks := func(scope string) bool { return !slices.Contains(scopes, scope) }
		if slices.ContainsFunc(p.scopes, lacks) {
			found.Missing = append(found.Missing, p.permission)
		} else {
			found.Granted = append(found.Granted, p.permission)
		}
	}
	return found
}

// mastodonClient is clientFor for a Mastodon server.
func (s *Service) mastodonClient(userID uuid.UUID, origin netguard.Origin, token misskey.Key) *mastodon.Client {
	return mastodon.New(s.guard, origin, mastodon.NewSecret(token.Reveal())).InTurn(func(ctx context.Context) (func(), error) {
		return s.calls.Enter(ctx, userID)
	})
}

// mastodonKey is the keyClient for an access token of a Mastodon server.
type mastodonKey struct {
	client *mastodon.Client
	// app got the token. It is nil if its secret is lost.
	app *mastodon.App
	// permissions are those of the token. The server tells the scopes only
	// together with the token.
	permissions misskey.KeyPermissions
}

func (k mastodonKey) Me(ctx context.Context) (misskey.Me, error) {
	me, err := k.client.Me(ctx)
	if errors.Is(err, mastodon.ErrForbidden) {
		// It says only in words whether that is for good.
		return misskey.Me{}, asMisskey(err, misskey.ErrAccountSuspended)
	}
	if err != nil {
		return misskey.Me{}, fromMastodon(err)
	}
	return misskey.Me{UserDetail: misskey.UserDetail{User: misskey.User{
		ID: me.ID, Username: me.Username, Name: me.DisplayName, AvatarURL: me.Avatar,
	}}}, nil
}

func (k mastodonKey) CheckPermissions(context.Context) (misskey.KeyPermissions, error) {
	return k.permissions, nil
}

func (k mastodonKey) RevokeKey(ctx context.Context) error {
	if k.app == nil {
		return errAppLost
	}
	return fromMastodon(k.client.RevokeToken(ctx, *k.app))
}

func (k mastodonKey) Quotes(text string) bool { return k.client.Quotes(text) }

// remoteError is an error of a Mastodon server that also is one of
// Misskey's kinds, so that whoever deals with those need not know of others.
type remoteError struct {
	misskey  *misskey.Error
	original error
}

func (e *remoteError) Error() string   { return e.original.Error() }
func (e *remoteError) Unwrap() []error { return []error{e.misskey, e.original} }

// fromMastodon gives an error of internal/mastodon the kind that it has in
// internal/misskey.
func fromMastodon(err error) error {
	for _, k := range []struct{ mastodon, misskey error }{
		// An unknown outcome goes before its cause, and a special kind
		// before the one that it belongs to.
		{mastodon.ErrOutcomeUnknown, misskey.ErrOutcomeUnknown},
		{mastodon.ErrTokenRefused, misskey.ErrKeyRefused},
		{mastodon.ErrScopeMissing, misskey.ErrPermissionMissing},
		{mastodon.ErrForbidden, misskey.ErrRefused},
		{mastodon.ErrRateLimited, misskey.ErrRateLimited},
		{mastodon.ErrNotFound, misskey.ErrNotFound},
		{mastodon.ErrRefused, misskey.ErrRefused},
		{mastodon.ErrLoginNeeded, misskey.ErrNotMisskey},
		{mastodon.ErrUnavailable, misskey.ErrUnavailable},
		{mastodon.ErrBusy, misskey.ErrBusy},
		{mastodon.ErrTurnedAway, misskey.ErrTurnedAway},
		{mastodon.ErrNotMastodon, misskey.ErrNotMisskey},
	} {
		if errors.Is(err, k.mastodon) {
			return asMisskey(err, k.misskey)
		}
	}
	return err // None, or the caller gave up.
}

func asMisskey(err, kind error) error {
	var e *mastodon.Error
	if !errors.As(err, &e) {
		return err
	}
	return &remoteError{&misskey.Error{
		Endpoint: e.Call, Kind: kind, Status: e.Status, Message: e.Message, Detail: e.Detail, RetryAfter: e.RetryAfter,
	}, err}
}

// keyClient returns what asks the server of a connection about its key. The
// caller must have checked that the actor may do that.
func (s *Service) keyClient(ctx context.Context, c db.Connection) (keyClient, error) {
	if Software(c.Software) != SoftwareMastodon {
		return s.server(c)
	}
	var app *db.OauthApp
	if c.AppID != nil {
		found, err := db.New(s.pool).GetOAuthApp(ctx, *c.AppID)
		if err != nil {
			return nil, fmt.Errorf("read the application: %w", err)
		}
		app = &found
	}
	return s.mastodonKey(c, app)
}

// mastodonServer is server for a connection to Mastodon. It cannot revoke the
// token, for which there is keyClient.
func (s *Service) mastodonServer(c db.Connection) (remoteServer, error) {
	key, err := s.mastodonKey(c, nil)
	if err != nil {
		return nil, err
	}
	origin, err := s.origin(c)
	if err != nil {
		return nil, err
	}
	key.client = key.client.WaitingOut(func() func() { return s.waiting.TryEnter(c.ID) })
	return mastodonServer{
		mastodonKey: key, origin: origin, self: c.RemoteID,
		instance: func(ctx context.Context) (mastodon.Instance, error) { return s.instances.Get(ctx, c.OwnerID, origin) },
		confirm:  s.streams.times.Confirm,
	}, nil
}

// loadInstance asks a Mastodon server what it tells everybody about itself.
func (s *Service) loadInstance(ctx context.Context, server netguard.Origin) (mastodon.Instance, error) {
	found, err := mastodon.New(s.guard, server, mastodon.Secret{}).WaitingOut(func() func() { return func() {} }).Instance(ctx)
	if err != nil {
		return mastodon.Instance{}, fromMastodon(err)
	}
	// Only what is used, as the rest could have any size.
	var kept mastodon.Instance
	kept.AccountDomain = storable(found.AccountDomain)
	feeds, from := &kept.Configuration.TimelinesAccess, found.Configuration.TimelinesAccess
	feeds.LiveFeeds, feeds.HashtagFeeds = storableFeeds(from.LiveFeeds), storableFeeds(from.HashtagFeeds)
	kept.Configuration.Statuses, kept.Configuration.Polls = found.Configuration.Statuses, found.Configuration.Polls
	kept.Configuration.MediaAttachments = found.Configuration.MediaAttachments
	kept.Configuration.MediaAttachments.SupportedTypes = nil
	if streaming := found.Configuration.URLs.Streaming; len(streaming) <= maxStreamAddress {
		kept.Configuration.URLs.Streaming = streaming
	}
	return kept, nil
}

func storableFeeds(f mastodon.Feeds) mastodon.Feeds {
	return mastodon.Feeds{Local: mastodon.FeedAccess(storable(string(f.Local))), Remote: mastodon.FeedAccess(storable(string(f.Remote)))}
}

func instanceSize(i mastodon.Instance) int {
	size := len(i.AccountDomain) + len(i.Configuration.URLs.Streaming)
	for _, feeds := range []mastodon.Feeds{i.Configuration.TimelinesAccess.LiveFeeds, i.Configuration.TimelinesAccess.HashtagFeeds} {
		size += len(feeds.Local) + len(feeds.Remote)
	}
	return size
}

// maxStreamAddress is how long the address of a server's streams may be.
const maxStreamAddress = 300

func (s *Service) mastodonKey(c db.Connection, app *db.OauthApp) (mastodonKey, error) {
	origin, err := s.origin(c)
	if err != nil {
		return mastodonKey{}, err
	}
	token, err := s.decryptKey(c)
	if err != nil {
		return mastodonKey{}, err
	}
	k := mastodonKey{client: s.mastodonClient(c.OwnerID, origin, token), permissions: knownPermissions(c.PermissionsGranted)}
	if app != nil {
		found, err := s.openApp(*app)
		if err != nil {
			return mastodonKey{}, err
		}
		k.app = &found
	}
	return k, nil
}
