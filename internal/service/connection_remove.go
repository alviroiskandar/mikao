package service

import (
	"context"
	"errors"
	"sync"
	"uuid"

	"mikao/internal/db"
	"mikao/internal/misskey"
)

// Revocation tells what became of a key that mikao no longer has.
type Revocation struct {
	// Connection is the one that has or had the key.
	Connection Connection
	// Err says why the key may still be valid on the server. The user
	// can revoke it there. It is nil if the key does not work any more, or
	// if another connection has the same.
	Err error
}

// RemoveConnection asks the server to revoke the key of a connection and
// deletes the connection, whether or not that succeeded. An owner cannot
// remove one that an administrator has disabled.
func (s *Service) RemoveConnection(ctx context.Context, actor Actor, id uuid.UUID) (Revocation, error) {
	var before ownedConnection
	read := func() error {
		return s.read(ctx, actor, func(op *operation) (err error) {
			before, err = op.connection(ctx, id)
			if err != nil {
				return err
			}
			return op.checkRemovable(before)
		})
	}
	if err := read(); err != nil {
		return Revocation{}, err
	}
	if Software(before.Software) == SoftwareMastodon {
		_, release, err := s.reserveOAuth(ctx, before.OwnerID, before.Origin)
		if err != nil {
			return Revocation{}, err
		}
		defer release()
		// It may have got another token meanwhile.
		if err := read(); err != nil {
			return Revocation{}, err
		}
	}

	// If this process ends here, the connection is still there and can
	// be removed again.
	result := Revocation{Err: s.revoke(ctx, before.Connection)}

	// Whoever has asked for this may be gone.
	deleting, cancel := detached(ctx)
	defer cancel()
	var c ownedConnection
	err := s.change(deleting, actor, func(op *operation) (err error) {
		c, err = op.lockConnection(deleting, id)
		if err != nil {
			return err
		}
		// An administrator may have disabled it since.
		if err := op.checkRemovable(c); err != nil {
			return err
		}
		details := c.details()
		// They are deleted with it.
		if err := op.addScheduled(deleting, id, details); err != nil {
			return err
		}
		if err := op.DeleteConnection(deleting, id); err != nil {
			return connectionWriteError(err)
		}
		op.endsAccess(c.OwnerID)
		details["revoked"] = "yes"
		if result.Err != nil || c.KeyGeneration != before.KeyGeneration {
			details["revoked"] = "no"
		}
		return op.record(deleting, ActionConnectionRemove, &c.ID, c.address(), details)
	})
	if err != nil {
		if result.Err == nil {
			err = errors.Join(err, s.markRefused(ctx, before.Connection))
		}
		return Revocation{}, err
	}
	if c.KeyGeneration != before.KeyGeneration {
		// The key was replaced since, and the new one is still valid.
		result.Err = errors.Join(result.Err, s.revoke(ctx, c.Connection))
	}
	if Software(before.Software) == SoftwareMastodon {
		s.forgetUnusedApps(ctx, before.OwnerID, before.Origin)
	}
	result.Connection = c.present()
	return result, nil
}

func (op *operation) checkRemovable(c ownedConnection) error {
	if c.DisabledByAdministrator && !op.mayManage(c.owner) {
		return ErrDisabledByAdministrator
	}
	return nil
}

// revoke makes the key of a connection invalid on its server, even if the
// caller has given up. It returns nil if the key does not work any more, or
// if another connection has it too. For a Mastodon server the caller must
// hold the reservation.
func (s *Service) revoke(ctx context.Context, c db.Connection) error {
	ctx, cancel := detached(ctx)
	defer cancel()
	client, err := s.keyClient(ctx, c)
	if err != nil {
		return err
	}
	return s.revokeWith(ctx, c, client)
}

func (s *Service) revokeWith(ctx context.Context, c db.Connection, client keyClient) error {
	if Software(c.Software) != SoftwareMastodon {
		return revokeKey(ctx, client)
	}
	token, err := s.decryptKey(c)
	if err != nil {
		return err
	}
	return s.revokeUnused(ctx, c.OwnerID, c.Origin, token, client, c.ID)
}

func revokeKey(ctx context.Context, client keyClient) error {
	ctx, cancel := detached(ctx)
	defer cancel()
	err := client.RevokeKey(ctx)
	if errors.Is(err, misskey.ErrKeyRefused) || errors.Is(err, misskey.ErrAccountDeleted) {
		return nil
	}
	return err
}

// revokeAll is revoke for connections that are deleted already, with their
// owner and the owner's applications. So nobody can get their tokens anew.
func (s *Service) revokeAll(ctx context.Context, deleted []db.Connection, apps []db.OauthApp, ownerName string) []Revocation {
	revoke := func(c db.Connection) error {
		if Software(c.Software) != SoftwareMastodon {
			return s.revoke(ctx, c)
		}
		var app *db.OauthApp
		for i := range apps {
			if c.AppID != nil && apps[i].ID == *c.AppID {
				app = &apps[i]
			}
		}
		client, err := s.mastodonKey(c, app)
		if err != nil {
			return err
		}
		return s.revokeWith(ctx, c, client)
	}
	results := make([]Revocation, len(deleted))
	const atOnce = 16
	slots := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i, c := range deleted {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] = Revocation{newConnection(c, ownerName), revoke(c)}
		})
	}
	wg.Wait()
	return results
}
