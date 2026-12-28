package service

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
	"uuid"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// remoteAccount is what a server says about a key.
type remoteAccount struct {
	id          string
	username    string
	displayName string
	avatarURL   string
	permissions misskey.KeyPermissions
}

// Misskey's keys for programs have 32 characters or, for registered
// apps, 64. A session of its web page has a key of 16, which can do
// anything, up to deleting the account.
const nativeKeyLength = 16

var keyPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,512}$`)

// parseKey checks the form of a key that somebody typed. Whatever cannot
// be a key is not sent to a server: it might be a password.
func parseKey(key config.Secret) (misskey.Key, error) {
	text := strings.TrimSpace(key.Reveal())
	switch {
	case text == "":
		return misskey.Key{}, &InputError{"key", "is empty"}
	case len(text) == nativeKeyLength:
		return misskey.Key{}, &InputError{"key", "is one of Misskey's own login tokens, which allow everything; make an access token in Misskey's settings instead"}
	case !keyPattern.MatchString(text):
		return misskey.Key{}, &InputError{"key", "must have only letters (a-z) and digits"}
	}
	return misskey.NewKey(text), nil
}

var errNoMisskey = errors.New("this service was made without access to Misskey")

// parseServer reads the address of a server that somebody typed.
func (s *Service) parseServer(text string) (netguard.Origin, error) {
	if s.guard == nil {
		return netguard.Origin{}, errNoMisskey
	}
	origin, err := s.guard.Parse(text)
	switch {
	case errors.Is(err, netguard.ErrNotHTTPS):
		return netguard.Origin{}, &InputError{"server", "must use HTTPS"}
	case errors.Is(err, netguard.ErrAddressNotAllowed):
		return netguard.Origin{}, &InputError{"server", "must be a public host name"}
	case err != nil:
		return netguard.Origin{}, &InputError{"server", "must be a host name, or a URL without a path"}
	}
	return origin, nil
}

// checkServer makes sure that Misskey answers and that origin is its own
// name for itself. A server can often be reached in other ways, such as
// another port of a proxy. Then one account could be connected twice, the
// second time around an administrator who has disabled the first.
func (s *Service) checkServer(ctx context.Context, ownerID uuid.UUID, origin netguard.Origin) error {
	meta, err := s.clientFor(ownerID, origin, misskey.Key{}).Meta(ctx)
	if err != nil {
		return err
	}
	own, err := s.guard.Parse(meta.URI)
	if err != nil {
		return &InputError{"server", "gives itself an address that is not allowed"}
	}
	if own != origin {
		return &InputError{"server", "calls itself " + own.String() + "; use that address"}
	}
	return nil
}

// inspect asks a server whose key a client has and what it allows. This
// takes seconds, so it must not run inside a transaction.
func (s *Service) inspect(ctx context.Context, client keyClient) (remoteAccount, error) {
	me, err := client.Me(ctx)
	if err != nil {
		return remoteAccount{}, err
	}
	account := remoteAccount{
		id:          me.ID,
		username:    me.Username,
		displayName: storable(me.Name),
		avatarURL:   mediaURL(me.AvatarURL),
	}
	// These identify the account and stand in URLs and commands.
	if !remoteIDPattern.MatchString(me.ID) || !usernamePattern.MatchString(me.Username) {
		return remoteAccount{}, fmt.Errorf("the server describes the account in an unknown way: %w", misskey.ErrNotMisskey)
	}
	// The server knows the key and could write it anywhere.
	for _, text := range []string{account.id, account.username, account.displayName, account.avatarURL} {
		if client.Quotes(text) {
			return remoteAccount{}, fmt.Errorf("the server repeats the key in the profile: %w", misskey.ErrNotMisskey)
		}
	}
	account.permissions, err = client.CheckPermissions(ctx)
	if err != nil {
		return remoteAccount{}, err
	}
	return account, nil
}

// keyError explains a failure of inspect that a key somebody typed is to
// blame for.
func keyError(err error) error {
	switch {
	case errors.Is(err, misskey.ErrKeyRefused):
		return &InputError{"key", "was refused by the server"}
	case errors.Is(err, misskey.ErrPermissionMissing):
		return &InputError{"key", "lacks the permission read:account, without which it does not tell whose it is"}
	}
	return err
}

var remoteIDPattern = regexp.MustCompile(`^[A-Za-z0-9]{1,128}$`)

// storable returns a text of a server such that PostgreSQL accepts it.
func storable(text string) string {
	const maxCharacters = 256
	text = strings.ReplaceAll(strings.ToValidUTF8(text, ""), "\x00", "")
	if utf8.RuneCountInString(text) > maxCharacters {
		text = string([]rune(text)[:maxCharacters])
	}
	return text
}

// mediaURL returns the URL of an image, or nothing if it is not usable.
func mediaURL(text string) string {
	const maxBytes = 2048
	u, err := url.Parse(text)
	if err != nil || len(text) > maxBytes || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return ""
	}
	return strings.ToValidUTF8(u.String(), "")
}

// origin returns the server of a connection. The rules may be other ones
// than when it was connected.
func (s *Service) origin(c db.Connection) (netguard.Origin, error) {
	if s.guard == nil {
		return netguard.Origin{}, errNoMisskey
	}
	origin, err := s.guard.Parse(c.Origin)
	if err != nil {
		return netguard.Origin{}, fmt.Errorf("%s: %w", c.Origin, err)
	}
	return origin, nil
}

// server returns the server of a connection, reached with its key. The
// caller must have checked that the actor may do that.
func (s *Service) server(c db.Connection) (remoteServer, error) {
	if Software(c.Software) == SoftwareMastodon {
		return nil, errMastodonUnused
	}
	origin, err := s.origin(c)
	if err != nil {
		return nil, err
	}
	key, err := s.decryptKey(c)
	if err != nil {
		return nil, err
	}
	return misskeyServer{
		s.waitingOut(s.clientFor(c.OwnerID, origin, key), c.ID),
		func(ctx context.Context) (misskey.Meta, error) { return s.metas.Get(ctx, c.OwnerID, origin) },
		func(ctx context.Context, latest bool) (misskey.NoteParameters, error) {
			if latest {
				return s.latestParameters(ctx, c.OwnerID, origin)
			}
			return s.parameters.Get(ctx, c.OwnerID, origin)
		},
	}, nil
}

// callsPerUser is how many calls to servers run at once for a user, apart
// from those that internal/cache makes for everybody. One check of a key
// makes nine, and should not hold up the user's other accounts.
const callsPerUser = 16

// clientFor returns a client for calls on behalf of a user. Whatever a user
// can cause to be sent to a server goes through one, so that servers with
// slow and long answers cannot fill the memory.
func (s *Service) clientFor(userID uuid.UUID, origin netguard.Origin, key misskey.Key) *misskey.Client {
	client := misskey.New(s.guard, origin, key).InTurn(func(ctx context.Context) (func(), error) {
		return s.calls.Enter(ctx, userID)
	})
	return s.waitingOut(client, userID)
}

// waitingPerConnection is how many reads of a connection wait at once for a
// limit of the server. Some servers allow two calls a second. Without a
// bound, a page that somebody loads again and again would have more and
// more of them wait, and take the limit from what they do next. The reads
// that belong to no connection yet count for their user.
const waitingPerConnection = 8

func (s *Service) waitingOut(client *misskey.Client, id uuid.UUID) *misskey.Client {
	return client.WaitingOut(func() func() { return s.waiting.TryEnter(id) })
}

// describing returns a client without a key, for what a server tells
// everybody. internal/cache limits how many such calls there are.
func (s *Service) describing(server netguard.Origin) *misskey.Client {
	return misskey.New(s.guard, server, misskey.Key{}).WaitingOut(func() func() { return func() {} })
}
