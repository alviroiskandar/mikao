package service

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"uuid"

	"mikao/internal/mastodon"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

// KeyEnd says whether a server lets mikao revoke the keys that it has there.
type KeyEnd string

// The answers. Where it is not KeyRevocable, a key can go on working after
// mikao has given it up, until its owner deletes it in the settings of the
// server.
const (
	KeyRevocable KeyEnd = "revocable"
	KeyStays     KeyEnd = "stays"
	KeyEndUnsure KeyEnd = "unsure"
)

// Values returns the answers as text, for the TypeScript of the pages.
func (KeyEnd) Values() []string {
	return []string{string(KeyRevocable), string(KeyStays), string(KeyEndUnsure)}
}

// newServerWait limits how long somebody waits for each thing that a server
// need not say.
const newServerWait = 5 * time.Second

// NewServer is what somebody should know of a server before they connect an
// account there.
type NewServer struct {
	Software Software
	KeyEnd   KeyEnd
}

// CheckNewServer looks whether an owner may connect an account on a server
// and whether the server can be used, and tells what becomes of its keys.
// Whoever connects an account should know that before they do.
func (s *Service) CheckNewServer(ctx context.Context, actor Actor, ownerID uuid.UUID, server string) (NewServer, error) {
	origin, err := s.parseServer(server)
	if err != nil {
		return NewServer{}, err
	}
	err = s.read(ctx, actor, func(op *operation) error {
		if _, err := op.owner(ctx, ownerID, op.GetUser); err != nil {
			return err
		}
		return op.checkNewConnection(ctx, ownerID, origin)
	})
	if err != nil {
		return NewServer{}, err
	}
	software, err := s.checkNewServer(ctx, ownerID, origin)
	if err != nil {
		return NewServer{}, err
	}
	if software == SoftwareMastodon {
		// mikao asks for each token there itself.
		return NewServer{software, KeyRevocable}, nil
	}
	return NewServer{software, s.keyEnd(ctx, ownerID, origin)}, nil
}

// ConnectionKeyEnd tells what becomes of the key of a connection when mikao
// gives it up.
func (s *Service) ConnectionKeyEnd(ctx context.Context, actor Actor, id uuid.UUID) (KeyEnd, error) {
	var c ownedConnection
	err := s.read(ctx, actor, func(op *operation) (err error) {
		c, err = op.connection(ctx, id)
		return err
	})
	if err != nil {
		return "", err
	}
	if Software(c.Software) == SoftwareMastodon {
		if c.AppID == nil {
			return KeyStays, nil
		}
		return KeyRevocable, nil
	}
	origin, err := s.origin(c.Connection)
	if err != nil {
		return KeyEndUnsure, nil //nolint:nilerr // Then nothing is asked of the server.
	}
	return s.keyEnd(ctx, c.OwnerID, origin), nil
}

func (s *Service) keyEnd(ctx context.Context, ownerID uuid.UUID, origin netguard.Origin) KeyEnd {
	ctx, cancel := context.WithTimeout(ctx, newServerWait)
	defer cancel()
	switch can, err := s.clientFor(ownerID, origin, misskey.Key{}).KeysRevokeThemselves(ctx); {
	case err != nil:
		return KeyEndUnsure
	case can:
		return KeyRevocable
	}
	return KeyStays
}

// checkNewServer is checkServer for a server on which somebody connects an
// account, and tells what it runs. It must have what mikao needs. That is not asked for connections
// that exist: what works there goes on working. A server that does not say
// what it has is not refused either.
func (s *Service) checkNewServer(ctx context.Context, ownerID uuid.UUID, origin netguard.Origin) (Software, error) {
	err := s.checkServer(ctx, ownerID, origin)
	if s.mastodon && errors.Is(err, misskey.ErrNotMisskey) {
		// What answers like both is Misskey, or a fork of it.
		return SoftwareMastodon, s.checkMastodon(ctx, ownerID, origin, err)
	}
	if err != nil {
		return "", err
	}
	// A list that does not come is like none.
	limited, cancel := context.WithTimeout(ctx, newServerWait)
	defer cancel()
	missing, err := s.clientFor(ownerID, origin, misskey.Key{}).MissingEndpoints(limited)
	if err != nil || len(missing) == 0 {
		return SoftwareMisskey, ctx.Err()
	}
	return "", fmt.Errorf("%w (missing: %s)", ErrServerLacks, strings.Join(missing, ", "))
}

var softwarePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// checkMastodon returns no error if a server runs a Mastodon that mikao
// supports and origin is its own name for itself. notMisskey is why it is not
// Misskey, which is the answer if it does not say what it is.
func (s *Service) checkMastodon(ctx context.Context, ownerID uuid.UUID, origin netguard.Origin, notMisskey error) error {
	_, err := s.mastodonClient(ownerID, origin, misskey.Key{}).CheckServer(ctx)
	var unsupported *mastodon.UnsupportedError
	var elsewhere *mastodon.OtherAddressError
	switch {
	case errors.As(err, &elsewhere):
		own, err := s.guard.Parse(elsewhere.Address)
		if err != nil {
			return &InputError{"server", "gives itself an address that is not allowed"}
		}
		return &InputError{"server", "calls itself " + own.String() + "; use that address"}
	case !errors.As(err, &unsupported):
		if errors.Is(err, mastodon.ErrNotMastodon) {
			return notMisskey
		}
		return fromMastodon(err)
	case unsupported.Software == "mastodon":
		return &InputError{"server", "runs a Mastodon that is too old; mikao needs 4.7.0 or a later one"}
	case unsupported.Software == "misskey" || !softwarePattern.MatchString(unsupported.Software):
		return notMisskey
	}
	return &InputError{"server", "runs " + unsupported.Software + ", which mikao does not support"}
}
