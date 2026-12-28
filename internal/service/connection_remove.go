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
	// can revoke it there. It is nil if the key does not work any more.
	Err error
}

// RemoveConnection asks the server to revoke the key of a connection and
// deletes the connection, whether or not that succeeded. An owner cannot
// remove one that an administrator has disabled.
func (s *Service) RemoveConnection(ctx context.Context, actor Actor, id uuid.UUID) (Revocation, error) {
	var before ownedConnection
	err := s.read(ctx, actor, func(op *operation) (err error) {
		before, err = op.connection(ctx, id)
		if err != nil {
			return err
		}
		return op.checkRemovable(before)
	})
	if err != nil {
		return Revocation{}, err
	}

	// If this process ends here, the connection is still there and can
	// be removed again.
	result := Revocation{Err: s.revoke(ctx, before.Connection)}

	// Whoever has asked for this may be gone.
	deleting, cancel := detached(ctx)
	defer cancel()
	var c ownedConnection
	err = s.change(deleting, actor, func(op *operation) (err error) {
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
// caller has given up. It returns nil if the key does not work any more.
func (s *Service) revoke(ctx context.Context, c db.Connection) error {
	client, err := s.client(c)
	if err != nil {
		return err
	}
	return revokeKey(ctx, client)
}

func revokeKey(ctx context.Context, client *misskey.Client) error {
	ctx, cancel := detached(ctx)
	defer cancel()
	err := client.RevokeKey(ctx)
	if errors.Is(err, misskey.ErrKeyRefused) || errors.Is(err, misskey.ErrAccountDeleted) {
		return nil
	}
	return err
}

// revokeAll is revoke for connections that are deleted already.
func (s *Service) revokeAll(ctx context.Context, deleted []db.Connection, ownerName string) []Revocation {
	results := make([]Revocation, len(deleted))
	const atOnce = 16
	slots := make(chan struct{}, atOnce)
	var wg sync.WaitGroup
	for i, c := range deleted {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			results[i] = Revocation{newConnection(c, ownerName), s.revoke(ctx, c)}
		})
	}
	wg.Wait()
	return results
}
