package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"mikao/internal/config"
	"mikao/internal/db"
	"mikao/internal/misskey"
	"mikao/internal/netguard"
)

const (
	// miAuthMaxAge leaves time to log in to Misskey first.
	miAuthMaxAge = 30 * time.Minute
	// maxMiAuthSessions is how many a user can have at once. Another one
	// replaces the oldest.
	maxMiAuthSessions = 10
)

// BeginMiAuth prepares connecting an account by MiAuth and returns the
// URL of the server's page on which its user approves mikao. That sends
// the browser to callback, with the parameter "session" added, which
// CompleteMiAuth needs. For a Mastodon server it does the same by OAuth, and
// the browser comes back with what CompleteOAuth needs.
func (s *Service) BeginMiAuth(ctx context.Context, actor Actor, server, callback string) (string, error) {
	if actor.kind != KindUser { // It takes a browser.
		return "", ErrNotAllowed
	}
	origin, err := s.parseServer(server)
	if err != nil {
		return "", err
	}
	err = s.read(ctx, actor, func(op *operation) error {
		if _, err := op.owner(ctx, actor.userID, op.GetUser); err != nil {
			return err
		}
		return op.checkNewConnection(ctx, actor.userID, origin)
	})
	if err != nil {
		return "", err
	}
	software, err := s.checkNewServer(ctx, actor.userID, origin)
	if err != nil {
		return "", err
	}
	if software == SoftwareMastodon {
		return s.beginOAuth(ctx, actor, origin, nil, callback)
	}
	return s.beginMiAuth(ctx, actor, origin, nil, callback)
}

// BeginMiAuthAgain is BeginMiAuth for replacing the key of a connection.
func (s *Service) BeginMiAuthAgain(ctx context.Context, actor Actor, id uuid.UUID, callback string) (string, error) {
	if actor.kind != KindUser {
		return "", ErrNotAllowed
	}
	c, err := s.replaceable(ctx, actor, id)
	if err != nil {
		return "", err
	}
	origin, err := s.origin(c.Connection)
	if err != nil {
		return "", err
	}
	if Software(c.Software) == SoftwareMastodon {
		return s.beginOAuth(ctx, actor, origin, &id, callback)
	}
	return s.beginMiAuth(ctx, actor, origin, &id, callback)
}

func (s *Service) beginMiAuth(ctx context.Context, actor Actor, origin netguard.Origin, connection *uuid.UUID, callback string) (string, error) {
	session := uuid.New().String()
	err := s.change(ctx, actor, func(op *operation) error {
		if err := op.DeleteExpiredMiAuthSessions(ctx); err != nil {
			return fmt.Errorf("remove expired MiAuth sessions: %w", err)
		}
		err := op.DeleteOldestMiAuthSessions(ctx, db.DeleteOldestMiAuthSessionsParams{
			OwnerID: actor.userID, Kept: maxMiAuthSessions - 1,
		})
		if err != nil {
			return fmt.Errorf("remove old MiAuth sessions: %w", err)
		}
		err = op.CreateMiAuthSession(ctx, db.CreateMiAuthSessionParams{
			SessionHash:  hashMiAuthSession(session),
			OwnerID:      actor.userID,
			Origin:       origin.String(),
			ConnectionID: connection,
			MaxAge:       miAuthMaxAge,
		})
		if err != nil {
			return fmt.Errorf("store the MiAuth session: %w", err)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	query := url.Values{
		"name":       {"mikao"},
		"callback":   {callback},
		"permission": {strings.Join(permissionNames(misskey.Permissions), ",")},
	}
	return origin.String() + "/miauth/" + session + "?" + query.Encode(), nil
}

// CompleteMiAuth collects the key that was approved, and connects the
// account or replaces the key of the connection it was meant for. Only
// the user who began can do it, within half an hour and once: if it
// fails, they begin again.
func (s *Service) CompleteMiAuth(ctx context.Context, actor Actor, session config.Secret) (Revocation, error) {
	if actor.kind != KindUser {
		return Revocation{}, ErrNotAllowed
	}
	var pending db.MiauthSession
	err := s.change(ctx, actor, func(op *operation) (err error) {
		pending, err = op.TakeMiAuthSession(ctx, db.TakeMiAuthSessionParams{
			SessionHash: hashMiAuthSession(session.Reveal()), OwnerID: actor.userID,
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("read the MiAuth session: %w", err)
		}
		return nil
	})
	if err != nil {
		return Revocation{}, err
	}
	origin, err := s.parseServer(pending.Origin)
	if err != nil {
		return Revocation{}, err
	}
	approval, err := s.clientFor(actor.userID, origin, misskey.Key{}).CheckMiAuth(ctx, session.Reveal())
	if err != nil {
		return Revocation{}, err
	}
	if !approval.OK {
		return Revocation{}, ErrNotApproved
	}

	result, err := s.useApproval(ctx, actor, origin, approval.Key, pending.ConnectionID)
	if err != nil {
		// Nobody else has the key, so nobody would miss it or revoke it.
		client := s.clientFor(actor.userID, origin, approval.Key)
		if revokeErr := revokeKey(ctx, client); revokeErr != nil {
			err = &UnrevokedKeyError{Err: err, Cause: revokeErr, Software: SoftwareMisskey}
		}
		return Revocation{}, err
	}
	return result, nil
}

func (s *Service) useApproval(ctx context.Context, actor Actor, origin netguard.Origin, key misskey.Key, connection *uuid.UUID) (Revocation, error) {
	if _, err := parseKey(config.NewSecret(key.Reveal())); err != nil {
		return Revocation{}, fmt.Errorf("the server gave out a key of another kind: %w", misskey.ErrNotMisskey)
	}
	account, err := s.inspect(ctx, s.clientFor(actor.userID, origin, key))
	if err != nil {
		return Revocation{}, err
	}
	got := newKey{key: key, software: SoftwareMisskey, by: "miauth"}
	if connection != nil {
		return s.replaceKey(ctx, actor, *connection, got, account)
	}
	c, err := s.createConnection(ctx, actor, actor.userID, origin, got, account)
	return Revocation{Connection: c}, err
}

func hashMiAuthSession(session string) []byte {
	hash := sha256.Sum256([]byte(session))
	return hash[:]
}
